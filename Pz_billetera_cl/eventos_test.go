package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"Pz_billetera_cl/src/repositories"
	"Pz_billetera_cl/src/services"
)

// El mismo evento puede llegar dos veces (reinicio, nack): el saldo solo cambia una vez.
func TestEventosIdempotentes(t *testing.T) {
	setupRouter(t) // deja las migraciones recién aplicadas
	db := getPgDB(t)
	defer db.Close()
	svc := services.NewWalletService(repositories.NewWalletRepository(db))
	ctx := context.Background()

	check := func(userID int, available, reserved float64) {
		t.Helper()
		w, err := svc.GetWallet(ctx, userID)
		if err != nil {
			t.Fatal(err)
		}
		if w.Available != available || w.Reserved != reserved {
			t.Fatalf("usuario %d: disponible=%v reservado=%v, se esperaba %v y %v", userID, w.Available, w.Reserved, available, reserved)
		}
	}
	send := func(event, body string, times int) {
		t.Helper()
		for i := 0; i < times; i++ {
			if err := services.ProcessEvent(ctx, svc, event, []byte(body)); err != nil {
				t.Fatalf("%s: %v", event, err)
			}
		}
	}

	r, err := svc.Reserve(ctx, 1, 100000, 12)
	if err != nil {
		t.Fatal(err)
	}
	check(1, 400000, 100000)
	send("PujaSuperada", fmt.Sprintf(`{"userId":"1","reservationId":"%s","amount":100000}`, r.Reservation.ID), 2)
	check(1, 500000, 0)

	r, err = svc.Reserve(ctx, 2, 150000, 12)
	if err != nil {
		t.Fatal(err)
	}
	send("SubastaCerrada", fmt.Sprintf(`{"winnerId":"2","reservationId":"%s","amount":150000}`, r.Reservation.ID), 2)
	check(2, 350000, 0)

	send("SubastaCerrada", `{"winnerId":null,"reservationId":null}`, 1)
	send("UsuarioRegistrado", `{"userId":"50"}`, 2)
	check(50, 0, 0)
	send("PrecioActualizado", `no es json, pero no es para billetera`, 1)
}

func TestEventosInvalidosSeDescartan(t *testing.T) {
	setupRouter(t)
	db := getPgDB(t)
	defer db.Close()
	svc := services.NewWalletService(repositories.NewWalletRepository(db))

	for _, body := range []string{`{`, `[]`, `null`, `{"userId":"1"}`, `{"userId":"1","reservationId":"9999"}`} {
		if err := services.ProcessEvent(context.Background(), svc, "PujaSuperada", []byte(body)); !errors.Is(err, services.ErrInvalidEvent) {
			t.Errorf("%s: se esperaba ErrInvalidEvent, llegó %v", body, err)
		}
	}
}
