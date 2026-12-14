// Package health es la layer Monitoreo del latido: la Comprobación de salud.
package health

import (
	"context"
	"io"
	"net/http"
	"time"
)

// Comprobador revisa la salud del microservicio del mismo Pod y, si está sano,
// pide el aviso al registro (Avisar es la pieza Aviso a los registros).
type Comprobador struct {
	URL     string
	Cliente *http.Client
	Limite  time.Duration
	Avisar  func(ctx context.Context) int
}

func NuevoComprobador(url string, avisar func(ctx context.Context) int) *Comprobador {
	return &Comprobador{URL: url, Cliente: &http.Client{}, Limite: 2 * time.Second, Avisar: avisar}
}

// Ronda revisa la salud y, solo si está sano, envía el latido.
// Si no está sano, el latido calla y el registro retira la réplica cuando vence.
func (c *Comprobador) Ronda(ctx context.Context) (sano bool, avisados int) {
	if !c.Sano(ctx) || ctx.Err() != nil {
		return false, 0
	}
	return true, c.Avisar(ctx)
}

// Sano hace GET a la ruta de salud. Solo un 2xx dentro del límite cuenta como sano.
func (c *Comprobador) Sano(ctx context.Context) bool {
	ctx, cancelar := context.WithTimeout(ctx, c.Limite)
	defer cancelar()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.URL, nil)
	if err != nil {
		return false
	}
	resp, err := c.Cliente.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}
