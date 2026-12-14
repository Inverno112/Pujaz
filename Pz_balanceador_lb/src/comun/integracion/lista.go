// Package integracion tiene lo común de la layer Integración: la Consulta al
// registro, las Respuestas de error y la mecánica del Reenvío HTTP y de la
// Copia local de la lista, que cada módulo instancia en su propia layer.
package integracion

import "sync/atomic"

// Replica es una réplica de un módulo, como la entrega el registro.
type Replica struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

type estado struct {
	replicas []Replica
	version  uint64
}

// Lista es la Copia local de la lista de un módulo: la última lista buena del
// registro. Se reemplaza entera, así una petición en curso nunca ve una lista a medias.
type Lista struct {
	actual atomic.Pointer[estado]
}

// Reemplazar pone una lista nueva. La lista recibida no se debe modificar después.
func (l *Lista) Reemplazar(replicas []Replica) {
	var v uint64
	if e := l.actual.Load(); e != nil {
		v = e.version
	}
	l.actual.Store(&estado{replicas: replicas, version: v + 1})
}

// Replicas devuelve las réplicas y la versión de la lista.
func (l *Lista) Replicas() ([]Replica, uint64) {
	if e := l.actual.Load(); e != nil {
		return e.replicas, e.version
	}
	return nil, 0
}

// Cargada dice si ya llegó la primera lista del registro.
func (l *Lista) Cargada() bool { return l.actual.Load() != nil }
