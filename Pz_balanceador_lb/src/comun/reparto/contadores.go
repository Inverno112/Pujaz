package reparto

import "sync"

// Cifras son las peticiones y fallos.
type Cifras struct {
	Peticiones int64 `json:"peticiones"`
	Fallos     int64 `json:"fallos"`
}

type clave struct{ funcion, url string }

// Contadores lleva las peticiones y fallos de un módulo por función y réplica.
type Contadores struct {
	mu sync.Mutex
	m  map[clave]*Cifras
}

func NuevosContadores() *Contadores { return &Contadores{m: map[clave]*Cifras{}} }

func (c *Contadores) Sumar(funcion, url string, fallo bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := clave{funcion, url}
	if c.m[k] == nil {
		c.m[k] = &Cifras{}
	}
	c.m[k].Peticiones++
	if fallo {
		c.m[k].Fallos++
	}
}

// PorReplica suma las cifras por url de réplica.
func (c *Contadores) PorReplica() map[string]Cifras {
	return c.sumar(func(k clave) string { return k.url })
}

// PorFuncion suma las cifras por función.
func (c *Contadores) PorFuncion() map[string]Cifras {
	return c.sumar(func(k clave) string { return k.funcion })
}

func (c *Contadores) sumar(por func(clave) string) map[string]Cifras {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]Cifras{}
	for k, v := range c.m {
		s := out[por(k)]
		s.Peticiones += v.Peticiones
		s.Fallos += v.Fallos
		out[por(k)] = s
	}
	return out
}
