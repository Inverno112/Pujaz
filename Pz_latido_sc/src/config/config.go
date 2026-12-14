// Package config es la pieza Configuración (layer Integración) del latido.
package config

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// Config es lo que el latido necesita saber de su réplica y del registro.
type Config struct {
	Modulo    string        // módulo de la descomposición, p. ej. "subastas"
	Puerto    int           // puerto del microservicio en el Pod
	RutaSalud string        // p. ej. "/health"
	Registro  string        // host:puerto del Service sin IP propia del registro
	Intervalo time.Duration // cada cuánto se envía el latido
	ID        string        // nombre del Pod
	URL       string        // http://IP_DEL_POD:PUERTO
}

// Leer arma la configuración con las variables de entorno.
func Leer(getenv func(string) string) (Config, error) {
	c := Config{
		Modulo:    getenv("MODULO"),
		RutaSalud: getenv("RUTA_SALUD"),
		Registro:  getenv("REGISTRO"),
		ID:        getenv("POD_NAME"),
		Intervalo: 5 * time.Second,
	}
	if c.RutaSalud == "" {
		c.RutaSalud = "/health"
	}
	if c.Registro == "" {
		c.Registro = "pz-registro-sd:8500"
	}
	if c.Modulo == "" || c.ID == "" {
		return c, fmt.Errorf("faltan MODULO o POD_NAME")
	}
	if !strings.HasPrefix(c.RutaSalud, "/") {
		return c, fmt.Errorf("RUTA_SALUD debe empezar con /")
	}
	p, err := strconv.Atoi(getenv("PUERTO"))
	if err != nil || p < 1 || p > 65535 {
		return c, fmt.Errorf("PUERTO inválido: %q", getenv("PUERTO"))
	}
	c.Puerto = p
	ip := net.ParseIP(getenv("POD_IP"))
	if ip == nil {
		return c, fmt.Errorf("POD_IP inválida: %q", getenv("POD_IP"))
	}
	c.URL = "http://" + net.JoinHostPort(ip.String(), strconv.Itoa(p))
	if _, _, err := net.SplitHostPort(c.Registro); err != nil {
		return c, fmt.Errorf("REGISTRO debe ser host:puerto: %q", c.Registro)
	}
	if v := getenv("INTERVALO"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return c, fmt.Errorf("INTERVALO inválido: %q", v)
		}
		c.Intervalo = d
	}
	return c, nil
}

// URLSalud es la dirección local que revisa la Comprobación de salud.
func (c Config) URLSalud() string {
	return "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(c.Puerto)) + c.RutaSalud
}
