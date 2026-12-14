// Package interfaz es la layer Interfaz del módulo Billetera: sus submódulos y las
// funciones que el balanceador atiende, con su ruta y si se pueden reintentar.
// Rutas de rest.md §7. Solo pasan estas funciones.
//
// El submódulo Movimientos automáticos (crear billetera, devolver, cobrar) llega
// por eventos y no pasa por el balanceador.
package interfaz

import (
	"net/http"

	comun "pujaz/balanceador/src/comun/interfaz"
	reparto "pujaz/balanceador/src/comun/reparto"
)

// Submodulos del módulo Billetera.
var Submodulos = []comun.Submodulo{
	{Nombre: "Saldo", Funciones: []comun.Funcion{
		{Nombre: "Ver saldo e historial", Metodo: "GET", Patron: "/users/{id}/wallet", Reintento: true},
		{Nombre: "Recargar con código promocional", Metodo: "POST", Patron: "/users/{id}/wallet/deposits", Reintento: false},
	}},
	// Recargas con la pasarela de pagos (Rapyd o Wompi). Iniciar crea una recarga: no se repite.
	// Confirmar es idempotente (acredita una sola vez): se puede repetir en otra réplica.
	{Nombre: "Recargas con pasarela de pagos", Funciones: []comun.Funcion{
		{Nombre: "Iniciar recarga con tarjeta", Metodo: "POST", Patron: "/users/{id}/wallet/topups", Reintento: false},
		{Nombre: "Confirmar recarga con tarjeta", Metodo: "POST", Patron: "/users/{id}/wallet/topups/confirm", Reintento: true},
	}},
	{Nombre: "Reservas", Funciones: []comun.Funcion{
		{Nombre: "Reservar monto al pujar", Metodo: "POST", Patron: "/users/{id}/wallet/reservations", Reintento: false},
		{Nombre: "Liberar reserva", Metodo: "POST", Patron: "/users/{id}/wallet/reservations/{r}/release", Reintento: true}, // idempotente por contrato
	}},
}

// Interfaz reconoce la función de la ruta y se la pasa al Reparto del módulo.
type Interfaz struct {
	Politica *reparto.Politica
}

func (i Interfaz) Atender(w http.ResponseWriter, r *http.Request, ruta string) {
	f, ok := comun.Buscar(Submodulos, r.Method, ruta)
	if !ok {
		comun.NoEncontrado(w, r.Method+" "+ruta+" no es una función declarada del módulo billetera")
		return
	}
	i.Politica.Atender(w, r, reparto.Peticion{Funcion: f.Nombre, Reintento: f.Reintento, Ruta: ruta})
}
