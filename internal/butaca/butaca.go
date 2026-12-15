package butaca

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"modulo/kit/sale"
)

const (
	minPriceCents   int64 = 100
	maxPriceCents   int64 = 5_000_000
	maxOrderCents   int64 = 5_000_000
	maxTickets            = 10
	defaultTimeZone       = "America/Mexico_City"
	folioAlphabet         = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
)

var (
	ErrInvalidHall           = errors.New("la sala no es válida")
	ErrInvalidName           = errors.New("el nombre no es válido")
	ErrInvalidSelection      = errors.New("Revisa lo que elegiste.")
	ErrInvalidPrice          = errors.New("el precio debe ser de $1.00 a $50,000.00")
	ErrInvalidDiscount       = errors.New("revisa el nombre y el porcentaje del descuento.")
	ErrTeamQuoteChanged      = errors.New("El precio cambió. Revisa el total.")
	ErrTotalTooHigh          = errors.New("el total supera $50,000.00")
	ErrTooManyTickets        = errors.New("puedes elegir hasta 10 boletos")
	ErrTooManyTeamTickets    = errors.New("puedes elegir hasta 50 boletos")
	ErrSeatUnavailable       = errors.New("Alguien ganó esa butaca")
	ErrPerformanceClosed     = errors.New("Esta función ya no está a la venta.")
	ErrHallSold              = errors.New("Esta sala ya tiene boletos vendidos. Duplica la sala para cambiarla.")
	ErrHallBusy              = errors.New("Hay un apartado vigente en esta sala. Intenta más tarde.")
	ErrNotFound              = errors.New("No encontramos esa función o sala.")
	ErrInvalidTimeZone       = errors.New("Elige una zona horaria de México.")
	ErrSeatOccupied          = errors.New("Esa butaca ya está ocupada.")
	ErrTicketNotReassignable = errors.New("Ese boleto ya tiene butaca o no necesita reubicación.")
	ErrRefundUnavailable     = errors.New("Este pedido no está pendiente de devolución.")
)

type Service struct {
	db      *pgxpool.Pool
	sale    *sale.Client
	origins sale.Origins
	log     *slog.Logger
}

func New(db *pgxpool.Pool, client *sale.Client, origins sale.Origins, log *slog.Logger) *Service {
	return &Service{db: db, sale: client, origins: origins, log: log}
}

type seat struct {
	ID       uuid.UUID
	RowLabel string
	Number   int
	Position int
	Zone     int
}

func buildSeats(rows []string) ([]seat, error) {
	if len(rows) == 0 || len(rows) > 30 {
		return nil, ErrInvalidHall
	}
	var seats []seat
	for rowIndex, cells := range rows {
		if len(cells) == 0 || len(cells) > 40 {
			return nil, ErrInvalidHall
		}
		label := rowLabel(rowIndex)
		number := 0
		for position, cell := range []byte(cells) {
			if cell == '.' {
				continue
			}
			if cell < '1' || cell > '9' {
				return nil, ErrInvalidHall
			}
			number++
			seats = append(seats, seat{RowLabel: label, Number: number, Position: position + 1, Zone: int(cell - '0')})
		}
	}
	if len(seats) == 0 || len(seats) > 1000 {
		return nil, ErrInvalidHall
	}
	return seats, nil
}

func rowLabel(index int) string {
	var label []byte
	for number := index + 1; number > 0; number = (number - 1) / 26 {
		label = append([]byte{byte('A' + (number-1)%26)}, label...)
	}
	return string(label)
}

func validatePrice(price int64) error {
	if price < minPriceCents || price > maxPriceCents {
		return ErrInvalidPrice
	}
	return nil
}

func validateFinalPrice(price int64) error {
	if price < 1 || price > maxPriceCents {
		return ErrInvalidPrice
	}
	return nil
}

func totalCents(prices []int64) (int64, error) {
	var total int64
	for _, price := range prices {
		if err := validateFinalPrice(price); err != nil {
			return 0, err
		}
		if total > maxOrderCents-price {
			return 0, ErrTotalTooHigh
		}
		total += price
	}
	return total, nil
}

func makeConcept(folio, title string) string {
	prefix := "Boletos " + folio + " · "
	runes := []rune(prefix)
	runes = append(runes, []rune(title)...)
	if len(runes) > 40 {
		runes = runes[:40]
	}
	return string(runes)
}

type PurchaseInput struct {
	PerformanceID uuid.UUID   `json:"performance_id"`
	SeatIDs       []uuid.UUID `json:"seat_ids"`
	Quantity      int         `json:"quantity"`
}

type PurchaseReply struct {
	OrderID    uuid.UUID `json:"order_id"`
	OrderToken string    `json:"order_token"`
	ProposalID string    `json:"proposal_id"`
}

type reservedOrder struct {
	id    uuid.UUID
	folio string
	title string
	total int64
	token string
}

func (s *Service) Propose(ctx context.Context, customer sale.Customer, pass string, input PurchaseInput) (PurchaseReply, error) {
	if customer.InstallID == uuid.Nil || input.PerformanceID == uuid.Nil {
		return PurchaseReply{}, ErrInvalidSelection
	}
	order, err := s.reserve(ctx, customer, input)
	if err != nil {
		return PurchaseReply{}, err
	}
	proposalID, err := s.sale.ProposeFrom(ctx, sale.CustomerScreen, sale.Proposal{
		SessionToken: pass,
		InstallID:    customer.InstallID,
		AmountCents:  order.total,
		Concept:      makeConcept(order.folio, order.title),
		Metadata:     map[string]string{"order_id": order.id.String()},
	})
	if err != nil {
		var rejected *sale.RejectedError
		if errors.As(err, &rejected) || errors.Is(err, sale.ErrWrongScreen) {
			s.release(ctx, customer.InstallID, order.id)
		}
		return PurchaseReply{}, err
	}
	if err := s.saveProposalID(ctx, customer.InstallID, order.id, proposalID); err != nil {
		s.log.Error("guardar la propuesta", "error", err)
	}
	return PurchaseReply{OrderID: order.id, OrderToken: order.token, ProposalID: proposalID}, nil
}

func (s *Service) saveProposalID(ctx context.Context, install, order uuid.UUID, proposalID string) error {
	if _, err := s.db.Exec(ctx,
		`UPDATE orders SET proposal_id = $3 WHERE install_id = $1 AND id = $2 AND status = 'held'`,
		install, order, proposalID); err != nil {
		return fmt.Errorf("guardar la propuesta: %w", err)
	}
	return nil
}

func (s *Service) reserve(ctx context.Context, customer sale.Customer, input PurchaseInput) (reserved reservedOrder, err error) {
	return s.reserveOrder(ctx, reservationRequest{
		installID: customer.InstallID, pointID: customer.Point.ID, performanceID: input.PerformanceID,
		seatIDs: input.SeatIDs, quantity: input.Quantity, maxTickets: maxTickets, channel: "customer",
	})
}

func chooseSeats(ctx context.Context, tx pgx.Tx, install, performance, hall uuid.UUID, hallType string, input PurchaseInput) ([]seat, error) {
	if hallType == "general" {
		if input.Quantity < 1 || len(input.SeatIDs) != 0 {
			return nil, ErrInvalidSelection
		}
		rows, err := tx.Query(ctx, `
			SELECT s.id, s.row_label, s.seat_number, s.position, s.zone_number
			FROM seats s
			WHERE s.install_id = $1 AND s.hall_id = $2 AND s.active
				AND EXISTS (
					SELECT 1 FROM prices p
					WHERE p.install_id = s.install_id AND p.performance_id = $3 AND p.zone_number = s.zone_number
				)
				AND NOT EXISTS (
					SELECT 1 FROM seat_claims c
					WHERE c.install_id = s.install_id AND c.performance_id = $3 AND c.seat_id = s.id
						AND (c.until IS NULL OR c.until > now())
				)
			ORDER BY s.seat_number
			LIMIT $4
			FOR UPDATE OF s SKIP LOCKED`,
			install, hall, performance, input.Quantity)
		if err != nil {
			return nil, fmt.Errorf("buscar lugares libres: %w", err)
		}
		defer rows.Close()
		selected, err := scanSeats(rows)
		if err != nil {
			return nil, err
		}
		if len(selected) != input.Quantity {
			return nil, ErrSeatUnavailable
		}
		return selected, nil
	}
	if hallType != "seated" || len(input.SeatIDs) == 0 || input.Quantity != 0 {
		return nil, ErrInvalidSelection
	}
	rows, err := tx.Query(ctx, `
		SELECT id, row_label, seat_number, position, zone_number
		FROM seats
		WHERE install_id = $1 AND hall_id = $2 AND active AND id = ANY($3)
		ORDER BY row_label, position
		FOR UPDATE`,
		install, hall, input.SeatIDs)
	if err != nil {
		return nil, fmt.Errorf("buscar butacas: %w", err)
	}
	defer rows.Close()
	selected, err := scanSeats(rows)
	if err != nil {
		return nil, err
	}
	if len(selected) != len(input.SeatIDs) {
		return nil, ErrInvalidSelection
	}
	return selected, nil
}

func scanSeats(rows pgx.Rows) ([]seat, error) {
	var seats []seat
	for rows.Next() {
		var selected seat
		if err := rows.Scan(&selected.ID, &selected.RowLabel, &selected.Number, &selected.Position, &selected.Zone); err != nil {
			return nil, fmt.Errorf("leer las butacas: %w", err)
		}
		seats = append(seats, selected)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer las butacas: %w", err)
	}
	return seats, nil
}

func readPrices(ctx context.Context, tx pgx.Tx, install, performance uuid.UUID) (map[int]int64, error) {
	rows, err := tx.Query(ctx, `SELECT zone_number, amount_cents FROM prices WHERE install_id = $1 AND performance_id = $2`,
		install, performance)
	if err != nil {
		return nil, fmt.Errorf("leer los precios: %w", err)
	}
	defer rows.Close()
	prices := make(map[int]int64)
	for rows.Next() {
		var zone int
		var price int64
		if err := rows.Scan(&zone, &price); err != nil {
			return nil, fmt.Errorf("leer los precios: %w", err)
		}
		prices[zone] = price
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer los precios: %w", err)
	}
	return prices, nil
}

func seatIDs(seats []seat) []uuid.UUID {
	ids := make([]uuid.UUID, len(seats))
	for i, one := range seats {
		ids[i] = one.ID
	}
	return ids
}

func (s *Service) release(ctx context.Context, install, order uuid.UUID) error {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `SELECT status FROM orders WHERE install_id = $1 AND id = $2 FOR UPDATE`,
			install, order).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if status != "held" {
			return nil
		}
		if _, err := tx.Exec(ctx, `DELETE FROM seat_claims WHERE install_id = $1 AND order_id = $2 AND until IS NOT NULL`, install, order); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM tickets WHERE install_id = $1 AND order_id = $2`, install, order); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM orders WHERE install_id = $1 AND id = $2 AND status = 'held'`, install, order)
		return err
	})
	if err != nil {
		s.log.Error("liberar un apartado", "error", err)
		return fmt.Errorf("liberar un apartado: %w", err)
	}
	return nil
}

func newOrderToken() (string, [32]byte, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", [32]byte{}, err
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), sha256.Sum256(raw[:]), nil
}

func newTicketCode() (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw), nil
}

func newFolio() (string, error) {
	out := make([]byte, 6)
	for i := range out {
		for {
			var sample [1]byte
			if _, err := rand.Read(sample[:]); err != nil {
				return "", err
			}
			if int(sample[0]) >= len(folioAlphabet)*8 {
				continue
			}
			out[i] = folioAlphabet[int(sample[0])%len(folioAlphabet)]
			break
		}
	}
	return string(out), nil
}

func makeTokenHash(token string) ([32]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) != 32 {
		return [32]byte{}, errors.New("el token no es válido")
	}
	return sha256.Sum256(raw), nil
}

func MarkPaid(ctx context.Context, tx pgx.Tx, paid sale.Payment) error {
	return markPayment(ctx, tx, paid, "paid")
}

func MarkClosedOutside(ctx context.Context, tx pgx.Tx, payment sale.Payment) error {
	return markPayment(ctx, tx, payment, "outside")
}

func markPayment(ctx context.Context, tx pgx.Tx, paid sale.Payment, targetStatus string) error {
	orderID, err := uuid.Parse(paid.Metadata["order_id"])
	if err != nil || paid.InstallID == uuid.Nil || paid.PaymentID == uuid.Nil || paid.AmountCents < 1 || paid.PaidAt.IsZero() {
		return nil
	}
	var currentStatus string
	var performanceID, hallID uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT status, performance_id, hall_id
		FROM orders
		WHERE install_id = $1 AND id = $2
		FOR UPDATE`,
		paid.InstallID, orderID).Scan(&currentStatus, &performanceID, &hallID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("buscar el pedido pagado: %w", err)
	}
	if currentStatus != "held" {
		return nil
	}
	if err := tx.QueryRow(ctx, `SELECT id FROM halls WHERE install_id = $1 AND id = $2 FOR SHARE`,
		paid.InstallID, hallID).Scan(&hallID); err != nil {
		return fmt.Errorf("bloquear la sala pagada: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM seat_claims
		WHERE install_id = $1 AND performance_id = $2 AND until IS NOT NULL AND until <= now()`,
		paid.InstallID, performanceID); err != nil {
		return fmt.Errorf("liberar apartados vencidos: %w", err)
	}
	rows, err := tx.Query(ctx, `
		SELECT id, seat_id
		FROM tickets
		WHERE install_id = $1 AND order_id = $2 AND seat_id IS NOT NULL
		FOR UPDATE`,
		paid.InstallID, orderID)
	if err != nil {
		return fmt.Errorf("leer los boletos: %w", err)
	}
	var ticketIDs, seats []uuid.UUID
	for rows.Next() {
		var ticketID, seatID uuid.UUID
		if err := rows.Scan(&ticketID, &seatID); err != nil {
			rows.Close()
			return fmt.Errorf("leer los boletos: %w", err)
		}
		ticketIDs = append(ticketIDs, ticketID)
		seats = append(seats, seatID)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("leer los boletos: %w", err)
	}
	rows.Close()
	needsSeat := false
	for i, seatID := range seats {
		var active bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM seats
				WHERE install_id = $1 AND hall_id = $2 AND id = $3 AND active
			)`,
			paid.InstallID, hallID, seatID).Scan(&active); err != nil {
			return fmt.Errorf("revisar la butaca: %w", err)
		}
		if !active {
			needsSeat = true
			if _, err := tx.Exec(ctx, `UPDATE tickets SET seat_id = NULL WHERE install_id = $1 AND id = $2`,
				paid.InstallID, ticketIDs[i]); err != nil {
				return fmt.Errorf("liberar el boleto: %w", err)
			}
			continue
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO seat_claims (install_id, performance_id, hall_id, seat_id, order_id, until)
			VALUES ($1, $2, $3, $4, $5, NULL)
			ON CONFLICT (performance_id, seat_id) DO UPDATE SET until = NULL
			WHERE seat_claims.install_id = $1 AND seat_claims.order_id = $5`,
			paid.InstallID, performanceID, hallID, seatID, orderID)
		if err != nil {
			return fmt.Errorf("conservar la butaca: %w", err)
		}
		if tag.RowsAffected() == 0 {
			needsSeat = true
			if _, err := tx.Exec(ctx, `UPDATE tickets SET seat_id = NULL WHERE install_id = $1 AND id = $2`,
				paid.InstallID, ticketIDs[i]); err != nil {
				return fmt.Errorf("liberar el boleto: %w", err)
			}
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE orders
		SET status = $3, needs_seat = $4, paid_amount_cents = $5, payment_id = $6, paid_at = $7
		WHERE install_id = $1 AND id = $2 AND status = 'held'`,
		paid.InstallID, orderID, targetStatus, needsSeat, paid.AmountCents, paid.PaymentID, paid.PaidAt); err != nil {
		return fmt.Errorf("anotar el pago: %w", err)
	}
	if paid.Point != nil {
		if err := savePoint(ctx, tx, paid.InstallID, *paid.Point, paid.PaidAt); err != nil {
			return err
		}
	}
	return nil
}

func savePoint(ctx context.Context, tx pgx.Tx, install uuid.UUID, point sale.Point, seen time.Time) error {
	if point.ID == uuid.Nil {
		return nil
	}
	if seen.IsZero() {
		seen = time.Now()
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO points (install_id, point_id, name, last_seen)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (install_id, point_id) DO UPDATE
		SET name = CASE WHEN excluded.last_seen >= points.last_seen THEN excluded.name ELSE points.name END,
			last_seen = greatest(points.last_seen, excluded.last_seen)`,
		install, point.ID, point.Name, seen); err != nil {
		return fmt.Errorf("guardar el QR: %w", err)
	}
	return nil
}

func normalizeName(value string, limit int) bool {
	trimmed := strings.TrimSpace(value)
	return utf8.RuneCountInString(trimmed) > 0 && utf8.RuneCountInString(trimmed) <= limit
}
