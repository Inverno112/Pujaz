// Pz_balanceador_lb: balanceador de carga, organizado como un monolito modular.
// Tiene un módulo por cada módulo de la descomposición al que se le enruta, cada
// uno con sus layers (interfaz → reparto → integracion), y una parte común: el
// Receptor HTTP, Salud y estado y la Consulta al registro.
package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"pujaz/balanceador/src/billetera"
	"pujaz/balanceador/src/catalogo"
	"pujaz/balanceador/src/comun/integracion"
	"pujaz/balanceador/src/comun/interfaz"
	"pujaz/balanceador/src/notificaciones"
	"pujaz/balanceador/src/postpuja"
	"pujaz/balanceador/src/subastas"
	"pujaz/balanceador/src/usuarios"
)

// Modulo es lo que main necesita de cada módulo.
type Modulo interface {
	interfaz.Modulo
	Lista() *integracion.Lista
	Funciones() []interfaz.Funcion
}

// Armar crea los módulos y la parte común y los conecta.
func Armar(t integracion.Tiempos, registro integracion.Descubridor) (http.Handler, *integracion.Consulta, []Modulo) {
	modulos := []Modulo{usuarios.Nuevo(t), billetera.Nuevo(t), subastas.Nuevo(t), catalogo.Nuevo(t), postpuja.Nuevo(t), notificaciones.Nuevo(t)}
	listas := map[string]*integracion.Lista{}
	paraReceptor := make([]interfaz.Modulo, 0, len(modulos))
	for _, m := range modulos {
		listas[m.Nombre()] = m.Lista()
		paraReceptor = append(paraReceptor, m)
	}
	consulta := integracion.NuevaConsulta(registro, listas)
	receptor := interfaz.NuevoReceptor(&interfaz.Salud{Cargada: consulta.Cargada}, paraReceptor...)
	return receptor, consulta, modulos
}

func main() {
	puerto := os.Getenv("PUERTO")
	if puerto == "" {
		puerto = "8090"
	}
	registro := os.Getenv("REGISTRO")
	if registro == "" {
		registro = "pz-registro-sd:8500"
	}

	h, consulta, _ := Armar(
		integracion.Tiempos{Conexion: 500 * time.Millisecond, Respuesta: 4 * time.Second},
		integracion.DNS{HostPuerto: registro, Resolver: net.DefaultResolver},
	)

	ctx, parar := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer parar()
	go consulta.Correr(ctx, 2*time.Second)

	srv := &http.Server{Addr: ":" + puerto, Handler: h, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancelar := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancelar()
		_ = srv.Shutdown(c)
	}()
	log.Printf("balanceador en :%s, registro %s", puerto, registro)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
