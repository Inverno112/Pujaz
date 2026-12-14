package repositories

import (
	"context"
	"github.com/lib/pq"
	"database/sql"
	"errors"
	"Pz_subastas_cl/src/models"
	"strconv"
	"time"
)

var ErrNotFound = errors.New("NOT_FOUND")

type AuctionRepository struct {
	db *sql.DB
}

func NewAuctionRepository(db *sql.DB) *AuctionRepository {
	return &AuctionRepository{db: db}
}

func (r *AuctionRepository) DB() *sql.DB {
	return r.db
}

func (r *AuctionRepository) getAuction(ctx context.Context, txOrDB interface {
	QueryRowContext(ctx context.Context, query string, args ...interface{}) *sql.Row
	QueryContext(ctx context.Context, query string, args ...interface{}) (*sql.Rows, error)
}, auctionID int) (*models.Auction, error) {

	query := `SELECT id, item_id, current_price, ends_at FROM auctions WHERE id = $1`
	var auction models.Auction
	var aID int
	
	err := txOrDB.QueryRowContext(ctx, query, auctionID).Scan(&aID, &auction.ItemID, &auction.CurrentPrice, &auction.EndsAt)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	auction.ID = strconv.Itoa(aID)
	// BasePrice fallback
	auction.BasePrice = auction.CurrentPrice 

	// Get winning bid
	bidQuery := `
		SELECT b.id, b.amount, b.created_at, b.reservation_id, b.user_id, b.user_name 
		FROM bids b
		WHERE b.auction_id = $1
		ORDER BY b.amount DESC, b.created_at ASC
		LIMIT 1
	`
	var bID, uID int
	var resID string
	var bid models.Bid
	err = txOrDB.QueryRowContext(ctx, bidQuery, auctionID).Scan(&bID, &bid.Amount, &bid.CreatedAt, &resID, &uID, &bid.Bidder.Name)
	if err == nil {
		bid.ID = strconv.Itoa(bID)
		bid.Bidder.ID = strconv.Itoa(uID)
		bid.ReservationID = resID
		auction.WinningBid = &bid
	}

	// Get participants
	partQuery := `
		SELECT b.user_id, MAX(b.user_name) 
		FROM bids b
		WHERE b.auction_id = $1
		GROUP BY b.user_id
	`
	rows, err := txOrDB.QueryContext(ctx, partQuery, auctionID)
	if err == nil {
		defer rows.Close()
		auction.Participants = []models.UserSummary{}
		for rows.Next() {
			var pUID int
			var pName string
			if err := rows.Scan(&pUID, &pName); err == nil {
				auction.Participants = append(auction.Participants, models.UserSummary{
					ID:   strconv.Itoa(pUID),
					Name: pName,
				})
			}
		}
	} else {
		auction.Participants = []models.UserSummary{}
	}

	return &auction, nil
}

func (r *AuctionRepository) GetAuctionByID(ctx context.Context, id int) (*models.Auction, error) {
	return r.getAuction(ctx, r.db, id)
}

func (r *AuctionRepository) GetAuctionByItemID(ctx context.Context, itemID string) (*models.Auction, error) {
	var aID int
	err := r.db.QueryRowContext(ctx, "SELECT id FROM auctions WHERE item_id = $1", itemID).Scan(&aID)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return r.getAuction(ctx, r.db, aID)
}

func (r *AuctionRepository) GetAuctionForUpdate(ctx context.Context, tx *sql.Tx, auctionID int) (*models.Auction, error) {
	var aID int
	var status string
	err := tx.QueryRowContext(ctx, "SELECT id, status FROM auctions WHERE id = $1 FOR UPDATE", auctionID).Scan(&aID, &status)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	auction, err := r.getAuction(ctx, tx, aID)
	if err == nil && status == "CERRADA" {
		auction.Status = "CLOSED"
	}
	return auction, err
}

func (r *AuctionRepository) CreateAuction(ctx context.Context, itemID string, basePrice float64, endsAt time.Time) (*models.Auction, error) {
	var aID int
	query := `INSERT INTO auctions (item_id, current_price, ends_at, status) VALUES ($1, $2, $3, 'abierta') RETURNING id`
	err := r.db.QueryRowContext(ctx, query, itemID, basePrice, endsAt).Scan(&aID)
	if err != nil {
		return nil, err
	}
	return r.getAuction(ctx, r.db, aID)
}

func (r *AuctionRepository) UpdateAuctionPrice(ctx context.Context, tx *sql.Tx, auctionID int, newPrice float64) error {
	_, err := tx.ExecContext(ctx, "UPDATE auctions SET current_price = $1 WHERE id = $2", newPrice, auctionID)
	return err
}

func (r *AuctionRepository) CreateBid(ctx context.Context, tx *sql.Tx, auctionID int, userID int, userName string, amount float64, reservationID string) (*models.Bid, error) {
	var bidID int
	err := tx.QueryRowContext(ctx, "INSERT INTO bids (auction_id, user_id, user_name, amount, reservation_id) VALUES ($1, $2, $3, $4, $5) RETURNING id", auctionID, userID, userName, amount, reservationID).Scan(&bidID)
	if err != nil {
		return nil, err
	}
	// Fetch the full bid
	var bid models.Bid
	var uID int
	err = tx.QueryRowContext(ctx, `
		SELECT b.id, b.amount, b.created_at, b.user_id, b.user_name 
		FROM bids b WHERE b.id = $1
	`, bidID).Scan(&bidID, &bid.Amount, &bid.CreatedAt, &uID, &bid.Bidder.Name)
	if err != nil {
		return nil, err
	}
	bid.ID = strconv.Itoa(bidID)
	bid.Bidder.ID = strconv.Itoa(uID)
	return &bid, nil
}

// Billetera methods for transaction
func (r *AuctionRepository) GetAuctionsByItemIDs(ctx context.Context, itemIDs []string) ([]models.Auction, error) {
	if len(itemIDs) == 0 {
		return []models.Auction{}, nil
	}
	
	query := `SELECT id FROM auctions WHERE item_id = ANY($1)`
	rows, err := r.db.QueryContext(ctx, query, pq.Array(itemIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	
	var auctions []models.Auction
	for rows.Next() {
		var aID int
		if err := rows.Scan(&aID); err == nil {
			a, err2 := r.getAuction(ctx, r.db, aID)
			if err2 == nil && a != nil {
				auctions = append(auctions, *a)
			}
		}
	}
	return auctions, nil
}

func (r *AuctionRepository) GetAuctionsByIDs(ctx context.Context, ids []int) ([]models.Auction, error) {
	if len(ids) == 0 {
		return []models.Auction{}, nil
	}
	
	var ids64 []int64
	for _, id := range ids {
		ids64 = append(ids64, int64(id))
	}

	query := `SELECT id FROM auctions WHERE id = ANY($1)`
	rows, err := r.db.QueryContext(ctx, query, pq.Array(ids64))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	
	var auctions []models.Auction
	for rows.Next() {
		var aID int
		if err := rows.Scan(&aID); err == nil {
			a, err2 := r.getAuction(ctx, r.db, aID)
			if err2 == nil && a != nil {
				auctions = append(auctions, *a)
			}
		}
	}
	return auctions, nil
}

type ExpiredAuction struct {
	IDInt        int
	ItemID       string
	CurrentPrice float64
	WinnerID     *int
	ReservationID *string
	Participants []string
}

// CloseNextExpired cierra una subasta vencida y llama a publish con sus datos. Devuelve false si no
// queda ninguna. La fila se bloquea, y SKIP LOCKED hace que otra copia del servicio no tome la misma.
// Si publish falla se deshace todo, así la subasta sigue abierta en la base y se reintenta después.
func (r *AuctionRepository) CloseNextExpired(ctx context.Context, publish func(ExpiredAuction) error) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	ea := ExpiredAuction{Participants: []string{}}
	err = tx.QueryRowContext(ctx, `
		SELECT id, item_id, current_price FROM auctions
		WHERE status = 'abierta' AND ends_at < NOW()
		ORDER BY ends_at, id
		LIMIT 1
		FOR UPDATE SKIP LOCKED
	`).Scan(&ea.IDInt, &ea.ItemID, &ea.CurrentPrice)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}

	var winnerID int
	var reservationID string
	err = tx.QueryRowContext(ctx, `
		SELECT user_id, reservation_id FROM bids WHERE auction_id = $1
		ORDER BY amount DESC, created_at ASC LIMIT 1
	`, ea.IDInt).Scan(&winnerID, &reservationID)
	if err == nil {
		ea.WinnerID, ea.ReservationID = &winnerID, &reservationID
	} else if err != sql.ErrNoRows {
		return false, err
	}

	rows, err := tx.QueryContext(ctx, "SELECT DISTINCT user_id FROM bids WHERE auction_id = $1", ea.IDInt)
	if err != nil {
		return false, err
	}
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			rows.Close()
			return false, err
		}
		ea.Participants = append(ea.Participants, strconv.Itoa(p))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}

	if _, err := tx.ExecContext(ctx, "UPDATE auctions SET status = 'CERRADA' WHERE id = $1", ea.IDInt); err != nil {
		return false, err
	}
	// Se publica antes del COMMIT: si fallara después, se publicaría dos veces (los consumidores lo
	// toleran), pero nunca quedaría cerrada sin avisar.
	if err := publish(ea); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
