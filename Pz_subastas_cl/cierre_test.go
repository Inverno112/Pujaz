package main

import (
	"context"
	"errors"
	"sync"
	"testing"

	"Pz_subastas_cl/src/models"
	"Pz_subastas_cl/src/repositories"
	"Pz_subastas_cl/src/services"
)

// Varias copias del servicio cierran a la vez: cada subasta se anuncia una sola vez.
func TestCierreConcurrente(t *testing.T) {
	db := getPgDB(t)
	defer db.Close()
	if _, err := db.Exec("UPDATE auctions SET ends_at = NOW() - INTERVAL '1 minute'"); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	published := map[int]int{}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		repo := repositories.NewAuctionRepository(db)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				closed, err := repo.CloseNextExpired(context.Background(), func(a repositories.ExpiredAuction) error {
					mu.Lock()
					defer mu.Unlock()
					published[a.IDInt]++
					return nil
				})
				if err != nil {
					t.Error(err)
					return
				}
				if !closed {
					return
				}
			}
		}()
	}
	wg.Wait()

	if len(published) != 10 {
		t.Fatalf("se esperaban 10 subastas cerradas, hubo %d", len(published))
	}
	for id, n := range published {
		if n != 1 {
			t.Errorf("la subasta %d se anunció %d veces", id, n)
		}
	}
}

// Si el evento no se puede publicar, la subasta queda pendiente y se cierra en el siguiente intento.
func TestCierreSinBrokerSeReintenta(t *testing.T) {
	db := getPgDB(t)
	defer db.Close()
	db.Exec("UPDATE auctions SET ends_at = NOW() - INTERVAL '1 minute' WHERE id = 1")
	repo := repositories.NewAuctionRepository(db)
	ctx := context.Background()

	if _, err := repo.CloseNextExpired(ctx, func(repositories.ExpiredAuction) error { return errors.New("sin broker") }); err == nil {
		t.Fatal("se esperaba un error")
	}
	var status string
	db.QueryRow("SELECT status FROM auctions WHERE id = 1").Scan(&status)
	if status != "abierta" {
		t.Fatalf("la subasta quedó %q sin haberse anunciado", status)
	}
	closed, err := repo.CloseNextExpired(ctx, func(repositories.ExpiredAuction) error { return nil })
	if err != nil || !closed {
		t.Fatalf("no se cerró en el reintento: closed=%v err=%v", closed, err)
	}
}

// Una subasta cerrada en la base no acepta pujas aunque por hora parezca abierta.
func TestNoSePujaEnSubastaCerrada(t *testing.T) {
	db := getPgDB(t)
	defer db.Close()
	db.Exec("UPDATE auctions SET status = 'CERRADA' WHERE id = 1")
	svc := services.NewAuctionService(repositories.NewAuctionRepository(db))

	_, err := svc.PlaceBid(context.Background(), "1", models.PlaceBidRequest{UserID: "1", Amount: 900000, ReservationID: "1"})
	if err != services.ErrAuctionClosed {
		t.Fatalf("se esperaba ErrAuctionClosed, llegó %v", err)
	}
}
