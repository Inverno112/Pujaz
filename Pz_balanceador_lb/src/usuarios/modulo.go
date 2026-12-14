// Package usuarios es el módulo Usuarios de la descomposición dentro del balanceador.
// Tiene sus tres layers: interfaz → reparto → integracion. No usa a otros módulos.
package usuarios

import (
	"net/http"

	cinteg "pujaz/balanceador/src/comun/integracion"
	cinterfaz "pujaz/balanceador/src/comun/interfaz"
	creparto "pujaz/balanceador/src/comun/reparto"
	"pujaz/balanceador/src/usuarios/integracion"
	"pujaz/balanceador/src/usuarios/interfaz"
	"pujaz/balanceador/src/usuarios/reparto"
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

func (m *Modulo) Nombre() string { return "usuarios" }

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
