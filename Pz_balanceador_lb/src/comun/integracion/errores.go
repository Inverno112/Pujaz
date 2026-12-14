package integracion

import (
	"encoding/json"
	"net/http"
)

// Respuestas de error del balanceador. No llevan un code del contrato: así el
// gateway registra la causa en su log y responde su INTERNAL genérico.
const (
	SinRespuestaDeReplica = http.StatusBadGateway         // 502: ninguna réplica respondió
	SinReplicas           = http.StatusServiceUnavailable // 503: el módulo no tiene réplicas
	TiempoAgotado         = http.StatusGatewayTimeout     // 504: se agotó el tiempo
)

// ResponderError escribe { "error": mensaje } con el estado dado.
func ResponderError(w http.ResponseWriter, estado int, mensaje string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(estado)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": mensaje})
}
