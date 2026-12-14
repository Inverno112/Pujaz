// Pz_registro_sd: registro de servicios. Recibe los latidos de cada réplica y
// entrega al balanceador la lista de réplicas vivas por módulo.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pujaz/registro/src/controllers"
	"pujaz/registro/src/services"
	"pujaz/registro/src/store"
)

func duracion(nombre string, porDefecto time.Duration) time.Duration {
	if v := os.Getenv(nombre); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			log.Fatalf("%s inválido: %q", nombre, v)
		}
		return d
	}
	return porDefecto
}

func main() {
	puerto := os.Getenv("PUERTO")
	if puerto == "" {
		puerto = "8500"
	}
	ttl := duracion("VENCIMIENTO", 15*time.Second)
	espera := duracion("ESPERA_ARRANQUE", ttl)

	reg := services.NuevoRegistro(store.NuevaTabla(), time.Now, ttl, espera)
	ctx, parar := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer parar()

	// Vencimiento: cada segundo retira las réplicas sin latido.
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				for modulo, replicas := range reg.Vencer() {
					for _, r := range replicas {
						log.Printf("vencida: %s %s (%s), último latido %s", modulo, r.ID, r.URL, r.UltimoLatido.Format(time.RFC3339))
					}
				}
			}
		}
	}()

	srv := &http.Server{
		Addr:              ":" + puerto,
		Handler:           controllers.Enrutador(reg),
		ReadHeaderTimeout: 2 * time.Second,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		c, cancelar := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancelar()
		_ = srv.Shutdown(c)
	}()
	log.Printf("registro en :%s, vencimiento %s, espera de arranque %s", puerto, ttl, espera)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
