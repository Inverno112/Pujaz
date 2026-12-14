package controllers

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"Pz_billetera_cl/src/models"
	"Pz_billetera_cl/src/repositories"
	"Pz_billetera_cl/src/services"
)

// TopupController atiende las recargas con la pasarela de pagos (rest.md §2):
//
//	POST /users/{id}/wallet/topups          iniciar la recarga (devuelve la URL de pago de la pasarela)
//	POST /users/{id}/wallet/topups/confirm  confirmar la recarga con su referencia (y el id del pago, si la pasarela lo da al volver)
type TopupController struct {
	service *services.TopupService
}

func NewTopupController(service *services.TopupService) *TopupController {
	return &TopupController{service: service}
}

// Handle devuelve false si la ruta no es de recargas.
func (c *TopupController) Handle(w http.ResponseWriter, r *http.Request, parts []string) bool {
	if c == nil || r.Method != http.MethodPost || len(parts) < 5 || parts[3] != "wallet" || parts[4] != "topups" {
		return false
	}
	switch {
	case len(parts) == 5:
		c.start(w, r, parts[2])
	case len(parts) == 6 && parts[5] == "confirm":
		c.confirm(w, r, parts[2])
	default:
		return false
	}
	return true
}

func (c *TopupController) start(w http.ResponseWriter, r *http.Request, userIDStr string) {
	userID, err := strconv.Atoi(userIDStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_USER_INPUT", "Invalid User ID")
		return
	}
	var req models.TopupStartRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_USER_INPUT", "Invalid JSON")
		return
	}
	checkout, err := c.service.StartTopup(r.Context(), userID, req.Amount)
	if err != nil {
		writeTopupError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, checkout)
}

func (c *TopupController) confirm(w http.ResponseWriter, r *http.Request, userIDStr string) {
	userID, err := strconv.Atoi(userIDStr)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BAD_USER_INPUT", "Invalid User ID")
		return
	}
	var req models.TopupConfirmRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "BAD_USER_INPUT", "Invalid JSON")
		return
	}
	req.Reference = strings.TrimSpace(req.Reference)
	req.TransactionID = strings.TrimSpace(req.TransactionID)
	if !services.ValidReference(req.Reference) {
		writeError(w, http.StatusBadRequest, "BAD_USER_INPUT", "Invalid reference")
		return
	}
	if req.TransactionID != "" && !transactionIDPattern.MatchString(req.TransactionID) {
		writeError(w, http.StatusBadRequest, "BAD_USER_INPUT", "Invalid transaction ID")
		return
	}
	result, err := c.service.ConfirmTopup(r.Context(), userID, req.Reference, req.TransactionID)
	if err != nil {
		writeTopupError(w, err)
		return
	}
	// 200 también cuando el pago se rechazó: el resultado (status y reason) es la respuesta.
	writeJSON(w, http.StatusOK, result)
}

// Ids de pago de las pasarelas (Wompi: 11004-1718123303-80111): letras, números, - y _.
var transactionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func writeTopupError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, services.ErrTopupInvalidAmount):
		writeError(w, http.StatusBadRequest, "BAD_USER_INPUT", "El monto debe ser un valor en pesos entre 1500 y 20000000.")
	case errors.Is(err, services.ErrTopupNotFound), errors.Is(err, repositories.ErrNotFound):
		writeError(w, http.StatusNotFound, "NOT_FOUND", "Recarga no encontrada")
	case errors.Is(err, services.ErrPaymentsDisabled):
		log.Printf("[topups] %v: faltan las llaves de la pasarela elegida en PASARELA", err)
		writeError(w, http.StatusServiceUnavailable, "INTERNAL", "La pasarela de pagos no está configurada")
	case errors.Is(err, services.ErrPaymentsDown):
		log.Printf("[topups] %v", err)
		writeError(w, http.StatusBadGateway, "INTERNAL", "La pasarela de pagos no responde")
	default:
		log.Printf("[topups] error inesperado: %v", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL", "Error interno")
	}
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}
