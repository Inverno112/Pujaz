package reparto

import (
	"errors"
	"io"
	"log"
	"net/http"

	"pujaz/balanceador/src/comun/integracion"
)

// MaxCuerpo es el tamaño máximo del cuerpo de una petición (se guarda por si hay que reintentar).
const MaxCuerpo = 1 << 20

// Peticion es lo que la Interfaz del módulo le pasa a su Reparto: qué función es y a qué ruta va.
type Peticion struct {
	Funcion   string
	Reintento bool   // si se puede repetir en otra réplica cuando no hubo respuesta
	Ruta      string // ruta del microservicio, ya sin el prefijo del módulo
}

// Politica es la Política de reintento de un módulo: hasta Intentos intentos en réplicas
// distintas. Si la réplica no aceptó la conexión, la petición nunca llegó y se
// prueba en otra siempre. Si llegó y no hubo respuesta, solo se repite cuando
// la función lo permite.
type Politica struct {
	Modulo     string
	Seleccion  *Seleccion
	Cuarentena *Cuarentena
	Contadores *Contadores
	Reenvio    *integracion.Reenvio
	Intentos   int
}

func (p *Politica) Atender(w http.ResponseWriter, r *http.Request, pet Peticion) {
	cuerpo, err := io.ReadAll(http.MaxBytesReader(w, r.Body, MaxCuerpo))
	if err != nil {
		integracion.ResponderError(w, http.StatusRequestEntityTooLarge, "cuerpo de más de 1 MB")
		return
	}
	tocadas := map[string]bool{}
	ultimo := error(nil)
	for intento := 0; intento < p.Intentos; intento++ {
		rep, ok, hay := p.Seleccion.Elegir(tocadas)
		if !hay {
			integracion.ResponderError(w, integracion.SinReplicas, "el módulo "+p.Modulo+" no tiene réplicas")
			return
		}
		if !ok {
			break // ya se probaron todas
		}
		tocadas[rep.URL] = true
		resp, err := p.Reenvio.Reenviar(r.Context(), r, rep.URL, pet.Ruta, cuerpo)
		if err == nil {
			p.Contadores.Sumar(pet.Funcion, rep.URL, false)
			copiar(w, resp)
			return
		}
		if r.Context().Err() != nil {
			return // el cliente se fue
		}
		p.Contadores.Sumar(pet.Funcion, rep.URL, true)
		ultimo = err
		log.Printf("%s %s → %s (%s): %v", p.Modulo, pet.Funcion, rep.ID, rep.URL, err)
		if errors.Is(err, integracion.ErrNoConecto) {
			p.Cuarentena.Apartar(rep.URL)
			continue
		}
		if !pet.Reintento {
			break
		}
	}
	if errors.Is(ultimo, integracion.ErrSinRespuesta) {
		integracion.ResponderError(w, integracion.TiempoAgotado, "la réplica de "+p.Modulo+" no respondió a tiempo")
		return
	}
	integracion.ResponderError(w, integracion.SinRespuestaDeReplica, "ninguna réplica de "+p.Modulo+" respondió")
}

func copiar(w http.ResponseWriter, resp *http.Response) {
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// ReplicaEstado es lo que /estado muestra de cada réplica.
type ReplicaEstado struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Apartada bool   `json:"apartada"`
	Cifras
}

// EstadoModulo es lo que /estado muestra de un módulo.
type EstadoModulo struct {
	Replicas  []ReplicaEstado   `json:"replicas"`
	Funciones map[string]Cifras `json:"funciones"`
}

// Estado arma las réplicas, las apartadas y lo que atendió cada una.
func (p *Politica) Estado() EstadoModulo {
	reps, _ := p.Seleccion.Lista.Replicas()
	cifras := p.Contadores.PorReplica()
	e := EstadoModulo{Replicas: []ReplicaEstado{}, Funciones: p.Contadores.PorFuncion()}
	for _, r := range reps {
		e.Replicas = append(e.Replicas, ReplicaEstado{ID: r.ID, URL: r.URL, Apartada: p.Cuarentena.Apartada(r.URL), Cifras: cifras[r.URL]})
	}
	return e
}
