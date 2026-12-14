package services

import (
	"context"
	"errors"
	"fmt"
	"Pz_subastas_cl/src/models"
	"Pz_subastas_cl/src/repositories"
	"strconv"
	"strings"
	"time"
)

var (
	ErrAuctionClosed     = errors.New("AUCTION_CLOSED")
	ErrBidTooLow         = errors.New("BID_TOO_LOW")
	ErrInsufficientFunds = errors.New("INSUFFICIENT_FUNDS")
	ErrInvalidInput      = errors.New("BAD_USER_INPUT")
	ErrNotFound          = repositories.ErrNotFound
)

type AuctionService struct {
	repo *repositories.AuctionRepository
}

func NewAuctionService(repo *repositories.AuctionRepository) *AuctionService {
	return &AuctionService{repo: repo}
}

func (s *AuctionService) updateStatus(a *models.Auction) {
	if time.Now().UTC().After(a.EndsAt) {
		a.Status = "CLOSED"
	} else {
		a.Status = "OPEN"
	}
}

func (s *AuctionService) CreateAuction(ctx context.Context, itemID string, basePrice float64, endsAt time.Time) (*models.Auction, error) {
	if basePrice <= 0 {
		return nil, ErrInvalidInput
	}
	if time.Now().UTC().After(endsAt) {
		return nil, ErrInvalidInput
	}
	
	auction, err := s.repo.CreateAuction(ctx, itemID, basePrice, endsAt)
	if err != nil {
		fmt.Println("Repo error:", err)
		if strings.Contains(strings.ToLower(err.Error()), "unique") || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return nil, ErrInvalidInput
		}
		return nil, err
	}
	s.updateStatus(auction)
	return auction, nil
}

func (s *AuctionService) GetAuction(ctx context.Context, idStr string) (*models.Auction, error) {
	var auction *models.Auction
	var err error

	if idInt, errParse := strconv.Atoi(idStr); errParse == nil {
		auction, err = s.repo.GetAuctionByID(ctx, idInt)
	} else {
		auction, err = s.repo.GetAuctionByItemID(ctx, idStr)
	}

	if err != nil {
		return nil, err
	}
	s.updateStatus(auction)
	return auction, nil
}

func (s *AuctionService) PlaceBid(ctx context.Context, auctionIDStr string, req models.PlaceBidRequest) (*models.PlaceBidResponse, error) {
	auctionID, err := strconv.Atoi(auctionIDStr)
	if err != nil {
		return nil, ErrNotFound
	}
	userID, err := strconv.Atoi(req.UserID)
	if err != nil {
		return nil, errors.New("BAD_USER_INPUT")
	}
	amount := req.Amount
	reservationID := req.ReservationID

	db := s.repo.DB()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	auction, err := s.repo.GetAuctionForUpdate(ctx, tx, auctionID)
	if err != nil {
		return nil, err
	}
	// Puede estar cerrada en la base aunque el reloj de esta copia vaya atrasado.
	alreadyClosed := auction.Status == "CLOSED"
	s.updateStatus(auction)

	if alreadyClosed || auction.Status == "CLOSED" {
		return nil, ErrAuctionClosed
	}

	if amount < auction.CurrentPrice+100 {
		return nil, ErrBidTooLow
	}

	var releasedReservationID *string
	var prevWinnerID int = 0
	if auction.WinningBid != nil {
		wUID, _ := strconv.Atoi(auction.WinningBid.Bidder.ID)
		if wUID == userID {
			// If it's the same user, we will release their old reservation
			resID := auction.WinningBid.ReservationID
			releasedReservationID = &resID
		}
		prevWinnerID = wUID
	}

	bid, err := s.repo.CreateBid(ctx, tx, auctionID, userID, req.UserName, amount, reservationID)
	if err != nil {
		return nil, err
	}
	err = s.repo.UpdateAuctionPrice(ctx, tx, auctionID, amount)
	if err != nil {
		return nil, err
	}

	if err = tx.Commit(); err != nil {
		return nil, err
	}

	// Los eventos salen después del COMMIT: antes la puja todavía podría deshacerse.
	if prevWinnerID != 0 && prevWinnerID != userID {
		PublishEventAsync("eventos", "PujaSuperada", map[string]interface{}{
			"auctionId":     strconv.Itoa(auctionID),
			"itemId":        auction.ItemID,
			"userId":        strconv.Itoa(prevWinnerID),
			"reservationId": auction.WinningBid.ReservationID,
			"amount":        auction.WinningBid.Amount,
			"newAmount":     amount,
		})
	}

	PublishEventAsync("eventos", "PrecioActualizado", map[string]interface{}{
		"auctionId":    strconv.Itoa(auctionID),
		"currentPrice": amount,
		"bidId":        bid.ID,
		"bidderId":     req.UserID,
	})

	updatedAuction, err := s.repo.GetAuctionByID(ctx, auctionID)
	if err != nil {
		return nil, err
	}
	s.updateStatus(updatedAuction)

	return &models.PlaceBidResponse{
		Bid:                   *bid,
		Auction:               *updatedAuction,
		ReleasedReservationID: releasedReservationID,
	}, nil
}

func (s *AuctionService) GetAuctionsByItemIDs(ctx context.Context, itemIDs []string) ([]models.Auction, error) {
	auctions, err := s.repo.GetAuctionsByItemIDs(ctx, itemIDs)
	if err != nil {
		return nil, err
	}
	for i := range auctions {
		s.updateStatus(&auctions[i])
	}
	return auctions, nil
}

func (s *AuctionService) GetAuctionsByIDs(ctx context.Context, idsStr []string) ([]models.Auction, error) {
	var ids []int
	for _, idStr := range idsStr {
		if id, err := strconv.Atoi(idStr); err == nil {
			ids = append(ids, id)
		}
	}
	auctions, err := s.repo.GetAuctionsByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for i := range auctions {
		s.updateStatus(&auctions[i])
	}
	return auctions, nil
}

// CloseExpiredAuctions cierra las subastas vencidas. Varias copias del servicio pueden llamarlo a
// la vez: cada subasta la cierra una sola.
func (s *AuctionService) CloseExpiredAuctions(ctx context.Context) (int, error) {
	count := 0
	for {
		closed, err := s.repo.CloseNextExpired(ctx, func(a repositories.ExpiredAuction) error {
			return PublishEvent(ctx, "eventos", "SubastaCerrada", closedEvent(a))
		})
		if err != nil {
			return count, err
		}
		if !closed {
			return count, nil
		}
		count++
	}
}

func closedEvent(a repositories.ExpiredAuction) map[string]interface{} {
	event := map[string]interface{}{
		"auctionId":      strconv.Itoa(a.IDInt),
		"itemId":         a.ItemID,
		"winnerId":       nil,
		"amount":         nil,
		"reservationId":  nil,
		"participantIds": a.Participants,
		"closedAt":       time.Now().UTC().Format(time.RFC3339),
	}
	if a.WinnerID != nil {
		event["winnerId"] = strconv.Itoa(*a.WinnerID)
		event["amount"] = a.CurrentPrice
		event["reservationId"] = a.ReservationID
	}
	return event
}
