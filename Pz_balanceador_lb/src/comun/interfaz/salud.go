package interfaz

import (
	"encoding/json"
	"net/http"
)

// Salud es la pieza Salud y estado.
type Salud struct {
	Cargada func() bool // de la Consulta al registro (allowed-to-use-below)
	Modulos []Modulo
}

// Health responde 200 solo cuando ya cargó la primera lista del registro.
func (s *Salud) Health(w http.ResponseWriter, _ *http.Request) {
	if !s.Cargada() {
		escribir(w, http.StatusServiceUnavailable, map[string]string{"status": "sin lista del registro"})
		return
	}
	escribir(w, http.StatusOK, map[string]string{"status": "ok"})
}

// Estado muestra, por módulo, las réplicas, las apartadas y lo que atendió cada una.
func (s *Salud) Estado(w http.ResponseWriter, _ *http.Request) {
	modulos := map[string]any{}
	for _, m := range s.Modulos {
		modulos[m.Nombre()] = m.Estado()
	}
	escribir(w, http.StatusOK, map[string]any{"listaCargada": s.Cargada(), "modulos": modulos})
}

func escribir(w http.ResponseWriter, estado int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(estado)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}
