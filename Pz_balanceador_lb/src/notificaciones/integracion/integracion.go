// Package integracion es la layer Integración del módulo Notificaciones: su Copia local
// de la lista y su Reenvío HTTP hacia las réplicas de Pz_notificaciones_cl.
package integracion

import comun "pujaz/balanceador/src/comun/integracion"

type Integracion struct {
	Lista   *comun.Lista   // Copia local de la lista: las réplicas vivas de Pz_notificaciones_cl
	Reenvio *comun.Reenvio // Reenvío HTTP
}

func Nueva(t comun.Tiempos) Integracion {
	return Integracion{Lista: &comun.Lista{}, Reenvio: comun.NuevoReenvio(t.Conexion, t.Respuesta)}
}
