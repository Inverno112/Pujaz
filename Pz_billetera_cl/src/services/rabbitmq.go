package services

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"Pz_billetera_cl/src/repositories"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	dialTimeout    = 3 * time.Second
	processTimeout = 10 * time.Second
	reconnectWait  = 2 * time.Second
	requeueWait    = time.Second
	prefetch       = 10
)

// ErrInvalidEvent marca un mensaje que nunca podrá procesarse: se descarta en vez de reintentarse.
var ErrInvalidEvent = errors.New("evento inválido")

// InitRabbitMQ consume los eventos y se reconecta cada vez que RabbitMQ se cae. El primer intento
// espera, para que la cola exista antes de que el servicio se declare listo.
func InitRabbitMQ(walletSvc *WalletService) {
	conn, msgs, err := connect()
	go func() {
		for {
			if err != nil {
				log.Printf("RabbitMQ no disponible, se reintentará: %v", err)
			} else {
				log.Println("Conectado a RabbitMQ")
				for d := range msgs {
					handle(walletSvc, d)
				}
				conn.Close()
				log.Println("Se perdió la conexión con RabbitMQ")
			}
			time.Sleep(reconnectWait)
			conn, msgs, err = connect()
		}
	}()
}

func connect() (*amqp.Connection, <-chan amqp.Delivery, error) {
	url := os.Getenv("RABBITMQ_URL")
	if url == "" {
		url = "amqp://guest:guest@localhost:5672/"
	}
	conn, err := amqp.DialConfig(url, amqp.Config{Dial: amqp.DefaultDial(dialTimeout)})
	if err != nil {
		return nil, nil, err
	}
	msgs, err := subscribe(conn)
	if err != nil {
		conn.Close()
		return nil, nil, err
	}
	return conn, msgs, nil
}

func subscribe(conn *amqp.Connection) (<-chan amqp.Delivery, error) {
	ch, err := conn.Channel()
	if err != nil {
		return nil, err
	}
	if err := ch.Qos(prefetch, 0, false); err != nil {
		return nil, err
	}
	if err := ch.ExchangeDeclare("eventos", "fanout", true, false, false, false, nil); err != nil {
		return nil, err
	}
	q, err := ch.QueueDeclare("billetera_eventos", true, false, false, false, nil)
	if err != nil {
		return nil, err
	}
	if err := ch.QueueBind(q.Name, "", "eventos", false, nil); err != nil {
		return nil, err
	}
	return ch.Consume(q.Name, "", false, false, false, false, nil)
}

func handle(walletSvc *WalletService, d amqp.Delivery) {
	ctx, cancel := context.WithTimeout(context.Background(), processTimeout)
	defer cancel()

	err := ProcessEvent(ctx, walletSvc, d.RoutingKey, d.Body)
	switch {
	case err == nil:
		err = d.Ack(false)
	case errors.Is(err, ErrInvalidEvent):
		log.Printf("Se descarta %s: %v", d.RoutingKey, err)
		err = d.Reject(false)
	default:
		log.Printf("No se pudo procesar %s, vuelve a la cola: %v", d.RoutingKey, err)
		time.Sleep(requeueWait)
		err = d.Nack(false, true)
	}
	if err != nil {
		log.Printf("RabbitMQ no recibió la respuesta a %s: %v", d.RoutingKey, err)
	}
}

// ProcessEvent aplica un evento a la billetera. Es idempotente: recibir dos veces el mismo evento
// no cobra ni devuelve dos veces, porque cada operación depende del estado de la reserva.
func ProcessEvent(ctx context.Context, walletSvc *WalletService, eventType string, body []byte) error {
	switch eventType {
	case "UsuarioRegistrado", "PujaSuperada", "SubastaCerrada":
	default:
		return nil
	}

	var event map[string]interface{}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber() // como float64, un id grande quedaría en notación científica
	if err := dec.Decode(&event); err != nil || event == nil {
		return fmt.Errorf("%w: no es un objeto JSON", ErrInvalidEvent)
	}

	switch eventType {
	case "UsuarioRegistrado":
		userID, err := positiveID(event, "userId")
		if err != nil {
			return err
		}
		_, err = walletSvc.CreateWallet(ctx, userID)
		return err
	case "PujaSuperada":
		userID, err := positiveID(event, "userId")
		if err != nil {
			return err
		}
		reservationID, err := positiveID(event, "reservationId")
		if err != nil {
			return err
		}
		_, err = walletSvc.ReleaseReservation(ctx, userID, strconv.Itoa(reservationID))
		return permanentIfMissing(err)
	default: // SubastaCerrada
		if event["winnerId"] == nil {
			return nil
		}
		reservationID, err := positiveID(event, "reservationId")
		if err != nil {
			return err
		}
		return permanentIfMissing(walletSvc.ChargeReservation(ctx, strconv.Itoa(reservationID)))
	}
}

func positiveID(event map[string]interface{}, field string) (int, error) {
	id, err := strconv.Atoi(fmt.Sprint(event[field]))
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%w: %s=%v", ErrInvalidEvent, field, event[field])
	}
	return id, nil
}

// permanentIfMissing: si la reserva o la billetera no existen, reintentar no sirve de nada.
func permanentIfMissing(err error) error {
	if errors.Is(err, repositories.ErrNotFound) || errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%w: la reserva o la billetera no existe", ErrInvalidEvent)
	}
	return err
}
