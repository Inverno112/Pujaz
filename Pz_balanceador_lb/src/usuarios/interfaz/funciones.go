// Package interfaz es la layer Interfaz del módulo Usuarios: sus submódulos y las
// funciones que el balanceador atiende, con su ruta y si se pueden reintentar.
// Rutas de rest.md §7. Solo pasan estas funciones.
package interfaz

import (
	"net/http"

	comun "pujaz/balanceador/src/comun/interfaz"
	reparto "pujaz/balanceador/src/comun/reparto"
)

// Submodulos del módulo Usuarios.
var Submodulos = []comun.Submodulo{
	{Nombre: "Registro y sesión", Funciones: []comun.Funcion{
		{Nombre: "Registrarse", Metodo: "POST", Patron: "/users", Reintento: false},
		{Nombre: "Iniciar sesión", Metodo: "POST", Patron: "/users/verify-credentials", Reintento: true}, // solo verifica
	}},
	{Nombre: "Perfil", Funciones: []comun.Funcion{
		{Nombre: "Ver perfil", Metodo: "GET", Patron: "/users/{id}", Reintento: true},
		{Nombre: "Actualizar nombre, correo o contraseña", Metodo: "PATCH", Patron: "/users/{id}", Reintento: false},
		{Nombre: "Eliminar cuenta", Metodo: "DELETE", Patron: "/users/{id}", Reintento: false},
	}},
}

// Interfaz reconoce la función de la ruta y se la pasa al Reparto del módulo.
type Interfaz struct {
	Politica *reparto.Politica
}

func (i Interfaz) Atender(w http.ResponseWriter, r *http.Request, ruta string) {
	f, ok := comun.Buscar(Submodulos, r.Method, ruta)
	if !ok {
		comun.NoEncontrado(w, r.Method+" "+ruta+" no es una función declarada del módulo usuarios")
		return
	}
	i.Politica.Atender(w, r, reparto.Peticion{Funcion: f.Nombre, Reintento: f.Reintento, Ruta: ruta})
}
