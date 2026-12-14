// Package store es la layer Almacenamiento del registro: la tabla de réplicas en memoria.
package store

import (
	"sync"
	"time"
)

// Replica es una réplica de un módulo tal como la guarda la tabla.
type Replica struct {
	ID           string
	URL          string
	UltimoLatido time.Time
}

// Tabla guarda módulo → id → réplica. Es segura para accesos simultáneos.
type Tabla struct {
	mu      sync.Mutex
	modulos map[string]map[string]Replica
}

func NuevaTabla() *Tabla {
	return &Tabla{modulos: map[string]map[string]Replica{}}
}

// Poner agrega la réplica o renueva su último latido.
func (t *Tabla) Poner(modulo string, r Replica) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.modulos[modulo] == nil {
		t.modulos[modulo] = map[string]Replica{}
	}
	t.modulos[modulo][r.ID] = r
}

// Quitar retira la réplica. Devuelve false si no estaba.
func (t *Tabla) Quitar(modulo, id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.modulos[modulo][id]; !ok {
		return false
	}
	delete(t.modulos[modulo], id)
	return true
}

// QuitarSi retira las réplicas para las que vencida devuelve true y las devuelve por módulo.
func (t *Tabla) QuitarSi(vencida func(Replica) bool) map[string][]Replica {
	t.mu.Lock()
	defer t.mu.Unlock()
	quitadas := map[string][]Replica{}
	for modulo, replicas := range t.modulos {
		for id, r := range replicas {
			if vencida(r) {
				delete(replicas, id)
				quitadas[modulo] = append(quitadas[modulo], r)
			}
		}
	}
	return quitadas
}

// Copia devuelve una copia de la tabla, que se puede leer sin bloquearla.
func (t *Tabla) Copia() map[string][]Replica {
	t.mu.Lock()
	defer t.mu.Unlock()
	copia := make(map[string][]Replica, len(t.modulos))
	for modulo, replicas := range t.modulos {
		lista := make([]Replica, 0, len(replicas))
		for _, r := range replicas {
			lista = append(lista, r)
		}
		copia[modulo] = lista
	}
	return copia
}
