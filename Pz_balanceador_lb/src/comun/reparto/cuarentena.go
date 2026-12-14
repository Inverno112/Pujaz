// Package reparto tiene la mecánica de la layer Reparto: Política de reintento,
// Selección por turnos, Cuarentena de réplicas y Contadores. Cada módulo crea
// sus propias piezas con ella en su layer Reparto, con su propio estado.
package reparto

import (
	"sync"
	"time"
)

// Cuarentena aparta por un tiempo la réplica que no aceptó la conexión.
type Cuarentena struct {
	mu       sync.Mutex
	hasta    map[string]time.Time // url → fin de la cuarentena
	Duracion time.Duration
	Ahora    func() time.Time
}

func NuevaCuarentena(d time.Duration) *Cuarentena {
	return &Cuarentena{hasta: map[string]time.Time{}, Duracion: d, Ahora: time.Now}
}

func (c *Cuarentena) Apartar(url string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.hasta[url] = c.Ahora().Add(c.Duracion)
}

func (c *Cuarentena) Apartada(url string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	fin, ok := c.hasta[url]
	if ok && !c.Ahora().Before(fin) {
		delete(c.hasta, url)
		return false
	}
	return ok
}

// Conservar saca de la cuarentena las réplicas que ya no están en la lista.
func (c *Cuarentena) Conservar(vivas map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for url := range c.hasta {
		if !vivas[url] {
			delete(c.hasta, url)
		}
	}
}
