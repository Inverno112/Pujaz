package main

import (
	"context"
	"encoding/json"
	"go/parser"
	"go/token"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pujaz/balanceador/src/comun/integracion"
	"pujaz/balanceador/src/comun/interfaz"
)

// replica es un microservicio falso que cuenta lo que recibe.
type replica struct {
	srv    *httptest.Server
	hits   atomic.Int64
	mu     sync.Mutex
	vistas []string // "MÉTODO ruta?query"
	xff    string
}

func nuevaReplica(t *testing.T, h func(w http.ResponseWriter, r *http.Request)) *replica {
	rp := &replica{}
	rp.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rp.hits.Add(1)
		rp.mu.Lock()
		vista := r.Method + " " + r.URL.Path
		if r.URL.RawQuery != "" {
			vista += "?" + r.URL.RawQuery
		}
		rp.vistas = append(rp.vistas, vista)
		rp.xff = r.Header.Get("X-Forwarded-For")
		rp.mu.Unlock()
		if h != nil {
			h(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ok":true}`)
	}))
	t.Cleanup(rp.srv.Close)
	return rp
}

func (rp *replica) rep(id string) integracion.Replica {
	return integracion.Replica{ID: id, URL: rp.srv.URL}
}

// direccionMuerta devuelve una url donde nadie escucha.
func direccionMuerta(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dir := l.Addr().String()
	l.Close()
	return "http://" + dir
}

// armar levanta el balanceador con listas fijas por módulo (sin registro).
func armar(t *testing.T, listas map[string][]integracion.Replica) (*httptest.Server, map[string]Modulo) {
	t.Helper()
	h, _, modulos := Armar(integracion.Tiempos{Conexion: 200 * time.Millisecond, Respuesta: 500 * time.Millisecond}, fijas{})
	porNombre := map[string]Modulo{}
	for _, m := range modulos {
		porNombre[m.Nombre()] = m
		if reps, ok := listas[m.Nombre()]; ok {
			m.Lista().Reemplazar(reps)
		}
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv, porNombre
}

func pedir(t *testing.T, srv *httptest.Server, metodo, ruta, cuerpo string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(metodo, srv.URL+ruta, strings.NewReader(cuerpo))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestTurnosParejos(t *testing.T) {
	a, b := nuevaReplica(t, nil), nuevaReplica(t, nil)
	srv, _ := armar(t, map[string][]integracion.Replica{"subastas": {a.rep("a"), b.rep("b")}})
	for i := 0; i < 100; i++ {
		if c, _ := pedir(t, srv, "GET", "/subastas/auctions", ""); c != 200 {
			t.Fatalf("petición %d: %d", i, c)
		}
	}
	if a.hits.Load() != 50 || b.hits.Load() != 50 {
		t.Fatalf("reparto a=%d b=%d", a.hits.Load(), b.hits.Load())
	}
}

func TestQuitaElPrefijoYConservaLaQuery(t *testing.T) {
	a := nuevaReplica(t, nil)
	srv, _ := armar(t, map[string][]integracion.Replica{"subastas": {a.rep("a")}})
	pedir(t, srv, "GET", "/subastas/auctions?ids=1,2", "")
	if a.vistas[0] != "GET /auctions?ids=1,2" {
		t.Fatalf("llegó %q", a.vistas[0])
	}
	if a.xff == "" {
		t.Fatal("falta X-Forwarded-For")
	}
}

// Cada función de la tabla llega al servicio de su módulo, sin el prefijo.
func TestCadaFuncionLlegaASuModulo(t *testing.T) {
	reps := map[string]*replica{}
	listas := map[string][]integracion.Replica{}
	for _, m := range nombres {
		reps[m] = nuevaReplica(t, nil)
		listas[m] = []integracion.Replica{reps[m].rep(m)}
	}
	srv, modulos := armar(t, listas)
	if len(modulos) != len(nombres) {
		t.Fatalf("hay %d módulos, quería %d", len(modulos), len(nombres))
	}
	n := 0
	for _, m := range nombres {
		for _, f := range modulos[m].Funciones() {
			n++
			ruta := f.Patron
			for _, x := range []string{"{id}", "{r}", "{userId}", "{archivo}"} {
				ruta = strings.ReplaceAll(ruta, x, "x1")
			}
			antes := reps[m].hits.Load()
			if c, _ := pedir(t, srv, f.Metodo, "/"+m+ruta, "{}"); c != 200 {
				t.Errorf("%s %s /%s%s = %d", m, f.Nombre, m, ruta, c)
				continue
			}
			if reps[m].hits.Load() != antes+1 {
				t.Errorf("%s no llegó al módulo %s", f.Nombre, m)
			}
			if ultima := reps[m].vistas[len(reps[m].vistas)-1]; ultima != f.Metodo+" "+ruta {
				t.Errorf("%s llegó como %q", f.Nombre, ultima)
			}
		}
	}
	total := int64(0)
	for _, r := range reps {
		total += r.hits.Load()
	}
	if total != int64(n) {
		t.Fatalf("llegaron %d peticiones, quería %d: alguna fue a otro módulo", total, n)
	}
}

func TestRutasNoDeclaradasDan404(t *testing.T) {
	a := nuevaReplica(t, nil)
	srv, _ := armar(t, map[string][]integracion.Replica{"subastas": {a.rep("a")}, "usuarios": {a.rep("a")}})
	for _, c := range [][2]string{
		{"GET", "/subastas/admin"},
		{"DELETE", "/subastas/auctions/1"},
		{"GET", "/cierre/auctions"},
		{"GET", "/usuarios/users"},
		{"GET", "/"},
		{"GET", "/subastas"},
	} {
		if code, _ := pedir(t, srv, c[0], c[1], ""); code != 404 {
			t.Errorf("%s %s = %d, quería 404", c[0], c[1], code)
		}
	}
	if a.hits.Load() != 0 {
		t.Fatal("una ruta no declarada llegó al servicio")
	}
}

var nombres = []string{"usuarios", "billetera", "subastas", "catalogo", "postpuja", "notificaciones"}

func TestCerrarVencidasNoEsUnaPuja(t *testing.T) {
	_, modulos := armar(t, nil)
	subs := []interfaz.Submodulo{{Funciones: modulos["subastas"].Funciones()}}
	f, ok := interfaz.Buscar(subs, "POST", "/auctions/close-expired")
	if !ok || f.Nombre != "Cerrar subastas vencidas" || !f.Reintento {
		t.Fatalf("%+v", f)
	}
	f, _ = interfaz.Buscar(subs, "POST", "/auctions/9/bids")
	if f.Nombre != "Pujar" || f.Reintento {
		t.Fatalf("%+v", f)
	}
}

// Cada módulo tiene su propio turno y su propia cuarentena: lo que pase en
// subastas no mueve el turno ni aparta réplicas de catalogo.
func TestCadaModuloLlevaSuPropioReparto(t *testing.T) {
	a, b := nuevaReplica(t, nil), nuevaReplica(t, nil)
	muerta := integracion.Replica{ID: "muerta", URL: direccionMuerta(t)}
	srv, _ := armar(t, map[string][]integracion.Replica{
		"subastas": {muerta, a.rep("a")},
		"catalogo": {a.rep("a"), b.rep("b")},
	})
	pedir(t, srv, "GET", "/subastas/auctions", "")
	pedir(t, srv, "GET", "/subastas/auctions", "")
	antesA := a.hits.Load()
	for i := 0; i < 10; i++ {
		pedir(t, srv, "GET", "/catalogo/items", "")
	}
	if a.hits.Load()-antesA != 5 || b.hits.Load() != 5 {
		t.Fatalf("catalogo a=%d b=%d: el turno de subastas no debe afectarlo", a.hits.Load()-antesA, b.hits.Load())
	}
	_, cuerpo := pedir(t, srv, "GET", "/estado", "")
	if !strings.Contains(cuerpo, `"catalogo"`) || strings.Count(cuerpo, `"apartada": true`) != 1 {
		t.Fatalf("estado: %s", cuerpo)
	}
}

func TestModuloSinReplicasDa503(t *testing.T) {
	srv, _ := armar(t, map[string][]integracion.Replica{"subastas": {}})
	if c, _ := pedir(t, srv, "GET", "/subastas/auctions", ""); c != 503 {
		t.Fatalf("= %d", c)
	}
}

// Réplica muerta: se prueba otra del mismo módulo y la muerta queda apartada.
func TestReplicaMuertaSeApartaYOtraResponde(t *testing.T) {
	viva := nuevaReplica(t, nil)
	muerta := integracion.Replica{ID: "muerta", URL: direccionMuerta(t)}
	srv, _ := armar(t, map[string][]integracion.Replica{"subastas": {muerta, viva.rep("viva")}})
	for i := 0; i < 10; i++ {
		// Pujar no se reintenta si llegó, pero una conexión rechazada nunca llegó.
		if c, _ := pedir(t, srv, "POST", "/subastas/auctions/1/bids", "{}"); c != 200 {
			t.Fatalf("petición %d = %d", i, c)
		}
	}
	if viva.hits.Load() != 10 {
		t.Fatalf("la viva atendió %d", viva.hits.Load())
	}
	_, cuerpo := pedir(t, srv, "GET", "/estado", "")
	var e struct {
		Modulos map[string]struct {
			Replicas []struct {
				ID       string
				Apartada bool
				Fallos   int64
			}
		}
	}
	json.Unmarshal([]byte(cuerpo), &e)
	for _, r := range e.Modulos["subastas"].Replicas {
		if r.ID == "muerta" && (!r.Apartada || r.Fallos != 1) {
			t.Fatalf("la muerta debe quedar apartada tras 1 fallo: %+v", r)
		}
	}
}

// cortaConexion acepta la petición y cierra la conexión sin responder.
func cortaConexion(w http.ResponseWriter, _ *http.Request) {
	c, _, _ := w.(http.Hijacker).Hijack()
	c.Close()
}

func TestFuncionSinReintentoNoSeRepite(t *testing.T) {
	corta := nuevaReplica(t, cortaConexion)
	otra := nuevaReplica(t, nil)
	srv, _ := armar(t, map[string][]integracion.Replica{"subastas": {corta.rep("a"), otra.rep("b")}})
	// el primer turno es de la réplica a
	if c, _ := pedir(t, srv, "POST", "/subastas/auctions/1/bids", "{}"); c != 502 {
		t.Fatalf("= %d, quería 502", c)
	}
	if otra.hits.Load() != 0 {
		t.Fatal("una puja que llegó a una réplica no se debe repetir en otra")
	}
}

func TestFuncionConReintentoSeRepiteEnOtra(t *testing.T) {
	corta := nuevaReplica(t, cortaConexion)
	otra := nuevaReplica(t, nil)
	srv, _ := armar(t, map[string][]integracion.Replica{"subastas": {corta.rep("a"), otra.rep("b")}})
	for i := 0; i < 6; i++ {
		if c, _ := pedir(t, srv, "GET", "/subastas/auctions/1", ""); c != 200 {
			t.Fatalf("petición %d = %d", i, c)
		}
	}
	if corta.hits.Load() == 0 || otra.hits.Load() != 6 {
		t.Fatalf("corta=%d otra=%d", corta.hits.Load(), otra.hits.Load())
	}
}

func TestSinRespuestaATiempoDa504(t *testing.T) {
	lenta := nuevaReplica(t, func(w http.ResponseWriter, _ *http.Request) { time.Sleep(time.Second) })
	srv, _ := armar(t, map[string][]integracion.Replica{"billetera": {lenta.rep("a")}})
	if c, _ := pedir(t, srv, "POST", "/billetera/users/1/wallet/deposits", "{}"); c != 504 {
		t.Fatalf("= %d, quería 504", c)
	}
}

func TestErroresDelServicioPasanTalCual(t *testing.T) {
	a := nuevaReplica(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(409)
		io.WriteString(w, `{"code":"BID_TOO_LOW","message":"baja"}`)
	})
	b := nuevaReplica(t, nil)
	srv, _ := armar(t, map[string][]integracion.Replica{"subastas": {a.rep("a"), b.rep("b")}})
	c, cuerpo := pedir(t, srv, "POST", "/subastas/auctions/1/bids", "{}")
	if c != 409 || !strings.Contains(cuerpo, "BID_TOO_LOW") || b.hits.Load() != 0 {
		t.Fatalf("%d %s b=%d", c, cuerpo, b.hits.Load())
	}
}

func TestCuerpoDeMasDe1MB(t *testing.T) {
	a := nuevaReplica(t, nil)
	srv, _ := armar(t, map[string][]integracion.Replica{"catalogo": {a.rep("a")}})
	if c, _ := pedir(t, srv, "POST", "/catalogo/items", strings.Repeat("a", 1<<20+10)); c != 413 {
		t.Fatalf("= %d", c)
	}
}

// Las fotos de los lotes pasan como bytes, con sus cabeceras, y HEAD también llega.
func TestFotoDeLotePasaBinariaConSusCabeceras(t *testing.T) {
	foto := []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0xff, 0xd9}
	a := nuevaReplica(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Content-Length", "14")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.Header().Set("ETag", `"abc"`)
		if r.Method == http.MethodGet {
			w.Write(foto)
		}
	})
	srv, modulos := armar(t, map[string][]integracion.Replica{"catalogo": {a.rep("a")}})

	resp, err := http.Get(srv.URL + "/catalogo/lotes/reloj-vintage.jpg")
	if err != nil {
		t.Fatal(err)
	}
	cuerpo, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(cuerpo) != string(foto) {
		t.Fatalf("%d, %d bytes", resp.StatusCode, len(cuerpo))
	}
	if resp.Header.Get("Content-Type") != "image/jpeg" || resp.ContentLength != 14 ||
		resp.Header.Get("Cache-Control") == "" || resp.Header.Get("ETag") != `"abc"` {
		t.Fatalf("cabeceras: %v (largo %d)", resp.Header, resp.ContentLength)
	}

	resp, err = http.Head(srv.URL + "/catalogo/lotes/reloj-vintage.jpg")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.ContentLength != 14 {
		t.Fatalf("HEAD: %d largo %d", resp.StatusCode, resp.ContentLength)
	}
	if ultima := a.vistas[len(a.vistas)-1]; ultima != "HEAD /lotes/reloj-vintage.jpg" {
		t.Fatalf("llegó %q", ultima)
	}

	// Una foto se puede repetir en otra réplica; un tramo de más no es una función declarada.
	subs := []interfaz.Submodulo{{Funciones: modulos["catalogo"].Funciones()}}
	if f, ok := interfaz.Buscar(subs, "GET", "/lotes/reloj-vintage.jpg"); !ok || !f.Reintento {
		t.Fatalf("%+v", f)
	}
	if c, _ := pedir(t, srv, "GET", "/catalogo/lotes/a/b.jpg", ""); c != 404 {
		t.Fatalf("GET /catalogo/lotes/a/b.jpg = %d, quería 404", c)
	}
}

// ---- Consulta al registro ----

type fijas []string

func (f fijas) Direcciones(context.Context) ([]string, error) { return f, nil }

func registroFalso(t *testing.T, estado int, cuerpo string) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/modulos" {
			w.WriteHeader(404)
			return
		}
		w.WriteHeader(estado)
		io.WriteString(w, cuerpo)
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func TestSaludEsperaLaPrimeraLista(t *testing.T) {
	sinRegistro := strings.TrimPrefix(direccionMuerta(t), "http://")
	h, consulta, _ := Armar(integracion.Tiempos{Conexion: 200 * time.Millisecond, Respuesta: 500 * time.Millisecond}, fijas{sinRegistro})
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	consulta.Una(context.Background())
	if c, _ := pedir(t, srv, "GET", "/health", ""); c != 503 {
		t.Fatalf("sin lista = %d", c)
	}
	consulta.Registro = fijas{registroFalso(t, 200, listaBuena)}
	if err := consulta.Una(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c, _ := pedir(t, srv, "GET", "/health", ""); c != 200 {
		t.Fatalf("con lista = %d", c)
	}
}

const listaBuena = `{"modulos":{"subastas":[{"id":"s1","url":"http://10.0.0.1:8081"}],"usuarios":[]}}`

func TestConsultaPasaALaOtraCopia(t *testing.T) {
	arrancando := registroFalso(t, 503, `{"error":"arrancando"}`)
	caido := strings.TrimPrefix(direccionMuerta(t), "http://")
	bueno := registroFalso(t, 200, listaBuena)
	for i := 0; i < 5; i++ { // el orden de las copias es al azar
		subastas, usuarios := &integracion.Lista{}, &integracion.Lista{}
		c := integracion.NuevaConsulta(fijas{arrancando, caido, bueno}, map[string]*integracion.Lista{"subastas": subastas, "usuarios": usuarios})
		if err := c.Una(context.Background()); err != nil {
			t.Fatal(err)
		}
		if reps, _ := subastas.Replicas(); len(reps) != 1 || reps[0].ID != "s1" {
			t.Fatalf("subastas = %v", reps)
		}
		if !usuarios.Cargada() {
			t.Fatal("usuarios debe quedar con lista (vacía)")
		}
	}
}

func TestSiFallanTodasSeQuedaLaUltimaLista(t *testing.T) {
	lista := &integracion.Lista{}
	listas := map[string]*integracion.Lista{"subastas": lista}
	integracion.NuevaConsulta(fijas{registroFalso(t, 200, listaBuena)}, listas).Una(context.Background())
	malo := registroFalso(t, 200, `{"modulos":{"subastas":[{"id":"","url":"x"}]}}`)
	c := integracion.NuevaConsulta(fijas{strings.TrimPrefix(direccionMuerta(t), "http://"), malo}, listas)
	if err := c.Una(context.Background()); err == nil {
		t.Fatal("debió fallar")
	}
	if reps, _ := lista.Replicas(); len(reps) != 1 {
		t.Fatalf("perdió la última lista: %v", reps)
	}
}

// ---- Reglas del monolito modular ----

// importsDe devuelve los paquetes de pujaz/balanceador que importa cada archivo de dir.
func importsDe(t *testing.T, dir string) map[string][]string {
	t.Helper()
	archivos, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	if len(archivos) == 0 {
		t.Fatalf("no hay archivos en %s", dir)
	}
	r := map[string][]string{}
	for _, a := range archivos {
		f, err := parser.ParseFile(token.NewFileSet(), a, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range f.Imports {
			if p := strings.Trim(imp.Path.Value, `"`); strings.HasPrefix(p, "pujaz/balanceador/") {
				r[a] = append(r[a], strings.TrimPrefix(p, "pujaz/balanceador/"))
			}
		}
	}
	return r
}

// Ningún módulo usa a otro, lo común no conoce los módulos y, dentro de cada
// módulo y de lo común, cada layer solo usa las de abajo:
// interfaz → reparto → integracion.
func TestReglasDelMonolitoModular(t *testing.T) {
	orden := map[string]int{"interfaz": 0, "reparto": 1, "integracion": 2}
	revisar := func(dueno, dir string) {
		capa := filepath.Base(dir)
		for a, imps := range importsDe(t, dir) {
			for _, p := range imps {
				partes := strings.Split(p, "/") // src/<dueno>/<capa>
				if len(partes) < 2 {
					continue
				}
				if partes[1] != dueno && partes[1] != "comun" {
					t.Errorf("%s importa %s: un módulo no puede usar a otro", a, p)
				}
				if dueno == "comun" && partes[1] != "comun" {
					t.Errorf("%s importa %s: lo común no puede conocer los módulos", a, p)
				}
				if len(partes) == 3 && capa != dueno && orden[partes[2]] < orden[capa] {
					t.Errorf("%s importa %s: una layer no puede usar a una de arriba", a, p)
				}
			}
		}
	}
	for _, dueno := range append([]string{"comun"}, nombres...) {
		for capa := range orden {
			dir := filepath.Join("src", dueno, capa)
			if _, err := os.Stat(dir); err != nil {
				t.Fatalf("falta %s: cada módulo lleva sus tres layers", dir)
			}
			revisar(dueno, dir)
		}
		if dueno != "comun" {
			revisar(dueno, filepath.Join("src", dueno))
		}
	}
}
