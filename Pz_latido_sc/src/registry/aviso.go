// Package registry agrupa las piezas de la layer Integración que hablan con el
// registro: Descubrimiento de registros y Aviso a los registros.
package registry

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"pujaz/latido/src/config"
)

// Descubridor devuelve las direcciones host:puerto de todas las copias del registro.
type Descubridor interface {
	Direcciones(ctx context.Context) ([]string, error)
}

// DNS es el Descubrimiento de registros: resuelve el Service sin IP propia del
// registro en cada ronda, así encuentra también una copia recién reiniciada.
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

// Avisador es el Aviso a los registros: envía el latido, o la baja, a cada
// copia del registro en paralelo. Una copia caída no frena a las demás.
type Avisador struct {
	Cfg      config.Config
	Registro Descubridor
	Cliente  *http.Client
	Limite   time.Duration
}

func NuevoAvisador(cfg config.Config, d Descubridor) *Avisador {
	return &Avisador{Cfg: cfg, Registro: d, Cliente: &http.Client{}, Limite: 2 * time.Second}
}

// Latido avisa a todas las copias que la réplica sigue viva. Devuelve cuántas lo recibieron.
func (a *Avisador) Latido(ctx context.Context) int {
	cuerpo, _ := json.Marshal(map[string]string{"modulo": a.Cfg.Modulo, "id": a.Cfg.ID, "url": a.Cfg.URL})
	return a.todas(ctx, "latido", func(dir string) (*http.Request, error) {
		req, err := http.NewRequest(http.MethodPost, "http://"+dir+"/latidos", bytes.NewReader(cuerpo))
		if err == nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return req, err
	})
}

// Baja pide a todas las copias que retiren la réplica. Devuelve cuántas respondieron.
func (a *Avisador) Baja(ctx context.Context) int {
	ruta := "/latidos/" + url.PathEscape(a.Cfg.Modulo) + "/" + url.PathEscape(a.Cfg.ID)
	return a.todas(ctx, "baja", func(dir string) (*http.Request, error) {
		return http.NewRequest(http.MethodDelete, "http://"+dir+ruta, nil)
	})
}

func (a *Avisador) todas(ctx context.Context, que string, armar func(dir string) (*http.Request, error)) int {
	dirs, err := a.Registro.Direcciones(ctx)
	if err != nil || len(dirs) == 0 {
		log.Printf("%s: no encontré copias del registro (%v)", que, err)
		return 0
	}
	var (
		wg  sync.WaitGroup
		mu  sync.Mutex
		oks int
	)
	for _, dir := range dirs {
		wg.Add(1)
		go func(dir string) {
			defer wg.Done()
			if err := a.uno(ctx, dir, armar); err != nil {
				log.Printf("%s a %s: %v", que, dir, err)
				return
			}
			mu.Lock()
			oks++
			mu.Unlock()
		}(dir)
	}
	wg.Wait()
	return oks
}

func (a *Avisador) uno(ctx context.Context, dir string, armar func(string) (*http.Request, error)) error {
	ctx, cancelar := context.WithTimeout(ctx, a.Limite)
	defer cancelar()
	req, err := armar(dir)
	if err != nil {
		return err
	}
	resp, err := a.Cliente.Do(req.WithContext(ctx))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("respondió %d", resp.StatusCode)
	}
	return nil
}
