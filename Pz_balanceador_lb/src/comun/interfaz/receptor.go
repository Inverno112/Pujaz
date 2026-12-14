package interfaz

import (
	"net/http"
	"strings"
)

// Receptor es el Receptor HTTP: toma el módulo del primer tramo de la ruta
// (/subastas/auctions/1 → módulo subastas, ruta /auctions/1) y le pasa la
// petición. /health y /estado van a Salud y estado.
type Receptor struct {
	Modulos map[string]Modulo
	Salud   *Salud
}

func NuevoReceptor(salud *Salud, modulos ...Modulo) *Receptor {
	r := &Receptor{Modulos: map[string]Modulo{}, Salud: salud}
	for _, m := range modulos {
		r.Modulos[m.Nombre()] = m
	}
	salud.Modulos = modulos
	return r
}

func (rc *Receptor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/health":
		rc.Salud.Health(w, r)
		return
	case "/estado":
		rc.Salud.Estado(w, r)
		return
	}
	nombre, ruta, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	m, ok := rc.Modulos[nombre]
	if !ok {
		NoEncontrado(w, "módulo desconocido: "+nombre)
		return
	}
	m.Atender(w, r, "/"+ruta)
}
