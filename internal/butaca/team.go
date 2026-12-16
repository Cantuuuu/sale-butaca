package butaca

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"modulo/kit/sale"
)

const (
	maxTeamTickets = 50
	maxTeamSales   = 50
)

type TeamSeatInput struct {
	SeatID     uuid.UUID `json:"seat_id"`
	DiscountID uuid.UUID `json:"discount_id,omitempty"`
}

type TeamOrderInput struct {
	PerformanceID    uuid.UUID       `json:"performance_id"`
	Seats            []TeamSeatInput `json:"seats,omitempty"`
	Quantity         int             `json:"quantity,omitempty"`
	DiscountID       uuid.UUID       `json:"discount_id,omitempty"`
	QuotedTotalCents int64           `json:"quoted_total_cents"`
}

type TeamQuote struct {
	Tickets    []TeamQuoteTicket `json:"tickets"`
	TotalCents int64             `json:"total_cents"`
}

type TeamQuoteTicket struct {
	SeatID          uuid.UUID `json:"seat_id"`
	Label           string    `json:"label"`
	Zone            int       `json:"zone"`
	BasePriceCents  int64     `json:"base_price_cents"`
	PriceCents      int64     `json:"price_cents"`
	DiscountName    string    `json:"discount_name,omitempty"`
	DiscountPercent int       `json:"discount_percent"`
}

type TeamOrderReply struct {
	Folio      string `json:"folio"`
	ProposalID string `json:"proposal_id"`
}

type TeamSaleView struct {
	CreatedAt   time.Time `json:"created_at"`
	Folio       string    `json:"folio"`
	ProposalID  string    `json:"proposal_id,omitempty"`
	ShowTitle   string    `json:"show_title"`
	TicketCount int       `json:"ticket_count"`
	TotalCents  int64     `json:"total_cents"`
	Status      string    `json:"status"`
}

type TeamSalesReply struct {
	Sales []TeamSaleView `json:"sales"`
	More  bool           `json:"more"`
}

type TeamDiscountView struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Percent int       `json:"percent"`
}

type reservationRequest struct {
	installID        uuid.UUID
	pointID          uuid.UUID
	performanceID    uuid.UUID
	seatIDs          []uuid.UUID
	seatDiscounts    map[uuid.UUID]uuid.UUID
	quantityDiscount uuid.UUID
	quantity         int
	maxTickets       int
	channel          string
	memberID         string
	team             bool
	quotedTotalCents int64
}

type pricedSeat struct {
	seat
	basePrice       int64
	price           int64
	discountID      uuid.UUID
	discountName    string
	discountPercent int
}

type reservationDetails struct {
	hallID  uuid.UUID
	title   string
	tickets []pricedSeat
	total   int64
}

func teamReservation(team sale.Team, input TeamOrderInput) (reservationRequest, error) {
	request := reservationRequest{
		installID: team.InstallID, pointID: team.Point.ID, performanceID: input.PerformanceID,
		maxTickets: maxTeamTickets, channel: "team", memberID: team.Member.ID, team: true,
		quotedTotalCents: input.QuotedTotalCents,
	}
	if team.InstallID == uuid.Nil || team.Point.ID == uuid.Nil {
		return reservationRequest{}, ErrInvalidSelection
	}
	if len(input.Seats) > maxTeamTickets || input.Quantity > maxTeamTickets {
		return reservationRequest{}, ErrTooManyTeamTickets
	}
	if input.Quantity < 0 {
		return reservationRequest{}, ErrInvalidSelection
	}
	if len(input.Seats) == 0 {
		request.quantity = input.Quantity
		request.quantityDiscount = input.DiscountID
	} else {
		if input.Quantity != 0 || input.DiscountID != uuid.Nil {
			return reservationRequest{}, ErrInvalidSelection
		}
		request.seatIDs = make([]uuid.UUID, 0, len(input.Seats))
		request.seatDiscounts = make(map[uuid.UUID]uuid.UUID, len(input.Seats))
		for _, selected := range input.Seats {
			request.seatIDs = append(request.seatIDs, selected.SeatID)
			request.seatDiscounts[selected.SeatID] = selected.DiscountID
		}
	}
	if err := validateReservation(request); err != nil {
		return reservationRequest{}, err
	}
	return request, nil
}

func validateReservation(request reservationRequest) error {
	if request.installID == uuid.Nil || request.performanceID == uuid.Nil {
		return ErrInvalidSelection
	}
	if len(request.seatIDs) > request.maxTickets || request.quantity > request.maxTickets {
		if request.team {
			return ErrTooManyTeamTickets
		}
		return ErrTooManyTickets
	}
	if request.quantity < 0 {
		return ErrInvalidSelection
	}
	if (len(request.seatIDs) == 0 && request.quantity == 0) ||
		(len(request.seatIDs) > 0 && request.quantity != 0) {
		return ErrInvalidSelection
	}
	seen := make(map[uuid.UUID]struct{}, len(request.seatIDs))
	for _, id := range request.seatIDs {
		if id == uuid.Nil {
			return ErrInvalidSelection
		}
		if _, exists := seen[id]; exists {
			return ErrInvalidSelection
		}
		seen[id] = struct{}{}
	}
	if (request.channel != "team" &&
		(len(request.seatDiscounts) != 0 || request.quantityDiscount != uuid.Nil)) ||
		(len(request.seatIDs) > 0 && request.quantityDiscount != uuid.Nil) ||
		(request.quantity > 0 && len(request.seatDiscounts) != 0) {
		return ErrInvalidSelection
	}
	for id := range request.seatDiscounts {
		if _, selected := seen[id]; !selected {
			return ErrInvalidSelection
		}
	}
	return nil
}

func (s *Service) quoteTeam(ctx context.Context, team sale.Team, input TeamOrderInput) (TeamQuote, error) {
	request, err := teamReservation(team, input)
	if err != nil {
		return TeamQuote{}, err
	}
	var quote TeamQuote
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		details, err := s.prepareReservation(ctx, tx, request)
		if err != nil {
			return err
		}
		quote = quoteFromDetails(details)
		return nil
	})
	return quote, err
}

func (s *Service) ProposeTeam(ctx context.Context, team sale.Team, sessionToken string, input TeamOrderInput) (TeamOrderReply, error) {
	request, err := teamReservation(team, input)
	if err != nil {
		return TeamOrderReply{}, err
	}
	order, err := s.reserveOrder(ctx, request)
	if err != nil {
		return TeamOrderReply{}, err
	}
	proposalID, err := s.sale.ProposeFrom(ctx, sale.TeamScreen, sale.Proposal{
		SessionToken: sessionToken,
		InstallID:    team.InstallID,
		AmountCents:  order.total,
		Concept:      makeConcept(order.folio, order.title),
		Metadata:     map[string]string{"order_id": order.id.String()},
	})
	if err != nil {
		var rejected *sale.RejectedError
		if errors.As(err, &rejected) || errors.Is(err, sale.ErrWrongScreen) {
			if releaseErr := s.release(ctx, team.InstallID, order.id); releaseErr != nil {
				return TeamOrderReply{}, errors.Join(err, releaseErr)
			}
		}
		return TeamOrderReply{}, err
	}
	if err := s.saveProposalID(ctx, team.InstallID, order.id, proposalID); err != nil {
		s.log.Error("guardar la propuesta", "error", err)
	}
	return TeamOrderReply{Folio: order.folio, ProposalID: proposalID}, nil
}

func (s *Service) reserveOrder(ctx context.Context, request reservationRequest) (reserved reservedOrder, err error) {
	if err := validateReservation(request); err != nil {
		return reservedOrder{}, err
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		details, err := s.prepareReservation(ctx, tx, request)
		if err != nil {
			return err
		}
		if request.team && details.total != request.quotedTotalCents {
			return ErrTeamQuoteChanged
		}
		id, err := uuid.NewRandom()
		if err != nil {
			return err
		}
		token, proof, err := newOrderToken()
		if err != nil {
			return err
		}
		var pointID any
		if request.pointID != uuid.Nil {
			pointID = request.pointID
		}
		var memberID any
		if request.team {
			memberID = request.memberID
		}
		var folio string
		for range 5 {
			folio, err = newFolio()
			if err != nil {
				return err
			}
			var inserted uuid.UUID
			err = tx.QueryRow(ctx, `
				INSERT INTO orders (install_id, id, performance_id, hall_id, channel, point_id, member_id,
					total_cents, folio, order_token_hash)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
				ON CONFLICT (install_id, folio) DO NOTHING
				RETURNING id`,
				request.installID, id, request.performanceID, details.hallID, request.channel,
				pointID, memberID, details.total, folio, proof[:]).Scan(&inserted)
			if err == nil {
				break
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("guardar el pedido: %w", err)
			}
		}
		if err != nil {
			return errors.New("no pudimos crear un folio")
		}
		selectedSeats := make([]seat, 0, len(details.tickets))
		for _, ticket := range details.tickets {
			selectedSeats = append(selectedSeats, ticket.seat)
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM seat_claims
			WHERE install_id = $1 AND performance_id = $2 AND seat_id = ANY($3)
				AND until IS NOT NULL AND until <= now()`,
			request.installID, request.performanceID, seatIDs(selectedSeats)); err != nil {
			return fmt.Errorf("liberar apartados vencidos: %w", err)
		}
		for _, ticket := range details.tickets {
			ticketID, err := uuid.NewRandom()
			if err != nil {
				return err
			}
			code, err := newTicketCode()
			if err != nil {
				return err
			}
			var discountID, discountName any
			if ticket.discountID != uuid.Nil {
				discountID, discountName = ticket.discountID, ticket.discountName
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO tickets (install_id, id, order_id, performance_id, hall_id, seat_id, zone_number,
					base_price_cents, price_cents, discount_id, discount_name, discount_percent, code)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
				request.installID, ticketID, id, request.performanceID, details.hallID, ticket.ID, ticket.Zone,
				ticket.basePrice, ticket.price, discountID, discountName, ticket.discountPercent, code); err != nil {
				return fmt.Errorf("guardar el boleto: %w", err)
			}
			tag, err := tx.Exec(ctx, `
				INSERT INTO seat_claims (install_id, performance_id, hall_id, seat_id, order_id, until)
				VALUES ($1, $2, $3, $4, $5, now() + interval '12 minutes')
				ON CONFLICT (performance_id, seat_id) DO NOTHING`,
				request.installID, request.performanceID, details.hallID, ticket.ID, id)
			if err != nil {
				return fmt.Errorf("apartar la butaca: %w", err)
			}
			if tag.RowsAffected() != 1 {
				return ErrSeatUnavailable
			}
		}
		reserved = reservedOrder{id: id, folio: folio, title: details.title, total: details.total, token: token}
		return nil
	})
	return reserved, err
}

func (s *Service) prepareReservation(ctx context.Context, tx pgx.Tx, request reservationRequest) (reservationDetails, error) {
	var details reservationDetails
	var hallType, status string
	var startsAt time.Time
	if err := tx.QueryRow(ctx, `
		SELECT p.hall_id, h.type, sh.title, p.status, p.starts_at
		FROM performances p
		JOIN halls h ON h.install_id = p.install_id AND h.id = p.hall_id
		JOIN shows sh ON sh.install_id = p.install_id AND sh.id = p.show_id
		WHERE p.install_id = $1 AND p.id = $2
		FOR SHARE OF p, h`,
		request.installID, request.performanceID).Scan(&details.hallID, &hallType, &details.title, &status, &startsAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return reservationDetails{}, ErrNotFound
		}
		return reservationDetails{}, fmt.Errorf("leer la función: %w", err)
	}
	latestStart := time.Now()
	if request.team {
		latestStart = latestStart.Add(-time.Hour)
	}
	if status != "on_sale" || !startsAt.After(latestStart) {
		return reservationDetails{}, ErrPerformanceClosed
	}
	prices, err := readPrices(ctx, tx, request.installID, request.performanceID)
	if err != nil {
		return reservationDetails{}, err
	}
	selected, err := chooseSeats(ctx, tx, request.installID, request.performanceID, details.hallID, hallType,
		PurchaseInput{PerformanceID: request.performanceID, SeatIDs: request.seatIDs, Quantity: request.quantity})
	if err != nil {
		return reservationDetails{}, err
	}
	discounts := make(map[uuid.UUID]DiscountView)
	amounts := make([]int64, 0, len(selected))
	details.tickets = make([]pricedSeat, 0, len(selected))
	for _, chosen := range selected {
		basePrice, ok := prices[chosen.Zone]
		if !ok {
			return reservationDetails{}, ErrInvalidSelection
		}
		discountID := request.quantityDiscount
		if len(request.seatIDs) > 0 {
			discountID = request.seatDiscounts[chosen.ID]
		}
		ticket := pricedSeat{seat: chosen, basePrice: basePrice, discountID: discountID}
		percent := 0
		if discountID != uuid.Nil {
			discount, cached := discounts[discountID]
			if !cached {
				discount, err = activeDiscount(ctx, tx, request.installID, discountID)
				if err != nil {
					return reservationDetails{}, err
				}
				discounts[discountID] = discount
			}
			ticket.discountName, ticket.discountPercent = discount.Name, discount.Percent
			percent = discount.Percent
		}
		ticket.price, err = discountedPriceCents(basePrice, percent)
		if err != nil {
			return reservationDetails{}, err
		}
		available, err := seatAvailable(ctx, tx, request.installID, request.performanceID, chosen.ID)
		if err != nil {
			return reservationDetails{}, err
		}
		if !available {
			return reservationDetails{}, ErrSeatUnavailable
		}
		amounts = append(amounts, ticket.price)
		details.tickets = append(details.tickets, ticket)
	}
	details.total, err = totalCents(amounts)
	if err != nil {
		return reservationDetails{}, err
	}
	return details, nil
}

func seatAvailable(ctx context.Context, tx pgx.Tx, install, performance, seatID uuid.UUID) (bool, error) {
	var available bool
	err := tx.QueryRow(ctx, `
		SELECT NOT EXISTS (
			SELECT 1 FROM seat_claims
			WHERE install_id = $1 AND performance_id = $2 AND seat_id = $3
				AND (until IS NULL OR until > now())
		)`, install, performance, seatID).Scan(&available)
	if err != nil {
		return false, fmt.Errorf("revisar el apartado: %w", err)
	}
	return available, nil
}

func quoteFromDetails(details reservationDetails) TeamQuote {
	quote := TeamQuote{TotalCents: details.total, Tickets: make([]TeamQuoteTicket, 0, len(details.tickets))}
	for _, ticket := range details.tickets {
		quote.Tickets = append(quote.Tickets, TeamQuoteTicket{
			SeatID: ticket.ID, Label: fmt.Sprintf("%s%d", ticket.RowLabel, ticket.Number),
			Zone: ticket.Zone, BasePriceCents: ticket.basePrice,
			PriceCents: ticket.price, DiscountName: ticket.discountName, DiscountPercent: ticket.discountPercent,
		})
	}
	return quote
}

func (s *Service) teamSales(ctx context.Context, install, pointID uuid.UUID) (TeamSalesReply, error) {
	if install == uuid.Nil || pointID == uuid.Nil {
		return TeamSalesReply{}, ErrInvalidSelection
	}
	timeZone, err := s.timeZone(ctx, install)
	if err != nil {
		return TeamSalesReply{}, err
	}
	location, err := time.LoadLocation(timeZone)
	if err != nil {
		return TeamSalesReply{}, fmt.Errorf("cargar la zona horaria: %w", err)
	}
	now := time.Now().In(location)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	end := start.AddDate(0, 0, 1)
	rows, err := s.db.Query(ctx, `
		SELECT o.created_at, o.folio,
			CASE WHEN o.channel = 'team' AND o.status = 'held'
				AND o.created_at > now() - interval '10 minutes' AND NOT EXISTS (
				SELECT 1
				FROM tickets ticket
				LEFT JOIN seat_claims claim ON claim.install_id = ticket.install_id
					AND claim.performance_id = ticket.performance_id
					AND claim.order_id = ticket.order_id AND claim.seat_id = ticket.seat_id
				WHERE ticket.install_id = o.install_id AND ticket.order_id = o.id
					AND (claim.seat_id IS NULL OR claim.until IS NULL OR claim.until <= now())
			) THEN coalesce(o.proposal_id, '') ELSE '' END,
			sh.title,
			count(t.id)::int,
			CASE WHEN o.status = 'outside' THEN o.paid_amount_cents ELSE o.total_cents END,
			o.status
		FROM orders o
		JOIN performances p ON p.install_id = o.install_id AND p.id = o.performance_id
		JOIN shows sh ON sh.install_id = p.install_id AND sh.id = p.show_id
		JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
		WHERE o.install_id = $1 AND o.point_id = $2 AND o.created_at >= $3 AND o.created_at < $4
		GROUP BY o.install_id, o.id, sh.title
		ORDER BY o.created_at DESC, o.folio
		LIMIT 51`, install, pointID, start, end)
	if err != nil {
		return TeamSalesReply{}, fmt.Errorf("leer las ventas del punto: %w", err)
	}
	defer rows.Close()
	var sales []TeamSaleView
	for rows.Next() {
		var view TeamSaleView
		if err := rows.Scan(&view.CreatedAt, &view.Folio, &view.ProposalID, &view.ShowTitle,
			&view.TicketCount, &view.TotalCents, &view.Status); err != nil {
			return TeamSalesReply{}, fmt.Errorf("leer las ventas del punto: %w", err)
		}
		sales = append(sales, view)
	}
	if err := rows.Err(); err != nil {
		return TeamSalesReply{}, fmt.Errorf("leer las ventas del punto: %w", err)
	}
	more := len(sales) > maxTeamSales
	if more {
		sales = sales[:maxTeamSales]
	}
	return TeamSalesReply{Sales: sales, More: more}, nil
}

func (s *Service) teamDiscounts(ctx context.Context, install uuid.UUID) ([]TeamDiscountView, error) {
	discounts, err := s.discounts(ctx, install)
	if err != nil {
		return nil, err
	}
	var active []TeamDiscountView
	for _, discount := range discounts {
		if discount.Active {
			active = append(active, TeamDiscountView{ID: discount.ID, Name: discount.Name, Percent: discount.Percent})
		}
	}
	return active, nil
}
