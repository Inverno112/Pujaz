package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"pujaz/registro/src/controllers"
	"pujaz/registro/src/services"
	"pujaz/registro/src/store"
)

// reloj simulado
type reloj struct {
	mu sync.Mutex
	t  time.Time
}

func (r *reloj) ahora() time.Time      { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *reloj) pasar(d time.Duration) { r.mu.Lock(); r.t = r.t.Add(d); r.mu.Unlock() }

func nuevo(t *testing.T) (*reloj, *services.Registro, http.Handler) {
	t.Helper()
	rl := &reloj{t: time.Date(2026, 12, 11, 18, 0, 0, 0, time.UTC)}
	reg := services.NuevoRegistro(store.NuevaTabla(), rl.ahora, 15*time.Second, 15*time.Second)
	return rl, reg, controllers.Enrutador(reg)
}

func pedir(h http.Handler, metodo, ruta, cuerpo string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(metodo, ruta, strings.NewReader(cuerpo)))
	return w
}

func latido(h http.Handler, modulo, id, url string) int {
	return pedir(h, "POST", "/latidos", `{"modulo":"`+modulo+`","id":"`+id+`","url":"`+url+`"}`).Code
}

type lista struct {
	Modulos map[string][]struct{ ID, URL string } `json:"modulos"`
}

func consultar(t *testing.T, h http.Handler) lista {
	t.Helper()
	w := pedir(h, "GET", "/modulos", "")
	if w.Code != 200 {
		t.Fatalf("GET /modulos = %d", w.Code)
	}
	var l lista
	if err := json.Unmarshal(w.Body.Bytes(), &l); err != nil {
		t.Fatal(err)
	}
	return l
}

func TestEsperaDeArranque(t *testing.T) {
	rl, _, h := nuevo(t)
	if w := pedir(h, "GET", "/modulos", ""); w.Code != 503 {
		t.Fatalf("antes de la espera: %d, quería 503", w.Code)
	}
	if latido(h, "subastas", "pz-subastas-1", "http://10.0.0.1:8081") != 204 {
		t.Fatal("el latido debe aceptarse durante la espera")
	}
	rl.pasar(15 * time.Second)
	l := consultar(t, h)
	if len(l.Modulos["subastas"]) != 1 {
		t.Fatalf("subastas = %v", l.Modulos["subastas"])
	}
	if len(l.Modulos) != 6 {
		t.Fatalf("la lista debe traer los 6 módulos, trae %d", len(l.Modulos))
	}
}

func TestVencimientoConRelojSimulado(t *testing.T) {
	rl, reg, h := nuevo(t)
	rl.pasar(20 * time.Second)
	latido(h, "subastas", "a", "http://10.0.0.1:8081")
	latido(h, "subastas", "b", "http://10.0.0.2:8081")
	rl.pasar(10 * time.Second)
	latido(h, "subastas", "b", "http://10.0.0.2:8081") // b renueva, a no
	rl.pasar(6 * time.Second)                          // a lleva 16 s sin latido

	l := consultar(t, h)
	if got := l.Modulos["subastas"]; len(got) != 1 || got[0].ID != "b" {
		t.Fatalf("la lista no debe incluir a la vencida: %v", got)
	}
	quitadas := reg.Vencer()
	if len(quitadas["subastas"]) != 1 || quitadas["subastas"][0].ID != "a" {
		t.Fatalf("Vencer = %v", quitadas)
	}
	if len(reg.Vencer()) != 0 {
		t.Fatal("no debe vencer dos veces")
	}
}

func TestListaOrdenadaPorID(t *testing.T) {
	rl, _, h := nuevo(t)
	rl.pasar(15 * time.Second)
	for _, id := range []string{"c", "a", "b"} {
		latido(h, "billetera", id, "http://10.0.0.9:8082")
	}
	got := consultar(t, h).Modulos["billetera"]
	if len(got) != 3 || got[0].ID != "a" || got[1].ID != "b" || got[2].ID != "c" {
		t.Fatalf("orden: %v", got)
	}
}

func TestBaja(t *testing.T) {
	rl, _, h := nuevo(t)
	rl.pasar(15 * time.Second)
	latido(h, "usuarios", "u1", "http://10.0.0.3:8080")
	if c := pedir(h, "DELETE", "/latidos/usuarios/u1", "").Code; c != 204 {
		t.Fatalf("baja = %d", c)
	}
	if c := pedir(h, "DELETE", "/latidos/usuarios/u1", "").Code; c != 204 {
		t.Fatalf("baja repetida = %d, debe ser idempotente", c)
	}
	if got := consultar(t, h).Modulos["usuarios"]; len(got) != 0 {
		t.Fatalf("después de la baja: %v", got)
	}
}

func TestValidacionDeLaEntrada(t *testing.T) {
	_, _, h := nuevo(t)
	casos := map[string]string{
		"módulo desconocido":      `{"modulo":"cierre","id":"x","url":"http://10.0.0.1:80"}`,
		"url con nombre":          `{"modulo":"subastas","id":"x","url":"http://pz-subastas-cl:8081"}`,
		"url con ruta":            `{"modulo":"subastas","id":"x","url":"http://10.0.0.1:8081/health"}`,
		"url https":               `{"modulo":"subastas","id":"x","url":"https://10.0.0.1:8081"}`,
		"sin puerto":              `{"modulo":"subastas","id":"x","url":"http://10.0.0.1"}`,
		"id vacío":                `{"modulo":"subastas","id":"","url":"http://10.0.0.1:8081"}`,
		"id con caracteres raros": `{"modulo":"subastas","id":"a/b","url":"http://10.0.0.1:8081"}`,
		"campo de más":            `{"modulo":"subastas","id":"x","url":"http://10.0.0.1:8081","otro":1}`,
		"no es JSON":              `hola`,
		"cuerpo de más de 4 KB":   `{"modulo":"subastas","id":"x","url":"http://10.0.0.1:8081","p":"` + strings.Repeat("a", 5000) + `"}`,
	}
	for nombre, cuerpo := range casos {
		if c := pedir(h, "POST", "/latidos", cuerpo).Code; c != 400 {
			t.Errorf("%s: %d, quería 400", nombre, c)
		}
	}
	if c := pedir(h, "DELETE", "/latidos/otro/x", "").Code; c != 400 {
		t.Errorf("baja de módulo desconocido: %d", c)
	}
}

func TestSalud(t *testing.T) {
	_, _, h := nuevo(t)
	if c := pedir(h, "GET", "/health", "").Code; c != 200 {
		t.Fatalf("health = %d", c)
	}
}
