// Package scheduler es la layer Planificación del latido: Temporizador y Apagado.
package scheduler

import (
	"context"
	"time"
)

// Temporizador inicia una ronda de la Comprobación de salud cada Intervalo.
// La primera sale al arrancar, sin esperar.
type Temporizador struct {
	Intervalo time.Duration
	Comprobar func(ctx context.Context) (sano bool, avisados int) // Comprobación de salud
	Informe   func(sano bool, avisados int)                       // opcional, para el log
}

// Correr hace rondas hasta que ctx se cancela.
func (t Temporizador) Correr(ctx context.Context) {
	tic := time.NewTicker(t.Intervalo)
	defer tic.Stop()
	for {
		t.ronda(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tic.C:
		}
	}
}

func (t Temporizador) ronda(ctx context.Context) {
	sano, avisados := t.Comprobar(ctx)
	if t.Informe != nil {
		t.Informe(sano, avisados)
	}
}

// Apagado espera la señal de apagado (ctx cancelado), deja de enviar latidos y
// pide la baja directo al Aviso a los registros (se salta Monitoreo). La baja
// usa un límite propio, porque ctx ya está cancelado.
func Apagado(ctx context.Context, t Temporizador, baja func(ctx context.Context) int, limite time.Duration) int {
	t.Correr(ctx)
	c, cancelar := context.WithTimeout(context.Background(), limite)
	defer cancelar()
	return baja(c)
}
