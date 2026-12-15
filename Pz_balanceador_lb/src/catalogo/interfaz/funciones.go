// Package interfaz es la layer Interfaz del módulo Catálogo: sus submódulos y las
// funciones que el balanceador atiende, con su ruta y si se pueden reintentar.
// Rutas de rest.md §7. Solo pasan estas funciones.
package interfaz

import (
	"net/http"

	comun "pujaz/balanceador/src/comun/interfaz"
	reparto "pujaz/balanceador/src/comun/reparto"
)

// Submodulos del módulo Catálogo.
var Submodulos = []comun.Submodulo{
	{Nombre: "Consulta", Funciones: []comun.Funcion{
		{Nombre: "Listar, buscar y ver la ficha de una pieza", Metodo: "GET", Patron: "/items", Reintento: true},
		{Nombre: "Listar, buscar y ver la ficha de una pieza", Metodo: "GET", Patron: "/items/{id}", Reintento: true},
		// Fotos de las piezas de ejemplo; el catálogo valida el nombre del archivo.
		{Nombre: "Ver la foto de una pieza", Metodo: "GET", Patron: "/lotes/{archivo}", Reintento: true},
		{Nombre: "Ver la foto de una pieza", Metodo: "HEAD", Patron: "/lotes/{archivo}", Reintento: true},
	}},
	{Nombre: "", Funciones: []comun.Funcion{ // funciones sueltas
		{Nombre: "Publicar pieza", Metodo: "POST", Patron: "/items", Reintento: false},
	}},
}

// Interfaz reconoce la función de la ruta y se la pasa al Reparto del módulo.
type Interfaz struct {
	Politica *reparto.Politica
}

func (i Interfaz) Atender(w http.ResponseWriter, r *http.Request, ruta string) {
	f, ok := comun.Buscar(Submodulos, r.Method, ruta)
	if !ok {
		comun.NoEncontrado(w, r.Method+" "+ruta+" no es una función declarada del módulo catalogo")
		return
	}
	i.Politica.Atender(w, r, reparto.Peticion{Funcion: f.Nombre, Reintento: f.Reintento, Ruta: ruta})
}
