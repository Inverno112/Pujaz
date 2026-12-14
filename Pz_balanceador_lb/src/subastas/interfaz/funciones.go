// Package interfaz es la layer Interfaz del módulo Subastas: sus submódulos y las
// funciones que el balanceador atiende, con su ruta y si se pueden reintentar.
// Rutas de rest.md §7. Solo pasan estas funciones.
//
// "Ver precio en vivo" llega por eventos; su relectura usa "Consultar subastas".
package interfaz

import (
	"net/http"

	comun "pujaz/balanceador/src/comun/interfaz"
	reparto "pujaz/balanceador/src/comun/reparto"
)

// Submodulos del módulo Subastas.
var Submodulos = []comun.Submodulo{
	{Nombre: "Publicación", Funciones: []comun.Funcion{
		{Nombre: "Crear subasta", Metodo: "POST", Patron: "/auctions", Reintento: false},
		{Nombre: "Consultar subastas", Metodo: "GET", Patron: "/auctions", Reintento: true},
		{Nombre: "Consultar subastas", Metodo: "GET", Patron: "/auctions/{id}", Reintento: true},
	}},
	{Nombre: "Pujas", Funciones: []comun.Funcion{
		{Nombre: "Pujar", Metodo: "POST", Patron: "/auctions/{id}/bids", Reintento: false},
	}},
	{Nombre: "", Funciones: []comun.Funcion{ // funciones sueltas
		{Nombre: "Cerrar subastas vencidas", Metodo: "POST", Patron: "/auctions/close-expired", Reintento: true}, // cada subasta se cierra una sola vez
	}},
}

// Interfaz reconoce la función de la ruta y se la pasa al Reparto del módulo.
type Interfaz struct {
	Politica *reparto.Politica
}

func (i Interfaz) Atender(w http.ResponseWriter, r *http.Request, ruta string) {
	f, ok := comun.Buscar(Submodulos, r.Method, ruta)
	if !ok {
		comun.NoEncontrado(w, r.Method+" "+ruta+" no es una función declarada del módulo subastas")
		return
	}
	i.Politica.Atender(w, r, reparto.Peticion{Funcion: f.Nombre, Reintento: f.Reintento, Ruta: ruta})
}
