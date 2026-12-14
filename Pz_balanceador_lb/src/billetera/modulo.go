// Package billetera es el módulo Billetera de la descomposición dentro del balanceador.
// Tiene sus tres layers: interfaz → reparto → integracion. No usa a otros módulos.
package billetera

import (
	"net/http"

	"pujaz/balanceador/src/billetera/integracion"
	"pujaz/balanceador/src/billetera/interfaz"
	"pujaz/balanceador/src/billetera/reparto"
	cinteg "pujaz/balanceador/src/comun/integracion"
	cinterfaz "pujaz/balanceador/src/comun/interfaz"
	creparto "pujaz/balanceador/src/comun/reparto"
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

func (m *Modulo) Nombre() string { return "billetera" }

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
