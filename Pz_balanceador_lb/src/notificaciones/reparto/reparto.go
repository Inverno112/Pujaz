// Package reparto es la layer Reparto del módulo Notificaciones: su Política de
// reintento, su Selección por turnos, su Cuarentena de réplicas y sus Contadores.
// Si las réplicas de Notificaciones fallan, los demás módulos no se enteran.
package reparto

import (
	"time"

	comun "pujaz/balanceador/src/comun/reparto"
	"pujaz/balanceador/src/notificaciones/integracion"
)

const (
	cuarentena = 10 * time.Second // tiempo que se aparta una réplica que no aceptó la conexión
	intentos   = 2                // en réplicas distintas
)

func Nuevo(i integracion.Integracion) *comun.Politica {
	c := comun.NuevaCuarentena(cuarentena)
	return &comun.Politica{
		Modulo:     "notificaciones",
		Seleccion:  comun.NuevaSeleccion(i.Lista, c),
		Cuarentena: c,
		Contadores: comun.NuevosContadores(),
		Reenvio:    i.Reenvio,
		Intentos:   intentos,
	}
}
