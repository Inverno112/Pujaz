package services

import (
	"context"
	"errors"
)

// PasarelaPagos es el puerto hacia la pasarela de pagos (arquitectura hexagonal). La billetera
// solo conoce este contrato; cada pasarela (Rapyd, Wompi) es un adaptador en src/integrations
// que traduce su API a estos tipos. Cambiar de pasarela es cambiar el adaptador, no el servicio.
type PasarelaPagos interface {
	// Nombre identifica la pasarela ("rapyd", "wompi"); se guarda con cada recarga.
	Nombre() string
	// Habilitada dice si están las llaves. Sin ellas, las recargas responden 503.
	Habilitada() bool
	// IniciarPago abre el pago en la pasarela y devuelve a dónde mandar al usuario. urlRegreso es
	// la página de Pujaz a la que la pasarela lo devuelve, con ?ref=<referencia>.
	IniciarPago(ctx context.Context, referencia string, montoCentavos int64, moneda, urlRegreso string) (PagoIniciado, error)
	// ConsultarPago le pregunta a la pasarela por el estado real del pago. La billetera no le
	// cree al navegador: solo acredita lo que diga la pasarela.
	ConsultarPago(ctx context.Context, idExterno string) (Pago, error)
}

// PagoIniciado es el resultado de abrir un pago.
type PagoIniciado struct {
	// IDExterno es el id con el que después se consulta el pago. Vacío si la pasarela solo lo
	// da al volver (Wompi lo trae en ?id=).
	IDExterno string
	URL       string
}

type EstadoPago int

const (
	PagoPendiente EstadoPago = iota // el usuario no ha pagado o la pasarela no ha terminado
	PagoAprobado
	PagoRechazado
)

// Pago es el pago traducido al modelo de Pujaz: solo lo que hace falta para decidir.
type Pago struct {
	// IDTransaccion identifica el intento de pago que resolvió la recarga. Si el usuario
	// reintenta después de un rechazo, cambia.
	IDTransaccion string
	Referencia    string
	Estado        EstadoPago
	MontoCentavos int64
	Moneda        string
	Detalle       string // mensaje de la pasarela, si lo hay
}

var (
	ErrPagoNoEncontrado      = errors.New("pago no encontrado en la pasarela")
	ErrPasarelaNoConfigurada = errors.New("pasarela de pagos no configurada")
	ErrPasarelaCaida         = errors.New("la pasarela de pagos no está disponible")
)
