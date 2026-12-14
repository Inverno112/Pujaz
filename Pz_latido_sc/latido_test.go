package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pujaz/latido/src/config"
	"pujaz/latido/src/health"
	"pujaz/latido/src/registry"
	"pujaz/latido/src/scheduler"
)

// registroFalso guarda lo que recibe una copia del registro.
type registroFalso struct {
	mu       sync.Mutex
	latidos  []string
	bajas    []string
	srv      *httptest.Server
	demorado time.Duration
}

func nuevoRegistro(t *testing.T, demora time.Duration) *registroFalso {
	r := &registroFalso{demorado: demora}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		time.Sleep(r.demorado)
		cuerpo, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		defer r.mu.Unlock()
		switch {
		case req.Method == "POST" && req.URL.Path == "/latidos":
			r.latidos = append(r.latidos, string(cuerpo))
		case req.Method == "DELETE" && strings.HasPrefix(req.URL.Path, "/latidos/"):
			r.bajas = append(r.bajas, req.URL.Path)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *registroFalso) dir() string { return strings.TrimPrefix(r.srv.URL, "http://") }
func (r *registroFalso) cuenta() (int, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.latidos), len(r.bajas)
}

type fijas []string

func (f fijas) Direcciones(context.Context) ([]string, error) { return f, nil }

func cfg() config.Config {
	return config.Config{Modulo: "subastas", ID: "pz-subastas-cl-abc", URL: "http://10.0.0.7:8081", Intervalo: 20 * time.Millisecond}
}

func servicio(t *testing.T, estado int, demora time.Duration) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(demora)
		w.WriteHeader(estado)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/health"
}

func TestServicioSanoLatidoALasDosCopias(t *testing.T) {
	a, b := nuevoRegistro(t, 0), nuevoRegistro(t, 0)
	av := registry.NuevoAvisador(cfg(), fijas{a.dir(), b.dir()})
	c := health.NuevoComprobador(servicio(t, 200, 0), av.Latido)
	sano, avisados := c.Ronda(context.Background())
	if !sano || avisados != 2 {
		t.Fatalf("sano=%v avisados=%d", sano, avisados)
	}
	if !strings.Contains(a.latidos[0], `"url":"http://10.0.0.7:8081"`) || !strings.Contains(a.latidos[0], `"modulo":"subastas"`) {
		t.Fatalf("cuerpo: %s", a.latidos[0])
	}
}

func TestServicioEnfermoElLatidoCalla(t *testing.T) {
	a := nuevoRegistro(t, 0)
	av := registry.NuevoAvisador(cfg(), fijas{a.dir()})
	for _, estado := range []int{500, 503, 404} {
		c := health.NuevoComprobador(servicio(t, estado, 0), av.Latido)
		if sano, _ := c.Ronda(context.Background()); sano {
			t.Fatalf("%d contó como sano", estado)
		}
	}
	if l, _ := a.cuenta(); l != 0 {
		t.Fatalf("envió %d latidos con el servicio enfermo", l)
	}
}

func TestServicioLentoCuentaComoEnfermo(t *testing.T) {
	a := nuevoRegistro(t, 0)
	av := registry.NuevoAvisador(cfg(), fijas{a.dir()})
	c := health.NuevoComprobador(servicio(t, 200, 300*time.Millisecond), av.Latido)
	c.Limite = 100 * time.Millisecond
	if sano, _ := c.Ronda(context.Background()); sano {
		t.Fatal("un servicio que no responde a tiempo no está sano")
	}
}

func TestServicioCaidoCuentaComoEnfermo(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	dir := l.Addr().String()
	l.Close()
	c := health.NuevoComprobador("http://"+dir+"/health", func(context.Context) int { t.Fatal("no debe avisar"); return 0 })
	if sano, _ := c.Ronda(context.Background()); sano {
		t.Fatal("servicio caído contó como sano")
	}
}

func TestUnRegistroCaidoNoFrenaAlOtro(t *testing.T) {
	lento := nuevoRegistro(t, time.Second) // no responde a tiempo
	bien := nuevoRegistro(t, 0)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	caido := l.Addr().String()
	l.Close()
	av := registry.NuevoAvisador(cfg(), fijas{lento.dir(), caido, bien.dir()})
	av.Limite = 200 * time.Millisecond
	inicio := time.Now()
	if n := av.Latido(context.Background()); n != 1 {
		t.Fatalf("avisados = %d, quería 1", n)
	}
	if d := time.Since(inicio); d > time.Second {
		t.Fatalf("tardó %s: las copias deben avisarse en paralelo y con límite", d)
	}
}

func TestApagadoPideLaBaja(t *testing.T) {
	a, b := nuevoRegistro(t, 0), nuevoRegistro(t, 0)
	av := registry.NuevoAvisador(cfg(), fijas{a.dir(), b.dir()})
	c := health.NuevoComprobador(servicio(t, 200, 0), av.Latido)
	var rondas atomic.Int32
	tm := scheduler.Temporizador{Intervalo: 20 * time.Millisecond, Comprobar: c.Ronda,
		Informe: func(bool, int) { rondas.Add(1) }}

	ctx, apagar := context.WithCancel(context.Background())
	listo := make(chan int)
	go func() { listo <- scheduler.Apagado(ctx, tm, av.Baja, time.Second) }()
	time.Sleep(110 * time.Millisecond)
	apagar() // SIGTERM
	if n := <-listo; n != 2 {
		t.Fatalf("baja enviada a %d copias", n)
	}
	if rondas.Load() < 3 {
		t.Fatalf("solo %d rondas: la primera debe salir al arrancar y luego cada intervalo", rondas.Load())
	}
	latidos, bajas := a.cuenta()
	if latidos < 3 || bajas != 1 || a.bajas[0] != "/latidos/subastas/pz-subastas-cl-abc" {
		t.Fatalf("latidos=%d bajas=%v", latidos, a.bajas)
	}
	despues, _ := a.cuenta()
	time.Sleep(60 * time.Millisecond)
	if ahora, _ := a.cuenta(); ahora != despues {
		t.Fatal("siguió enviando latidos después del apagado")
	}
}

func TestConfiguracion(t *testing.T) {
	env := map[string]string{"MODULO": "notificaciones", "PUERTO": "8000", "RUTA_SALUD": "/healthz",
		"POD_NAME": "pz-notificaciones-cl-1", "POD_IP": "10.244.1.5", "REGISTRO": "pz-registro-sd:8500"}
	c, err := config.Leer(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if c.URL != "http://10.244.1.5:8000" || c.URLSalud() != "http://127.0.0.1:8000/healthz" || c.Intervalo != 5*time.Second {
		t.Fatalf("%+v %s", c, c.URLSalud())
	}
	for _, malo := range []string{"PUERTO", "POD_IP", "MODULO", "POD_NAME"} {
		copia := map[string]string{}
		for k, v := range env {
			copia[k] = v
		}
		copia[malo] = ""
		if _, err := config.Leer(func(k string) string { return copia[k] }); err == nil {
			t.Errorf("sin %s debió fallar", malo)
		}
	}
}
