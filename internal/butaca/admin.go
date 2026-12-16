package butaca

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var mexicoTimeZones = []string{
	"America/Bahia_Banderas",
	"America/Cancun",
	"America/Chihuahua",
	"America/Ciudad_Juarez",
	"America/Hermosillo",
	"America/Matamoros",
	"America/Mazatlan",
	"America/Merida",
	"America/Mexico_City",
	"America/Monterrey",
	"America/Ojinaga",
	"America/Tijuana",
}

type HallRow struct {
	Label string `json:"label"`
	Cells string `json:"cells"`
}

type Zone struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
}

type HallInput struct {
	Name     string         `json:"name"`
	Type     string         `json:"type"`
	Capacity int            `json:"capacity"`
	Rows     []string       `json:"rows"`
	Zones    map[int]string `json:"zones"`
}

type HallView struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Type     string    `json:"type"`
	Capacity int       `json:"capacity"`
	Rows     []HallRow `json:"rows"`
	Zones    []Zone    `json:"zones"`
}

type ShowInput struct {
	Title string `json:"title"`
}

type ShowView struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
}

type PerformanceInput struct {
	ShowID   uuid.UUID     `json:"show_id"`
	HallID   uuid.UUID     `json:"hall_id"`
	StartsAt string        `json:"starts_at"`
	Prices   map[int]int64 `json:"prices"`
}

type PriceView struct {
	ZoneNumber  int    `json:"zone_number"`
	ZoneName    string `json:"zone_name"`
	AmountCents int64  `json:"amount_cents"`
}

type PerformanceView struct {
	ID        uuid.UUID   `json:"id"`
	ShowID    uuid.UUID   `json:"show_id"`
	ShowTitle string      `json:"show_title"`
	HallID    uuid.UUID   `json:"hall_id"`
	HallName  string      `json:"hall_name"`
	HallType  string      `json:"hall_type"`
	StartsAt  time.Time   `json:"starts_at"`
	Status    string      `json:"status"`
	Prices    []PriceView `json:"prices"`
}

type PanelData struct {
	TimeZone     string            `json:"time_zone"`
	TimeZones    []string          `json:"time_zones"`
	Halls        []HallView        `json:"halls"`
	Shows        []ShowView        `json:"shows"`
	Performances []PerformanceView `json:"performances"`
	Discounts    []DiscountView    `json:"discounts"`
	Team         []TeamMemberView  `json:"team"`
	Points       []PanelPointView  `json:"points"`
}

type PerformanceSales struct {
	SoldCount         int                     `json:"sold_count"`
	PaidCount         int                     `json:"paid_count"`
	PaidTotalCents    int64                   `json:"paid_total_cents"`
	OutsideCount      int                     `json:"outside_count"`
	OutsideTotalCents int64                   `json:"outside_total_cents"`
	AdmittedCount     int                     `json:"admitted_count"`
	Status            string                  `json:"status"`
	Tickets           []PerformanceTicketView `json:"tickets"`
	NeedsSeat         []OrderWithoutSeats     `json:"needs_seat"`
	ByPoint           []PointSalesView        `json:"by_point"`
	ByMember          []MemberSalesView       `json:"by_member"`
	ByDiscount        []DiscountSalesView     `json:"by_discount"`
	Refunds           []RefundView            `json:"refunds"`
}

type PerformanceTicketView struct {
	Folio           string `json:"folio"`
	Status          string `json:"status"`
	Label           string `json:"label"`
	PriceCents      int64  `json:"price_cents"`
	DiscountName    string `json:"discount_name"`
	DiscountPercent int    `json:"discount_percent"`
}

type OrderWithoutSeats struct {
	OrderID      uuid.UUID             `json:"order_id"`
	Folio        string                `json:"folio"`
	MissingSeats int                   `json:"missing_seats"`
	TotalCents   int64                 `json:"total_cents"`
	Tickets      []NeedsSeatTicketView `json:"tickets"`
}

func (s *Service) setTimeZone(ctx context.Context, install uuid.UUID, name string) error {
	if !contains(mexicoTimeZones, name) {
		return ErrInvalidTimeZone
	}
	if _, err := time.LoadLocation(name); err != nil {
		return ErrInvalidTimeZone
	}
	if _, err := s.db.Exec(ctx, `
		INSERT INTO settings (install_id, time_zone) VALUES ($1, $2)
		ON CONFLICT (install_id) DO UPDATE SET time_zone = excluded.time_zone`, install, name); err != nil {
		return fmt.Errorf("guardar la zona horaria: %w", err)
	}
	return nil
}

func (s *Service) timeZone(ctx context.Context, install uuid.UUID) (string, error) {
	var name string
	err := s.db.QueryRow(ctx, `SELECT time_zone FROM settings WHERE install_id = $1`, install).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		return defaultTimeZone, nil
	}
	if err != nil {
		return "", fmt.Errorf("leer la zona horaria: %w", err)
	}
	return name, nil
}

func (s *Service) panelData(ctx context.Context, install uuid.UUID) (PanelData, error) {
	data := PanelData{
		TimeZones: mexicoTimeZones,
		Team:      []TeamMemberView{},
		Points:    []PanelPointView{},
	}
	var err error
	if data.TimeZone, err = s.timeZone(ctx, install); err != nil {
		return PanelData{}, err
	}
	if data.Halls, err = s.halls(ctx, install); err != nil {
		return PanelData{}, err
	}
	if data.Shows, err = s.shows(ctx, install); err != nil {
		return PanelData{}, err
	}
	if data.Performances, err = s.performances(ctx, install); err != nil {
		return PanelData{}, err
	}
	if data.Discounts, err = s.discounts(ctx, install); err != nil {
		return PanelData{}, err
	}
	if data.Team, err = s.teamMembers(ctx, install); err != nil {
		return PanelData{}, err
	}
	if data.Points, err = s.panelPoints(ctx, install); err != nil {
		return PanelData{}, err
	}
	return data, nil
}

func (s *Service) halls(ctx context.Context, install uuid.UUID) ([]HallView, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, name, type, capacity, layout
		FROM halls
		WHERE install_id = $1
		ORDER BY name, id`, install)
	if err != nil {
		return nil, fmt.Errorf("leer las salas: %w", err)
	}
	defer rows.Close()
	var halls []HallView
	for rows.Next() {
		var hall HallView
		var layout []byte
		if err := rows.Scan(&hall.ID, &hall.Name, &hall.Type, &hall.Capacity, &layout); err != nil {
			return nil, fmt.Errorf("leer las salas: %w", err)
		}
		if err := json.Unmarshal(layout, &hall.Rows); err != nil {
			return nil, fmt.Errorf("leer las filas: %w", err)
		}
		hall.Zones, err = s.zones(ctx, install, hall.ID, true)
		if err != nil {
			return nil, err
		}
		halls = append(halls, hall)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer las salas: %w", err)
	}
	return halls, nil
}

func (s *Service) zones(ctx context.Context, install, hall uuid.UUID, activeOnly bool) ([]Zone, error) {
	query := `SELECT zone_number, name FROM zones WHERE install_id = $1 AND hall_id = $2`
	if activeOnly {
		query += ` AND active`
	}
	query += ` ORDER BY zone_number`
	rows, err := s.db.Query(ctx, query, install, hall)
	if err != nil {
		return nil, fmt.Errorf("leer las zonas: %w", err)
	}
	defer rows.Close()
	var zones []Zone
	for rows.Next() {
		var zone Zone
		if err := rows.Scan(&zone.Number, &zone.Name); err != nil {
			return nil, fmt.Errorf("leer las zonas: %w", err)
		}
		zones = append(zones, zone)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer las zonas: %w", err)
	}
	return zones, nil
}

func (s *Service) shows(ctx context.Context, install uuid.UUID) ([]ShowView, error) {
	rows, err := s.db.Query(ctx, `SELECT id, title FROM shows WHERE install_id = $1 ORDER BY title, id`, install)
	if err != nil {
		return nil, fmt.Errorf("leer las obras: %w", err)
	}
	defer rows.Close()
	var shows []ShowView
	for rows.Next() {
		var show ShowView
		if err := rows.Scan(&show.ID, &show.Title); err != nil {
			return nil, fmt.Errorf("leer las obras: %w", err)
		}
		shows = append(shows, show)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer las obras: %w", err)
	}
	return shows, nil
}

func (s *Service) performances(ctx context.Context, install uuid.UUID) ([]PerformanceView, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.show_id, sh.title, p.hall_id, h.name, h.type, p.starts_at, p.status
		FROM performances p
		JOIN shows sh ON sh.install_id = p.install_id AND sh.id = p.show_id
		JOIN halls h ON h.install_id = p.install_id AND h.id = p.hall_id
		WHERE p.install_id = $1
		ORDER BY p.starts_at, p.id`, install)
	if err != nil {
		return nil, fmt.Errorf("leer las funciones: %w", err)
	}
	defer rows.Close()
	var performances []PerformanceView
	for rows.Next() {
		var performance PerformanceView
		if err := rows.Scan(&performance.ID, &performance.ShowID, &performance.ShowTitle, &performance.HallID,
			&performance.HallName, &performance.HallType, &performance.StartsAt, &performance.Status); err != nil {
			return nil, fmt.Errorf("leer las funciones: %w", err)
		}
		performance.Prices, err = s.performancePrices(ctx, install, performance.ID)
		if err != nil {
			return nil, err
		}
		performances = append(performances, performance)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer las funciones: %w", err)
	}
	return performances, nil
}

func (s *Service) performancePrices(ctx context.Context, install, performance uuid.UUID) ([]PriceView, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.zone_number, z.name, p.amount_cents
		FROM prices p
		JOIN zones z ON z.install_id = p.install_id AND z.hall_id = p.hall_id AND z.zone_number = p.zone_number
		WHERE p.install_id = $1 AND p.performance_id = $2
		ORDER BY p.zone_number`, install, performance)
	if err != nil {
		return nil, fmt.Errorf("leer los precios: %w", err)
	}
	defer rows.Close()
	var prices []PriceView
	for rows.Next() {
		var price PriceView
		if err := rows.Scan(&price.ZoneNumber, &price.ZoneName, &price.AmountCents); err != nil {
			return nil, fmt.Errorf("leer los precios: %w", err)
		}
		prices = append(prices, price)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer los precios: %w", err)
	}
	return prices, nil
}

func (s *Service) saveHall(ctx context.Context, install uuid.UUID, input HallInput, id uuid.UUID) (uuid.UUID, error) {
	if !normalizeName(input.Name, 40) {
		return uuid.Nil, ErrInvalidName
	}
	input.Name = strings.TrimSpace(input.Name)
	normalized, rows, seats, err := validateHall(input)
	if err != nil {
		return uuid.Nil, err
	}
	isNew := id == uuid.Nil
	if id == uuid.Nil {
		id, err = uuid.NewRandom()
		if err != nil {
			return uuid.Nil, err
		}
	}
	layout, err := json.Marshal(rows)
	if err != nil {
		return uuid.Nil, err
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if isNew {
			if err := insertHall(ctx, tx, install, id, normalized, layout); err != nil {
				return err
			}
		} else {
			var existingID uuid.UUID
			if err := tx.QueryRow(ctx, `SELECT id FROM halls WHERE install_id = $1 AND id = $2 FOR UPDATE`, install, id).Scan(&existingID); errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			} else if err != nil {
				return err
			}
			if err := ensureHallEditable(ctx, tx, install, id); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				UPDATE halls SET name = $3, type = $4, capacity = $5, layout = $6
				WHERE install_id = $1 AND id = $2`,
				install, id, normalized.Name, normalized.Type, normalized.Capacity, layout); err != nil {
				return fmt.Errorf("guardar la sala: %w", err)
			}
			if _, err := tx.Exec(ctx, `UPDATE seats SET active = false WHERE install_id = $1 AND hall_id = $2`, install, id); err != nil {
				return fmt.Errorf("actualizar las butacas: %w", err)
			}
			if _, err := tx.Exec(ctx, `UPDATE zones SET active = false WHERE install_id = $1 AND hall_id = $2`, install, id); err != nil {
				return fmt.Errorf("actualizar las zonas: %w", err)
			}
		}
		for number, name := range normalized.Zones {
			if _, err := tx.Exec(ctx, `
				INSERT INTO zones (install_id, hall_id, zone_number, name, active)
				VALUES ($1, $2, $3, $4, true)
				ON CONFLICT (install_id, hall_id, zone_number)
				DO UPDATE SET name = excluded.name, active = true`,
				install, id, number, name); err != nil {
				return fmt.Errorf("guardar la zona: %w", err)
			}
		}
		for _, one := range seats {
			seatID, err := uuid.NewRandom()
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO seats (install_id, id, hall_id, row_label, seat_number, position, zone_number)
				VALUES ($1, $2, $3, $4, $5, $6, $7)`,
				install, seatID, id, one.RowLabel, one.Number, one.Position, one.Zone); err != nil {
				return fmt.Errorf("guardar la butaca: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

func validateHall(input HallInput) (HallInput, []HallRow, []seat, error) {
	if input.Type == "general" {
		if input.Capacity < 1 || input.Capacity > 2000 {
			return HallInput{}, nil, nil, ErrInvalidHall
		}
		input.Zones = map[int]string{1: "General"}
		seats := make([]seat, input.Capacity)
		for i := range seats {
			seats[i] = seat{RowLabel: "General", Number: i + 1, Position: i + 1, Zone: 1}
		}
		input.Rows = nil
		return input, []HallRow{}, seats, nil
	}
	if input.Type != "seated" || input.Capacity != 0 || len(input.Zones) == 0 || len(input.Zones) > 9 {
		return HallInput{}, nil, nil, ErrInvalidHall
	}
	seats, err := buildSeats(input.Rows)
	if err != nil {
		return HallInput{}, nil, nil, err
	}
	used := make(map[int]bool, len(input.Zones))
	for _, one := range seats {
		used[one.Zone] = true
	}
	for number, name := range input.Zones {
		if number < 1 || number > 9 || !normalizeName(name, 20) {
			return HallInput{}, nil, nil, ErrInvalidHall
		}
		input.Zones[number] = strings.TrimSpace(name)
	}
	for number := range used {
		if _, ok := input.Zones[number]; !ok {
			return HallInput{}, nil, nil, ErrInvalidHall
		}
	}
	rows := make([]HallRow, len(input.Rows))
	for i, cells := range input.Rows {
		rows[i] = HallRow{Label: rowLabel(i), Cells: cells}
	}
	return input, rows, seats, nil
}

func insertHall(ctx context.Context, tx pgx.Tx, install, id uuid.UUID, input HallInput, layout []byte) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO halls (install_id, id, name, type, capacity, layout)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		install, id, input.Name, input.Type, input.Capacity, layout); err != nil {
		return fmt.Errorf("guardar la sala: %w", err)
	}
	return nil
}

func ensureHallEditable(ctx context.Context, tx pgx.Tx, install, hall uuid.UUID) error {
	var sold bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM tickets t
			JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
			WHERE t.install_id = $1 AND t.hall_id = $2 AND o.status IN ('paid', 'outside')
		)`, install, hall).Scan(&sold); err != nil {
		return fmt.Errorf("revisar las ventas de la sala: %w", err)
	}
	if sold {
		return ErrHallSold
	}
	var busy bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM seat_claims
			WHERE install_id = $1 AND hall_id = $2 AND (until IS NULL OR until > now())
		)`, install, hall).Scan(&busy); err != nil {
		return fmt.Errorf("revisar los apartados de la sala: %w", err)
	}
	if busy {
		return ErrHallBusy
	}
	return nil
}

func (s *Service) duplicateHall(ctx context.Context, install, source uuid.UUID, name string) (uuid.UUID, error) {
	var input HallInput
	var layout []byte
	err := s.db.QueryRow(ctx, `
		SELECT name, type, capacity, layout
		FROM halls
		WHERE install_id = $1 AND id = $2`, install, source).Scan(&input.Name, &input.Type, &input.Capacity, &layout)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrNotFound
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("leer la sala: %w", err)
	}
	var rows []HallRow
	if err := json.Unmarshal(layout, &rows); err != nil {
		return uuid.Nil, fmt.Errorf("leer las filas: %w", err)
	}
	input.Rows = make([]string, len(rows))
	for i, row := range rows {
		input.Rows[i] = row.Cells
	}
	zones, err := s.zones(ctx, install, source, true)
	if err != nil {
		return uuid.Nil, err
	}
	input.Zones = make(map[int]string, len(zones))
	for _, zone := range zones {
		input.Zones[zone.Number] = zone.Name
	}
	input.Name = name
	return s.saveHall(ctx, install, input, uuid.Nil)
}

func (s *Service) addShow(ctx context.Context, install uuid.UUID, input ShowInput) (uuid.UUID, error) {
	if !normalizeName(input.Title, 60) {
		return uuid.Nil, ErrInvalidName
	}
	input.Title = strings.TrimSpace(input.Title)
	id, err := uuid.NewRandom()
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := s.db.Exec(ctx, `INSERT INTO shows (install_id, id, title) VALUES ($1, $2, $3)`, install, id, input.Title); err != nil {
		return uuid.Nil, fmt.Errorf("guardar la obra: %w", err)
	}
	return id, nil
}

func (s *Service) addPerformance(ctx context.Context, install uuid.UUID, input PerformanceInput) (uuid.UUID, error) {
	if input.ShowID == uuid.Nil || input.HallID == uuid.Nil {
		return uuid.Nil, ErrInvalidName
	}
	timeZone, err := s.timeZone(ctx, install)
	if err != nil {
		return uuid.Nil, err
	}
	location, err := time.LoadLocation(timeZone)
	if err != nil {
		return uuid.Nil, fmt.Errorf("cargar la zona horaria: %w", err)
	}
	startsAt, err := time.ParseInLocation("2006-01-02T15:04", input.StartsAt, location)
	if err != nil {
		return uuid.Nil, ErrInvalidName
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return uuid.Nil, err
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var existingHall uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM halls WHERE install_id = $1 AND id = $2 FOR SHARE`, install, input.HallID).Scan(&existingHall); errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		} else if err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM shows WHERE install_id = $1 AND id = $2)`, install, input.ShowID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		rows, err := tx.Query(ctx, `SELECT zone_number FROM zones WHERE install_id = $1 AND hall_id = $2 AND active ORDER BY zone_number`, install, input.HallID)
		if err != nil {
			return fmt.Errorf("leer las zonas: %w", err)
		}
		var zones []int
		for rows.Next() {
			var zone int
			if err := rows.Scan(&zone); err != nil {
				rows.Close()
				return err
			}
			zones = append(zones, zone)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if len(zones) == 0 || len(input.Prices) != len(zones) {
			return ErrInvalidPrice
		}
		for _, zone := range zones {
			price, ok := input.Prices[zone]
			if !ok || validatePrice(price) != nil {
				return ErrInvalidPrice
			}
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO performances (install_id, id, show_id, hall_id, starts_at)
			VALUES ($1, $2, $3, $4, $5)`,
			install, id, input.ShowID, input.HallID, startsAt); err != nil {
			return fmt.Errorf("guardar la función: %w", err)
		}
		for _, zone := range zones {
			if _, err := tx.Exec(ctx, `
				INSERT INTO prices (install_id, performance_id, hall_id, zone_number, amount_cents)
				VALUES ($1, $2, $3, $4, $5)`,
				install, id, input.HallID, zone, input.Prices[zone]); err != nil {
				return fmt.Errorf("guardar el precio: %w", err)
			}
		}
		return nil
	})
	return id, err
}

func (s *Service) performanceSales(ctx context.Context, install, performance uuid.UUID) (PerformanceSales, error) {
	result := PerformanceSales{
		Tickets:    []PerformanceTicketView{},
		NeedsSeat:  []OrderWithoutSeats{},
		ByPoint:    []PointSalesView{},
		ByMember:   []MemberSalesView{},
		ByDiscount: []DiscountSalesView{},
		Refunds:    []RefundView{},
	}
	if err := s.db.QueryRow(ctx, `
		SELECT status FROM performances WHERE install_id = $1 AND id = $2`,
		install, performance).Scan(&result.Status); errors.Is(err, pgx.ErrNoRows) {
		return PerformanceSales{}, ErrNotFound
	} else if err != nil {
		return PerformanceSales{}, fmt.Errorf("leer la función del reporte: %w", err)
	}
	if err := s.db.QueryRow(ctx, `
		SELECT count(t.id)::int,
			count(t.id) FILTER (WHERE o.status = 'paid')::int,
			coalesce(sum(t.price_cents) FILTER (WHERE o.status = 'paid'), 0),
			count(t.id) FILTER (WHERE o.status = 'outside')::int,
			count(t.id) FILTER (WHERE t.checked_in_at IS NOT NULL)::int,
			coalesce((
				SELECT sum(outside_order.paid_amount_cents)
				FROM orders outside_order
				WHERE outside_order.install_id = $1 AND outside_order.performance_id = $2
					AND outside_order.status = 'outside'
			), 0)
		FROM tickets t
		JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
		WHERE t.install_id = $1 AND t.performance_id = $2 AND o.status IN ('paid', 'outside')`,
		install, performance).Scan(&result.SoldCount, &result.PaidCount, &result.PaidTotalCents,
		&result.OutsideCount, &result.AdmittedCount, &result.OutsideTotalCents); err != nil {
		return PerformanceSales{}, fmt.Errorf("contar boletos: %w", err)
	}
	ticketRows, err := s.db.Query(ctx, `
		SELECT o.folio, o.status, coalesce(seat.row_label || seat.seat_number::text, 'Pagó sin butaca'),
			t.price_cents, coalesce(t.discount_name, ''), t.discount_percent
		FROM orders o
		JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
		LEFT JOIN seats seat ON seat.install_id = t.install_id AND seat.hall_id = t.hall_id AND seat.id = t.seat_id
		WHERE o.install_id = $1 AND o.performance_id = $2 AND o.status IN ('paid', 'outside')
		ORDER BY o.created_at, o.folio, t.id`, install, performance)
	if err != nil {
		return PerformanceSales{}, fmt.Errorf("leer los boletos vendidos: %w", err)
	}
	for ticketRows.Next() {
		var ticket PerformanceTicketView
		if err := ticketRows.Scan(&ticket.Folio, &ticket.Status, &ticket.Label, &ticket.PriceCents,
			&ticket.DiscountName, &ticket.DiscountPercent); err != nil {
			ticketRows.Close()
			return PerformanceSales{}, fmt.Errorf("leer los boletos vendidos: %w", err)
		}
		result.Tickets = append(result.Tickets, ticket)
	}
	if err := ticketRows.Err(); err != nil {
		ticketRows.Close()
		return PerformanceSales{}, fmt.Errorf("leer los boletos vendidos: %w", err)
	}
	ticketRows.Close()
	if result.ByPoint, err = s.salesByPoint(ctx, install, performance); err != nil {
		return PerformanceSales{}, err
	}
	if result.ByMember, err = s.salesByMember(ctx, install, performance); err != nil {
		return PerformanceSales{}, err
	}
	if result.ByDiscount, err = s.salesByDiscount(ctx, install, performance); err != nil {
		return PerformanceSales{}, err
	}
	if result.Refunds, err = s.refunds(ctx, install, performance, result.Status); err != nil {
		return PerformanceSales{}, err
	}
	if result.NeedsSeat, err = s.ordersWithoutSeats(ctx, install, performance); err != nil {
		return PerformanceSales{}, err
	}
	return result, nil
}

func contains(values []string, value string) bool {
	for _, one := range values {
		if one == value {
			return true
		}
	}
	return false
}
