// Pz_latido_sc: contenedor que acompaña a cada réplica de un microservicio en su
// Pod. Revisa su salud y, mientras esté sana, avisa al registro cada 5 s.
package main

import (
	"context"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pujaz/latido/src/config"
	"pujaz/latido/src/health"
	"pujaz/latido/src/registry"
	"pujaz/latido/src/scheduler"
)

func main() {
	cfg, err := config.Leer(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	avisador := registry.NuevoAvisador(cfg, registry.DNS{HostPuerto: cfg.Registro, Resolver: net.DefaultResolver})
	comprobador := health.NuevoComprobador(cfg.URLSalud(), avisador.Latido)

	ctx, parar := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer parar()

	ultimo := true
	t := scheduler.Temporizador{
		Intervalo: cfg.Intervalo,
		Comprobar: comprobador.Ronda,
		Informe: func(sano bool, avisados int) {
			// Solo se registran los cambios, para no llenar el log cada 5 s.
			if sano != ultimo {
				if sano {
					log.Printf("%s sano otra vez: vuelve el latido", cfg.ID)
				} else {
					log.Printf("%s no responde sano en %s: el latido calla", cfg.ID, cfg.URLSalud())
				}
				ultimo = sano
			}
		},
	}
	log.Printf("latido de %s (%s, %s) cada %s hacia %s", cfg.ID, cfg.Modulo, cfg.URL, cfg.Intervalo, cfg.Registro)
	n := scheduler.Apagado(ctx, t, avisador.Baja, 2*time.Second)
	log.Printf("apagado: baja enviada a %d copias del registro", n)
}
