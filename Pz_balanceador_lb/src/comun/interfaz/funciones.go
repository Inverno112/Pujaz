// Package interfaz tiene lo común de la layer Interfaz: el Receptor HTTP, que
// elige el módulo por el prefijo de la ruta, Salud y estado, y la forma en que
// cada módulo declara sus funciones.
package interfaz

import (
	"net/http"
	"strings"
)

// Modulo es lo que el Receptor necesita de cada módulo de la descomposición.
type Modulo interface {
	Nombre() string                                              // también el prefijo de su ruta
	Atender(w http.ResponseWriter, r *http.Request, ruta string) // ruta ya sin el prefijo
	Estado() any                                                 // para /estado
}

// Funcion es una función de la descomposición que llega por HTTP.
type Funcion struct {
	Nombre    string
	Metodo    string
	Patron    string // ruta del microservicio; {x} vale por un tramo cualquiera
	Reintento bool   // true si repetirla no hace daño (lectura o idempotente)
}

// Submodulo agrupa funciones de un módulo. Nombre vacío: funciones sueltas.
type Submodulo struct {
	Nombre    string
	Funciones []Funcion
}

// Buscar devuelve la función que corresponde a método y ruta. Solo pasan las
// funciones declaradas (lista blanca). Una ruta fija gana a una con {x}:
// POST /auctions/close-expired no es una puja.
func Buscar(submodulos []Submodulo, metodo, ruta string) (Funcion, bool) {
	tramos := strings.Split(strings.Trim(ruta, "/"), "/")
	var conComodin *Funcion
	for _, s := range submodulos {
		for _, f := range s.Funciones {
			if f.Metodo != metodo {
				continue
			}
			fijo, ok := coincide(strings.Split(strings.Trim(f.Patron, "/"), "/"), tramos)
			if !ok {
				continue
			}
			if fijo {
				return f, true
			}
			if conComodin == nil {
				f := f
				conComodin = &f
			}
		}
	}
	if conComodin != nil {
		return *conComodin, true
	}
	return Funcion{}, false
}

func coincide(patron, tramos []string) (fijo, ok bool) {
	if len(patron) != len(tramos) {
		return false, false
	}
	fijo = true
	for i, p := range patron {
		if strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") {
			if tramos[i] == "" {
				return false, false
			}
			fijo = false
			continue
		}
		if p != tramos[i] {
			return false, false
		}
	}
	return fijo, true
}

// NoEncontrado responde 404 con { "error": mensaje }.
func NoEncontrado(w http.ResponseWriter, mensaje string) {
	escribir(w, http.StatusNotFound, map[string]string{"error": mensaje})
}
