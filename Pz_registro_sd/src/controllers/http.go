// Package controllers es la layer Interfaz del registro: Enrutador, Recepción de
// latidos y bajas, Validación de la entrada, Consulta de módulos y Salud.
package controllers

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"pujaz/registro/src/services"
)

const maxCuerpo = 4 << 10 // 4 KB

// Latido es el cuerpo de POST /latidos.
type Latido struct {
	Modulo string `json:"modulo"`
	ID     string `json:"id"`
	URL    string `json:"url"`
}

type replicaJSON struct {
	ID           string    `json:"id"`
	URL          string    `json:"url"`
	UltimoLatido time.Time `json:"ultimoLatido"`
}

// Enrutador lleva cada petición a su manejador.
func Enrutador(reg *services.Registro) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /latidos", recibirLatido(reg))
	mux.HandleFunc("DELETE /latidos/{modulo}/{id}", recibirBaja(reg))
	mux.HandleFunc("GET /modulos", consultarModulos(reg))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		responder(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	return mux
}

func recibirLatido(reg *services.Registro) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var l Latido
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCuerpo))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&l); err != nil {
			responderError(w, http.StatusBadRequest, "cuerpo inválido")
			return
		}
		if err := ValidarLatido(l); err != nil {
			responderError(w, http.StatusBadRequest, err.Error())
			return
		}
		reg.Latido(l.Modulo, l.ID, l.URL)
		w.WriteHeader(http.StatusNoContent)
	}
}

func recibirBaja(reg *services.Registro) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		modulo, id := r.PathValue("modulo"), r.PathValue("id")
		if err := validarModuloID(modulo, id); err != nil {
			responderError(w, http.StatusBadRequest, err.Error())
			return
		}
		if reg.Baja(modulo, id) {
			log.Printf("baja: %s %s", modulo, id)
		}
		w.WriteHeader(http.StatusNoContent) // también si no estaba: la baja es idempotente
	}
}

func consultarModulos(reg *services.Registro) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		if !reg.Listo() {
			w.Header().Set("Retry-After", "5")
			responderError(w, http.StatusServiceUnavailable, "el registro está arrancando y la lista puede estar incompleta")
			return
		}
		salida := map[string][]replicaJSON{}
		for modulo, replicas := range reg.Lista() {
			lista := make([]replicaJSON, 0, len(replicas))
			for _, rep := range replicas {
				lista = append(lista, replicaJSON{ID: rep.ID, URL: rep.URL, UltimoLatido: rep.UltimoLatido.UTC()})
			}
			salida[modulo] = lista
		}
		responder(w, http.StatusOK, map[string]any{"modulos": salida})
	}
}

var idValido = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?$`)

// ValidarLatido es la pieza Validación de la entrada.
func ValidarLatido(l Latido) error {
	if err := validarModuloID(l.Modulo, l.ID); err != nil {
		return err
	}
	return validarURL(l.URL)
}

func validarModuloID(modulo, id string) error {
	if !services.EsModulo(modulo) {
		return fmt.Errorf("modulo desconocido: %q", modulo)
	}
	if !idValido.MatchString(id) {
		return errors.New("id inválido")
	}
	return nil
}

// La url debe ser http://IP:puerto, sin ruta, credenciales ni query.
func validarURL(texto string) error {
	u, err := url.Parse(texto)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return errors.New("url debe tener la forma http://IP:puerto")
	}
	host, puerto, err := net.SplitHostPort(u.Host)
	if err != nil || net.ParseIP(host) == nil {
		return errors.New("url debe tener la forma http://IP:puerto")
	}
	if p, err := strconv.Atoi(puerto); err != nil || p < 1 || p > 65535 {
		return errors.New("puerto inválido")
	}
	return nil
}

func responder(w http.ResponseWriter, estado int, cuerpo any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(estado)
	_ = json.NewEncoder(w).Encode(cuerpo)
}

func responderError(w http.ResponseWriter, estado int, mensaje string) {
	responder(w, estado, map[string]string{"error": mensaje})
}
