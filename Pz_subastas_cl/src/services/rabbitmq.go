package services

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	dialTimeout    = 3 * time.Second
	confirmTimeout = 5 * time.Second
	dialCooldown   = time.Second
	asyncRetryWait = 2 * time.Second
	asyncAttempts  = 15
)

var errBrokerUnavailable = errors.New("RabbitMQ no disponible")

// publisher guarda la conexión con RabbitMQ y la rehace cuando se cae. El mutex protege el canal,
// que no admite publicaciones simultáneas.
type publisher struct {
	mu        sync.Mutex
	conn      *amqp.Connection
	ch        *amqp.Channel
	lastFail  time.Time
	exchanges map[string]bool
}

var broker = &publisher{}

// InitRabbitMQ intenta conectar al arrancar. Si falla, se reintenta al publicar.
func InitRabbitMQ() {
	broker.mu.Lock()
	defer broker.mu.Unlock()
	if err := broker.ensure(); err != nil {
		log.Printf("RabbitMQ no disponible al arrancar, se reintentará: %v", err)
	}
}

func rabbitURL() string {
	if url := os.Getenv("RABBITMQ_URL"); url != "" {
		return url
	}
	return "amqp://guest:guest@localhost:5672/"
}

// ensure deja un canal abierto. Se llama con el mutex tomado.
func (p *publisher) ensure() error {
	if p.ch != nil && !p.ch.IsClosed() && p.conn != nil && !p.conn.IsClosed() {
		return nil
	}
	p.reset()
	// Evita que muchas publicaciones pendientes intenten reconectar a la vez.
	if time.Since(p.lastFail) < dialCooldown {
		return errBrokerUnavailable
	}
	conn, err := amqp.DialConfig(rabbitURL(), amqp.Config{Dial: amqp.DefaultDial(dialTimeout)})
	if err != nil {
		p.lastFail = time.Now()
		return err
	}
	ch, err := conn.Channel()
	if err == nil {
		err = ch.Confirm(false)
	}
	if err != nil {
		conn.Close()
		p.lastFail = time.Now()
		return err
	}
	p.conn, p.ch, p.exchanges = conn, ch, map[string]bool{}
	log.Println("Conectado a RabbitMQ")
	return nil
}

func (p *publisher) reset() {
	if p.conn != nil {
		p.conn.Close()
	}
	p.conn, p.ch = nil, nil
}

func (p *publisher) send(exchange, routingKey string, body []byte) (*amqp.DeferredConfirmation, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.ensure(); err != nil {
		return nil, err
	}
	if !p.exchanges[exchange] {
		if err := p.ch.ExchangeDeclare(exchange, "fanout", true, false, false, false, nil); err != nil {
			p.reset()
			return nil, err
		}
		p.exchanges[exchange] = true
	}
	dc, err := p.ch.PublishWithDeferredConfirm(exchange, routingKey, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		Body:         body,
	})
	if err != nil {
		p.reset()
		return nil, err
	}
	return dc, nil
}

// PublishEvent publica un evento y espera a que RabbitMQ confirme que lo recibió.
func PublishEvent(ctx context.Context, exchange, routingKey string, payload map[string]interface{}) error {
	body, err := encodeEvent(payload)
	if err != nil {
		return err
	}
	return publishBody(ctx, exchange, routingKey, body)
}

func publishBody(ctx context.Context, exchange, routingKey string, body []byte) error {
	dc, err := broker.send(exchange, routingKey, body)
	if err != nil {
		return err
	}
	// La confirmación se espera sin el mutex para no frenar a las demás publicaciones.
	ctx, cancel := context.WithTimeout(ctx, confirmTimeout)
	defer cancel()
	acked, err := dc.WaitContext(ctx)
	if err != nil {
		return err
	}
	if !acked {
		return errors.New("RabbitMQ rechazó el evento")
	}
	return nil
}

// PublishEventAsync publica sin hacer esperar a quien llama y reintenta si RabbitMQ está caído.
// Los reintentos conservan el mismo eventId.
func PublishEventAsync(exchange, routingKey string, payload map[string]interface{}) {
	body, err := encodeEvent(payload)
	if err != nil {
		log.Printf("Evento %s inválido: %v", routingKey, err)
		return
	}
	go func() {
		var err error
		for i := 0; i < asyncAttempts; i++ {
			if i > 0 {
				time.Sleep(asyncRetryWait)
			}
			if err = publishBody(context.Background(), exchange, routingKey, body); err == nil {
				return
			}
		}
		log.Printf("ERROR: evento %s sin publicar tras %d intentos (%v): %s", routingKey, asyncAttempts, err, body)
	}()
}

// encodeEvent agrega los campos comunes del contrato: eventId y occurredAt.
func encodeEvent(payload map[string]interface{}) ([]byte, error) {
	id, err := newEventID()
	if err != nil {
		return nil, err
	}
	event := map[string]interface{}{
		"eventId":    id,
		"occurredAt": time.Now().UTC().Format(time.RFC3339),
	}
	for k, v := range payload {
		event[k] = v
	}
	return json.Marshal(event)
}

// newEventID genera un UUID v4.
func newEventID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}
