package integracion

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// Descubridor devuelve las direcciones host:puerto de las copias del registro.
type Descubridor interface {
	Direcciones(ctx context.Context) ([]string, error)
}

// DNS resuelve el Service sin IP propia del registro: una dirección por copia.
type DNS struct {
	HostPuerto string
	Resolver   *net.Resolver
}

func (d DNS) Direcciones(ctx context.Context) ([]string, error) {
	host, puerto, err := net.SplitHostPort(d.HostPuerto)
	if err != nil {
		return nil, err
	}
	ips, err := d.Resolver.LookupHost(ctx, host)
	if err != nil {
		return nil, err
	}
	dirs := make([]string, 0, len(ips))
	for _, ip := range ips {
		dirs = append(dirs, net.JoinHostPort(ip, puerto))
	}
	return dirs, nil
}

// Consulta es la Consulta al registro: pide la lista a una copia del registro
// y, si no responde, a la otra. Reparte a cada módulo su parte en su Copia
// local. Si fallan todas las copias, cada módulo se queda con la que tenía.
type Consulta struct {
	Registro Descubridor
	Listas   map[string]*Lista // módulo → su Copia local de la lista
	Cliente  *http.Client
	Limite   time.Duration
	cargada  atomic.Bool
	resumen  string
}

func NuevaConsulta(d Descubridor, listas map[string]*Lista) *Consulta {
	return &Consulta{Registro: d, Listas: listas, Cliente: &http.Client{}, Limite: time.Second}
}

// Cargada dice si ya llegó una lista buena del registro.
func (c *Consulta) Cargada() bool { return c.cargada.Load() }

// Una hace una consulta. Devuelve error si ninguna copia entregó una lista válida.
func (c *Consulta) Una(ctx context.Context) error {
	dirs, err := c.Registro.Direcciones(ctx)
	if err != nil {
		return fmt.Errorf("no encontré el registro: %w", err)
	}
	rand.Shuffle(len(dirs), func(i, j int) { dirs[i], dirs[j] = dirs[j], dirs[i] })
	var errs []error
	for _, dir := range dirs {
		modulos, err := c.pedir(ctx, dir)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", dir, err))
			continue
		}
		for modulo, lista := range c.Listas {
			reps := modulos[modulo]
			if reps == nil {
				reps = []Replica{}
			}
			lista.Reemplazar(reps)
		}
		c.cargada.Store(true)
		if r := resumir(modulos); r != c.resumen {
			log.Printf("lista del registro (%s): %s", dir, r)
			c.resumen = r
		}
		return nil
	}
	if len(errs) == 0 {
		return errors.New("el registro no tiene copias")
	}
	return errors.Join(errs...)
}

// Correr consulta cada intervalo hasta que ctx se cancela. La primera, al arrancar.
func (c *Consulta) Correr(ctx context.Context, intervalo time.Duration) {
	t := time.NewTicker(intervalo)
	defer t.Stop()
	fallando := false
	for {
		if err := c.Una(ctx); err != nil {
			if !fallando {
				log.Printf("consulta al registro falló, sigo con la última lista: %v", err)
			}
			fallando = true
		} else if fallando {
			log.Printf("consulta al registro: responde otra vez")
			fallando = false
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (c *Consulta) pedir(ctx context.Context, dir string) (map[string][]Replica, error) {
	ctx, cancelar := context.WithTimeout(ctx, c.Limite)
	defer cancelar()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+dir+"/modulos", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Cliente.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return nil, fmt.Errorf("respondió %d", resp.StatusCode)
	}
	var cuerpo struct {
		Modulos map[string][]Replica `json:"modulos"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&cuerpo); err != nil {
		return nil, fmt.Errorf("lista inválida: %w", err)
	}
	if cuerpo.Modulos == nil {
		return nil, errors.New("lista sin módulos")
	}
	for modulo, reps := range cuerpo.Modulos {
		for _, r := range reps {
			if r.ID == "" || !strings.HasPrefix(r.URL, "http://") {
				return nil, fmt.Errorf("réplica inválida en %s: %+v", modulo, r)
			}
		}
	}
	return cuerpo.Modulos, nil
}

func resumir(m map[string][]Replica) string {
	nombres := make([]string, 0, len(m))
	for k := range m {
		nombres = append(nombres, k)
	}
	sort.Strings(nombres)
	partes := make([]string, 0, len(nombres))
	for _, k := range nombres {
		ids := make([]string, 0, len(m[k]))
		for _, r := range m[k] {
			ids = append(ids, r.ID)
		}
		partes = append(partes, fmt.Sprintf("%s=%d%v", k, len(ids), ids))
	}
	return strings.Join(partes, " ")
}
