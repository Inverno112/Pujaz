// Package subastas es el módulo Subastas de la descomposición dentro del balanceador.
// Tiene sus tres layers: interfaz → reparto → integracion. No usa a otros módulos.
package subastas

import (
	"net/http"

	cinteg "pujaz/balanceador/src/comun/integracion"
	cinterfaz "pujaz/balanceador/src/comun/interfaz"
	creparto "pujaz/balanceador/src/comun/reparto"
	"pujaz/balanceador/src/subastas/integracion"
	"pujaz/balanceador/src/subastas/interfaz"
	"pujaz/balanceador/src/subastas/reparto"
)

type Modulo struct {
	interfaz    interfaz.Interfaz
	integracion integracion.Integracion
	politica    *creparto.Politica
}

func Nuevo(t cinteg.Tiempos) *Modulo {
	i := integracion.Nueva(t)
	p := reparto.Nuevo(i)
	return &Modulo{interfaz: interfaz.Interfaz{Politica: p}, integracion: i, politica: p}
}

func (m *Modulo) Nombre() string { return "subastas" }

func (m *Modulo) Atender(w http.ResponseWriter, r *http.Request, ruta string) {
	m.interfaz.Atender(w, r, ruta)
}

func (m *Modulo) Estado() any { return m.politica.Estado() }

// Lista es la Copia local de la lista del módulo, que llena la Consulta al registro.
func (m *Modulo) Lista() *cinteg.Lista { return m.integracion.Lista }

// Funciones devuelve las funciones declaradas del módulo.
func (m *Modulo) Funciones() []cinterfaz.Funcion {
	var fs []cinterfaz.Funcion
	for _, s := range interfaz.Submodulos {
		fs = append(fs, s.Funciones...)
	}
	return fs
}
