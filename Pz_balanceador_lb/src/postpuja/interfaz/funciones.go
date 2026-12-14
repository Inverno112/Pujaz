// Package interfaz es la layer Interfaz del módulo Postpuja: sus submódulos y las
// funciones que el balanceador atiende, con su ruta y si se pueden reintentar.
// Rutas de rest.md §7. Solo pasan estas funciones.
//
// "Crear entrega" llega por eventos.
package interfaz

import (
	"net/http"

	comun "pujaz/balanceador/src/comun/interfaz"
	reparto "pujaz/balanceador/src/comun/reparto"
)

// Submodulos del módulo Postpuja.
var Submodulos = []comun.Submodulo{
	{Nombre: "Entregas", Funciones: []comun.Funcion{
		{Nombre: "Ver mis entregas", Metodo: "GET", Patron: "/deliveries", Reintento: true},
		{Nombre: "Confirmar recepción", Metodo: "POST", Patron: "/deliveries/{id}/confirm", Reintento: false},
	}},
}

// Interfaz reconoce la función de la ruta y se la pasa al Reparto del módulo.
type Interfaz struct {
	Politica *reparto.Politica
}

func (i Interfaz) Atender(w http.ResponseWriter, r *http.Request, ruta string) {
	f, ok := comun.Buscar(Submodulos, r.Method, ruta)
	if !ok {
		comun.NoEncontrado(w, r.Method+" "+ruta+" no es una función declarada del módulo postpuja")
		return
	}
	i.Politica.Atender(w, r, reparto.Peticion{Funcion: f.Nombre, Reintento: f.Reintento, Ruta: ruta})
}
