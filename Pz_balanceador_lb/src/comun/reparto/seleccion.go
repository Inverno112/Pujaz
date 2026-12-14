package reparto

import (
	"sync"

	"pujaz/balanceador/src/comun/integracion"
)

// Seleccion es la Selección por turnos de un módulo. Salta las réplicas
// apartadas; si todas lo están, prueba igual.
type Seleccion struct {
	Lista      *integracion.Lista
	Cuarentena *Cuarentena

	mu      sync.Mutex
	turno   uint64
	version uint64
}

func NuevaSeleccion(l *integracion.Lista, c *Cuarentena) *Seleccion {
	return &Seleccion{Lista: l, Cuarentena: c}
}

// Elegir devuelve una réplica que no esté en excluir.
// hay es false si el módulo no tiene réplicas en la lista.
func (s *Seleccion) Elegir(excluir map[string]bool) (rep integracion.Replica, ok, hay bool) {
	replicas, version := s.Lista.Replicas()
	if len(replicas) == 0 {
		return rep, false, false
	}
	s.mu.Lock()
	if version != s.version { // lista nueva: la cuarentena olvida a las que ya no están
		s.version = version
		vivas := map[string]bool{}
		for _, r := range replicas {
			vivas[r.URL] = true
		}
		s.Cuarentena.Conservar(vivas)
	}
	inicio := s.turno
	s.turno++
	s.mu.Unlock()

	n := uint64(len(replicas))
	var apartada *integracion.Replica
	for i := uint64(0); i < n; i++ {
		r := replicas[(inicio+i)%n]
		if excluir[r.URL] {
			continue
		}
		if s.Cuarentena.Apartada(r.URL) {
			if apartada == nil {
				apartada = &r
			}
			continue
		}
		return r, true, true
	}
	if apartada != nil {
		return *apartada, true, true
	}
	return rep, false, true
}
