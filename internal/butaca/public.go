package butaca

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type PublicPerformance struct {
	ID        uuid.UUID   `json:"id"`
	ShowID    uuid.UUID   `json:"show_id"`
	ShowTitle string      `json:"show_title"`
	HallName  string      `json:"hall_name"`
	HallType  string      `json:"hall_type"`
	StartsAt  time.Time   `json:"starts_at"`
	TimeZone  string      `json:"time_zone"`
	Available int         `json:"available"`
	Prices    []PriceView `json:"prices"`
}

type MapCell struct {
	Aisle       bool       `json:"aisle,omitempty"`
	SeatID      *uuid.UUID `json:"seat_id,omitempty"`
	Label       string     `json:"label,omitempty"`
	Zone        int        `json:"zone,omitempty"`
	ZoneName    string     `json:"zone_name,omitempty"`
	AmountCents int64      `json:"amount_cents,omitempty"`
	Available   bool       `json:"available"`
}

type MapRow struct {
	Label string    `json:"label"`
	Cells []MapCell `json:"cells"`
}

type PerformanceMap struct {
	ID        uuid.UUID `json:"id"`
	ShowTitle string    `json:"show_title"`
	HallName  string    `json:"hall_name"`
	HallType  string    `json:"hall_type"`
	StartsAt  time.Time `json:"starts_at"`
	TimeZone  string    `json:"time_zone"`
	Rows      []MapRow  `json:"rows"`
	Available int       `json:"available"`
	Price     int64     `json:"price"`
}

type MyOrdersInput struct {
	Tokens []string `json:"tokens"`
}

type TicketView struct {
	Label           string `json:"label"`
	Zone            int    `json:"zone"`
	ZoneName        string `json:"zone_name"`
	PriceCents      int64  `json:"price_cents"`
	DiscountName    string `json:"discount_name"`
	DiscountPercent int    `json:"discount_percent"`
	Code            string `json:"code"`
	HasSeat         bool   `json:"has_seat"`
}

type OrderView struct {
	ID                uuid.UUID    `json:"id"`
	Folio             string       `json:"folio"`
	Status            string       `json:"status"`
	RefundRequested   bool         `json:"refund_requested"`
	Refunded          bool         `json:"refunded"`
	PerformanceStatus string       `json:"performance_status"`
	ShowTitle         string       `json:"show_title"`
	HallName          string       `json:"hall_name"`
	StartsAt          time.Time    `json:"starts_at"`
	TimeZone          string       `json:"time_zone"`
	Tickets           []TicketView `json:"tickets"`
}

func (s *Service) publicPerformances(ctx context.Context, install uuid.UUID) ([]PublicPerformance, error) {
	return s.salePerformances(ctx, install, false)
}

func (s *Service) teamPerformances(ctx context.Context, install uuid.UUID) ([]PublicPerformance, error) {
	return s.salePerformances(ctx, install, true)
}

func (s *Service) salePerformances(ctx context.Context, install uuid.UUID, team bool) ([]PublicPerformance, error) {
	timeZone, err := s.timeZone(ctx, install)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.show_id, sh.title, h.name, h.type, p.starts_at,
			(
				SELECT count(*)::int
				FROM seats seat
				WHERE seat.install_id = p.install_id AND seat.hall_id = p.hall_id AND seat.active
					AND EXISTS (
						SELECT 1 FROM prices price
						WHERE price.install_id = seat.install_id AND price.performance_id = p.id
							AND price.zone_number = seat.zone_number
					)
					AND NOT EXISTS (
						SELECT 1 FROM seat_claims claim
						WHERE claim.install_id = seat.install_id AND claim.performance_id = p.id AND claim.seat_id = seat.id
							AND (claim.until IS NULL OR claim.until > now())
					)
			)
		FROM performances p
		JOIN shows sh ON sh.install_id = p.install_id AND sh.id = p.show_id
		JOIN halls h ON h.install_id = p.install_id AND h.id = p.hall_id
		WHERE p.install_id = $1 AND p.status = 'on_sale'
			AND p.starts_at > CASE WHEN $2 THEN now() - interval '60 minutes' ELSE now() END
		ORDER BY p.starts_at, sh.title`, install, team)
	if err != nil {
		return nil, fmt.Errorf("leer funciones públicas: %w", err)
	}
	defer rows.Close()
	var performances []PublicPerformance
	for rows.Next() {
		var performance PublicPerformance
		performance.TimeZone = timeZone
		if err := rows.Scan(&performance.ID, &performance.ShowID, &performance.ShowTitle, &performance.HallName,
			&performance.HallType, &performance.StartsAt, &performance.Available); err != nil {
			return nil, fmt.Errorf("leer funciones públicas: %w", err)
		}
		performance.Prices, err = s.performancePrices(ctx, install, performance.ID)
		if err != nil {
			return nil, err
		}
		performances = append(performances, performance)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer funciones públicas: %w", err)
	}
	return performances, nil
}

func (s *Service) performanceMap(ctx context.Context, install, performanceID uuid.UUID) (PerformanceMap, error) {
	return s.performanceMapWithin(ctx, install, performanceID, 0)
}

func (s *Service) teamPerformanceMap(ctx context.Context, install, performanceID uuid.UUID) (PerformanceMap, error) {
	return s.performanceMapWithin(ctx, install, performanceID, 60*time.Minute)
}

func (s *Service) panelPerformanceMap(ctx context.Context, install, performanceID uuid.UUID) (PerformanceMap, error) {
	return s.performanceMapWithin(ctx, install, performanceID, 6*time.Hour)
}

func (s *Service) performanceMapWithin(ctx context.Context, install, performanceID uuid.UUID, since time.Duration) (PerformanceMap, error) {
	var view PerformanceMap
	var hallID uuid.UUID
	var layout []byte
	err := s.db.QueryRow(ctx, `
		SELECT p.hall_id, sh.title, h.name, h.type, p.starts_at, h.layout
		FROM performances p
		JOIN shows sh ON sh.install_id = p.install_id AND sh.id = p.show_id
		JOIN halls h ON h.install_id = p.install_id AND h.id = p.hall_id
		WHERE p.install_id = $1 AND p.id = $2 AND p.status = 'on_sale'
			AND p.starts_at > now() - make_interval(secs => $3)`,
		install, performanceID, since.Seconds()).Scan(&hallID, &view.ShowTitle, &view.HallName, &view.HallType, &view.StartsAt, &layout)
	if errors.Is(err, pgx.ErrNoRows) {
		return PerformanceMap{}, ErrNotFound
	}
	if err != nil {
		return PerformanceMap{}, fmt.Errorf("leer el mapa: %w", err)
	}
	view.ID, view.TimeZone = performanceID, defaultTimeZone
	if view.TimeZone, err = s.timeZone(ctx, install); err != nil {
		return PerformanceMap{}, err
	}
	var rows []HallRow
	if err := json.Unmarshal(layout, &rows); err != nil {
		return PerformanceMap{}, fmt.Errorf("leer las filas: %w", err)
	}
	zones, err := s.zones(ctx, install, hallID, true)
	if err != nil {
		return PerformanceMap{}, err
	}
	zoneNames := make(map[int]string, len(zones))
	for _, zone := range zones {
		zoneNames[zone.Number] = zone.Name
	}
	prices, err := s.performancePrices(ctx, install, performanceID)
	if err != nil {
		return PerformanceMap{}, err
	}
	priceByZone := make(map[int]int64, len(prices))
	for _, price := range prices {
		priceByZone[price.ZoneNumber] = price.AmountCents
	}
	if view.HallType == "general" {
		view.Price = priceByZone[1]
		if err := s.db.QueryRow(ctx, `
			SELECT count(*)::int
			FROM seats seat
			WHERE seat.install_id = $1 AND seat.hall_id = $2 AND seat.active
				AND EXISTS (
					SELECT 1 FROM prices price
					WHERE price.install_id = seat.install_id AND price.performance_id = $3
						AND price.zone_number = seat.zone_number
				)
				AND NOT EXISTS (
					SELECT 1 FROM seat_claims claim
					WHERE claim.install_id = seat.install_id AND claim.performance_id = $3 AND claim.seat_id = seat.id
						AND (claim.until IS NULL OR claim.until > now())
				)`, install, hallID, performanceID).Scan(&view.Available); err != nil {
			return PerformanceMap{}, fmt.Errorf("contar lugares libres: %w", err)
		}
		return view, nil
	}
	seatByPosition := make(map[string]MapCell)
	seats, err := s.db.Query(ctx, `
		SELECT seat.id, seat.row_label, seat.seat_number, seat.position, seat.zone_number,
			NOT EXISTS (
				SELECT 1 FROM seat_claims claim
				WHERE claim.install_id = seat.install_id AND claim.performance_id = $3 AND claim.seat_id = seat.id
					AND (claim.until IS NULL OR claim.until > now())
			) AS available
		FROM seats seat
		WHERE seat.install_id = $1 AND seat.hall_id = $2 AND seat.active
		ORDER BY seat.row_label, seat.position`, install, hallID, performanceID)
	if err != nil {
		return PerformanceMap{}, fmt.Errorf("leer las butacas: %w", err)
	}
	defer seats.Close()
	for seats.Next() {
		var id uuid.UUID
		var label string
		var number, position, zone int
		var available bool
		if err := seats.Scan(&id, &label, &number, &position, &zone, &available); err != nil {
			return PerformanceMap{}, fmt.Errorf("leer las butacas: %w", err)
		}
		available = available && priceByZone[zone] > 0
		seatByPosition[fmt.Sprintf("%s:%d", label, position)] = MapCell{
			SeatID: &id, Label: fmt.Sprintf("%s%d", label, number), Zone: zone, ZoneName: zoneNames[zone],
			AmountCents: priceByZone[zone], Available: available,
		}
		if available {
			view.Available++
		}
	}
	if err := seats.Err(); err != nil {
		return PerformanceMap{}, fmt.Errorf("leer las butacas: %w", err)
	}
	for _, row := range rows {
		mapRow := MapRow{Label: row.Label, Cells: make([]MapCell, 0, len(row.Cells))}
		for position, cell := range []byte(row.Cells) {
			if cell == '.' {
				mapRow.Cells = append(mapRow.Cells, MapCell{Aisle: true})
				continue
			}
			mapRow.Cells = append(mapRow.Cells, seatByPosition[fmt.Sprintf("%s:%d", row.Label, position+1)])
		}
		view.Rows = append(view.Rows, mapRow)
	}
	return view, nil
}

func (s *Service) myOrders(ctx context.Context, install uuid.UUID, tokens []string) ([]OrderView, error) {
	if len(tokens) > 20 {
		return nil, ErrTooManyOrders
	}
	var orders []OrderView
	seen := make(map[uuid.UUID]bool, len(tokens))
	for _, token := range tokens {
		proof, err := makeTokenHash(token)
		if err != nil {
			continue
		}
		var order OrderView
		var performanceID uuid.UUID
		err = s.db.QueryRow(ctx, `
			SELECT o.id, o.folio, o.status, o.refund_requested, o.refunded_at IS NOT NULL,
				p.status, sh.title, h.name, p.starts_at, p.id
			FROM orders o
			JOIN performances p ON p.install_id = o.install_id AND p.id = o.performance_id
			JOIN shows sh ON sh.install_id = p.install_id AND sh.id = p.show_id
			JOIN halls h ON h.install_id = p.install_id AND h.id = p.hall_id
			WHERE o.install_id = $1 AND o.order_token_hash = $2`,
			install, proof[:]).Scan(&order.ID, &order.Folio, &order.Status, &order.RefundRequested,
			&order.Refunded, &order.PerformanceStatus, &order.ShowTitle,
			&order.HallName, &order.StartsAt, &performanceID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("buscar tus boletos: %w", err)
		}
		if seen[order.ID] {
			continue
		}
		seen[order.ID] = true
		order.TimeZone, err = s.timeZone(ctx, install)
		if err != nil {
			return nil, err
		}
		if (order.Status == "paid" || order.Status == "outside") && !order.RefundRequested &&
			order.PerformanceStatus != "cancelled" {
			order.Tickets, err = s.orderTickets(ctx, install, order.ID, performanceID)
			if err != nil {
				return nil, err
			}
		}
		orders = append(orders, order)
	}
	return orders, nil
}

func (s *Service) orderTickets(ctx context.Context, install, order, performance uuid.UUID) ([]TicketView, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.seat_id IS NOT NULL, coalesce(seat.row_label, ''), coalesce(seat.seat_number, 0),
			t.zone_number, zone.name, t.price_cents, coalesce(t.discount_name, ''), t.discount_percent, t.code
		FROM tickets t
		LEFT JOIN seats seat ON seat.install_id = t.install_id AND seat.hall_id = t.hall_id AND seat.id = t.seat_id
		JOIN zones zone ON zone.install_id = t.install_id AND zone.hall_id = t.hall_id AND zone.zone_number = t.zone_number
		WHERE t.install_id = $1 AND t.order_id = $2 AND t.performance_id = $3
		ORDER BY seat.row_label NULLS LAST, seat.seat_number NULLS LAST, t.id`,
		install, order, performance)
	if err != nil {
		return nil, fmt.Errorf("leer tus boletos: %w", err)
	}
	defer rows.Close()
	var tickets []TicketView
	for rows.Next() {
		var hasSeat bool
		var row string
		var number int
		var ticket TicketView
		if err := rows.Scan(&hasSeat, &row, &number, &ticket.Zone, &ticket.ZoneName,
			&ticket.PriceCents, &ticket.DiscountName, &ticket.DiscountPercent, &ticket.Code); err != nil {
			return nil, fmt.Errorf("leer tus boletos: %w", err)
		}
		if hasSeat {
			ticket.Label = fmt.Sprintf("%s%d", row, number)
			ticket.HasSeat = true
		}
		tickets = append(tickets, ticket)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer tus boletos: %w", err)
	}
	return tickets, nil
}

var ErrTooManyOrders = errors.New("solo puedes consultar hasta 20 pedidos")
