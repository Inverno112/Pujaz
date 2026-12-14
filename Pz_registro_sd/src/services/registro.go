// Package services es la layer Lógica del registro.
package services

import (
	"sort"
	"time"

	"pujaz/registro/src/store"
)

// Modulos son los módulos de la descomposición a los que el balanceador enruta.
var Modulos = []string{"usuarios", "billetera", "subastas", "catalogo", "postpuja", "notificaciones"}

// EsModulo dice si el nombre es uno de los módulos enrutables.
func EsModulo(nombre string) bool {
	for _, m := range Modulos {
		if m == nombre {
			return true
		}
	}
	return false
}

// Registro reúne las piezas de la layer: Registro de latidos, Vencimiento,
// Control de arranque y Armado de la lista.
type Registro struct {
	tabla  *store.Tabla
	ahora  func() time.Time // en las pruebas se reemplaza por un reloj simulado
	ttl    time.Duration    // tiempo sin latido para retirar una réplica
	inicio time.Time
	espera time.Duration // tiempo en que no se responden consultas al arrancar
}

func NuevoRegistro(tabla *store.Tabla, ahora func() time.Time, ttl, espera time.Duration) *Registro {
	return &Registro{tabla: tabla, ahora: ahora, ttl: ttl, inicio: ahora(), espera: espera}
}

// Latido agrega la réplica o renueva la hora de su último latido.
func (r *Registro) Latido(modulo, id, url string) {
	r.tabla.Poner(modulo, store.Replica{ID: id, URL: url, UltimoLatido: r.ahora()})
}

// Baja retira la réplica. Devuelve false si no estaba.
func (r *Registro) Baja(modulo, id string) bool {
	return r.tabla.Quitar(modulo, id)
}

// Vencer retira las réplicas con más de ttl sin latido y las devuelve por módulo.
func (r *Registro) Vencer() map[string][]store.Replica {
	limite := r.ahora().Add(-r.ttl)
	return r.tabla.QuitarSi(func(rep store.Replica) bool { return rep.UltimoLatido.Before(limite) })
}

// Listo dice si ya pasó la espera de arranque. Antes de eso la lista podría
// estar incompleta, porque no han llegado los latidos de todas las réplicas.
func (r *Registro) Listo() bool {
	return !r.ahora().Before(r.inicio.Add(r.espera))
}

// Lista arma la lista de réplicas vivas por módulo, ordenada por id.
// Incluye todos los módulos enrutables, aunque no tengan réplicas.
func (r *Registro) Lista() map[string][]store.Replica {
	limite := r.ahora().Add(-r.ttl)
	copia := r.tabla.Copia()
	lista := make(map[string][]store.Replica, len(Modulos))
	for _, m := range Modulos {
		vivas := []store.Replica{}
		for _, rep := range copia[m] {
			if !rep.UltimoLatido.Before(limite) {
				vivas = append(vivas, rep)
			}
		}
		sort.Slice(vivas, func(i, j int) bool { return vivas[i].ID < vivas[j].ID })
		lista[m] = vivas
	}
	return lista
}
