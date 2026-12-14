package integracion

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
)

// Tipos de falla del Reenvío HTTP. La Política de reintento decide con ellos.
var (
	// ErrNoConecto: la réplica no aceptó la conexión. La petición nunca llegó,
	// así que repetirla en otra réplica siempre es seguro.
	ErrNoConecto = errors.New("la réplica no aceptó la conexión")
	// ErrSinRespuesta: la petición llegó pero no hubo respuesta a tiempo.
	ErrSinRespuesta = errors.New("la réplica no respondió a tiempo")
	// ErrCortada: la petición llegó y la conexión se cortó antes de la respuesta.
	ErrCortada = errors.New("la réplica cortó la conexión")
)

// Reenvio es el Reenvío HTTP: lleva la petición a una réplica.
// Abre una conexión nueva por petición, para no reutilizar una que murió con su nodo.
type Reenvio struct {
	transporte *http.Transport
}

func NuevoReenvio(conexion, respuesta time.Duration) *Reenvio {
	return &Reenvio{transporte: &http.Transport{
		DialContext:            (&net.Dialer{Timeout: conexion}).DialContext,
		DisableKeepAlives:      true,
		ResponseHeaderTimeout:  respuesta,
		MaxResponseHeaderBytes: 64 << 10,
		Proxy:                  nil,
	}}
}

// Cabeceras que son de cada conexión y no se reenvían.
var saltoASalto = []string{"Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
	"Proxy-Connection", "Te", "Trailer", "Transfer-Encoding", "Upgrade"}

// Reenviar manda la petición a destino+ruta con el cuerpo ya leído.
// No sigue redirecciones: la respuesta de la réplica se devuelve tal cual.
func (r *Reenvio) Reenviar(ctx context.Context, original *http.Request, destino, ruta string, cuerpo []byte) (*http.Response, error) {
	u := strings.TrimRight(destino, "/") + ruta
	if original.URL.RawQuery != "" {
		u += "?" + original.URL.RawQuery
	}
	req, err := http.NewRequestWithContext(ctx, original.Method, u, bytes.NewReader(cuerpo))
	if err != nil {
		return nil, err
	}
	req.Header = original.Header.Clone()
	QuitarSaltoASalto(req.Header)
	if ip, _, err := net.SplitHostPort(original.RemoteAddr); err == nil {
		if previo := original.Header.Get("X-Forwarded-For"); previo != "" {
			ip = previo + ", " + ip
		}
		req.Header.Set("X-Forwarded-For", ip)
	}
	req.ContentLength = int64(len(cuerpo))

	resp, err := r.transporte.RoundTrip(req)
	if err != nil {
		return nil, clasificar(err)
	}
	QuitarSaltoASalto(resp.Header)
	return resp, nil
}

// QuitarSaltoASalto borra las cabeceras propias de una conexión.
func QuitarSaltoASalto(h http.Header) {
	for _, c := range h.Values("Connection") {
		for _, nombre := range strings.Split(c, ",") {
			h.Del(strings.TrimSpace(nombre))
		}
	}
	for _, nombre := range saltoASalto {
		h.Del(nombre)
	}
}

func clasificar(err error) error {
	var op *net.OpError
	if errors.As(err, &op) && op.Op == "dial" {
		return errors.Join(ErrNoConecto, err)
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return errors.Join(ErrSinRespuesta, err)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.Join(ErrSinRespuesta, err)
	}
	return errors.Join(ErrCortada, err)
}

// Tiempos del Reenvío HTTP de un módulo.
type Tiempos struct {
	Conexion  time.Duration // máximo para abrir la conexión
	Respuesta time.Duration // máximo para recibir la respuesta
}
