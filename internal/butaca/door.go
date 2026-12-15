package butaca

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"modulo/kit/sale"
)

type DoorPerformanceView struct {
	ID        uuid.UUID `json:"id"`
	ShowTitle string    `json:"show_title"`
	HallName  string    `json:"hall_name"`
	StartsAt  time.Time `json:"starts_at"`
	Status    string    `json:"status"`
	Sold      int       `json:"sold"`
	Admitted  int       `json:"admitted"`
}

type DoorTicketView struct {
	Label    string `json:"label"`
	ZoneName string `json:"zone_name"`
	Admitted bool   `json:"admitted"`
	Code     string `json:"code,omitempty"`
}

type DoorCheckReply struct {
	Ticket  *DoorTicketView  `json:"ticket,omitempty"`
	Tickets []DoorTicketView `json:"tickets"`
}

type doorCheckInput struct {
	PerformanceID uuid.UUID `json:"performance_id"`
	Code          string    `json:"code"`
}

type doorCheckError struct {
	status  int
	message string
}

func (e *doorCheckError) Error() string {
	return e.message
}

type doorTicketFacts struct {
	PerformanceID uuid.UUID
	OrderStatus   string
	NeedsSeat     bool
	CheckedInAt   pgtype.Timestamptz
	ShowTitle     string
	StartsAt      time.Time
}

func (s *Service) handleDoorPerformances(w http.ResponseWriter, r *http.Request, team sale.Team) {
	if team.InstallID == uuid.Nil {
		s.replyInputError(w, ErrInvalidSelection)
		return
	}
	performances, err := s.teamDoorPerformances(r.Context(), team.InstallID)
	if err != nil {
		s.fail(w, "load door performances", err)
		return
	}
	sale.Reply(w, http.StatusOK, map[string]any{"performances": performances})
}

func (s *Service) handleDoorCheck(w http.ResponseWriter, r *http.Request, team sale.Team) {
	if team.InstallID == uuid.Nil || team.Member.ID == "" || team.Point.ID == uuid.Nil {
		s.replyInputError(w, ErrInvalidSelection)
		return
	}
	var input doorCheckInput
	if !sale.ReadJSON(w, r, &input) {
		return
	}
	reply, err := s.checkDoorTicket(r.Context(), team, input.PerformanceID, input.Code)
	if err != nil {
		var inputError *doorCheckError
		if errors.As(err, &inputError) {
			sale.ReplyError(w, inputError.status, inputError.message)
			return
		}
		s.fail(w, "record door admission", err)
		return
	}
	sale.Reply(w, http.StatusOK, reply)
}

func (s *Service) teamDoorPerformances(ctx context.Context, install uuid.UUID) ([]DoorPerformanceView, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.id, sh.title, h.name, p.starts_at, p.status,
			count(t.id) FILTER (WHERE o.status IN ('paid', 'outside'))::int,
			count(t.id) FILTER (WHERE t.checked_in_at IS NOT NULL AND o.status IN ('paid', 'outside'))::int
		FROM performances p
		JOIN shows sh ON sh.install_id = p.install_id AND sh.id = p.show_id
		JOIN halls h ON h.install_id = p.install_id AND h.id = p.hall_id
		LEFT JOIN tickets t ON t.install_id = p.install_id AND t.performance_id = p.id
		LEFT JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
		WHERE p.install_id = $1
			AND p.starts_at BETWEEN now() - interval '6 hours' AND now() + interval '12 hours'
			AND p.status IN ('on_sale', 'cancelled')
		GROUP BY p.id, sh.title, h.name, p.starts_at, p.status
		ORDER BY p.starts_at, sh.title`, install)
	if err != nil {
		return nil, fmt.Errorf("query door performances: %w", err)
	}
	defer rows.Close()
	performances := make([]DoorPerformanceView, 0)
	for rows.Next() {
		var view DoorPerformanceView
		if err := rows.Scan(&view.ID, &view.ShowTitle, &view.HallName, &view.StartsAt, &view.Status,
			&view.Sold, &view.Admitted); err != nil {
			return nil, fmt.Errorf("scan door performances: %w", err)
		}
		performances = append(performances, view)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read door performances: %w", err)
	}
	return performances, nil
}

func (s *Service) checkDoorTicket(
	ctx context.Context,
	team sale.Team,
	performanceID uuid.UUID,
	rawCode string,
) (reply DoorCheckReply, err error) {
	code := normalizeDoorCode(rawCode)
	if team.InstallID == uuid.Nil || team.Member.ID == "" || team.Point.ID == uuid.Nil ||
		performanceID == uuid.Nil {
		return DoorCheckReply{}, &doorCheckError{status: http.StatusBadRequest, message: "Elige una función."}
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := checkDoorPerformance(ctx, tx, team.InstallID, performanceID); err != nil {
			return err
		}
		if validDoorFolio(code) {
			tickets, err := doorFolioTickets(ctx, tx, team.InstallID, performanceID, code)
			if err != nil {
				return err
			}
			reply.Tickets = tickets
			return nil
		}
		if len(code) != 26 {
			return &doorCheckError{status: http.StatusNotFound, message: "No encontramos ese boleto."}
		}

		var ticketID uuid.UUID
		err := tx.QueryRow(ctx, `
			UPDATE tickets t
			SET checked_in_at = now(), checked_in_by = $3, checked_in_point = $4
			WHERE t.install_id = $1 AND t.performance_id = $2 AND t.code = $5
				AND t.checked_in_at IS NULL
				AND EXISTS (
					SELECT 1 FROM orders o
					WHERE o.install_id = t.install_id AND o.id = t.order_id
						AND o.status IN ('paid', 'outside') AND NOT o.needs_seat
				)
				AND EXISTS (
					SELECT 1 FROM performances p
					WHERE p.install_id = t.install_id AND p.id = t.performance_id
						AND p.status = 'on_sale'
						AND p.starts_at BETWEEN now() - interval '6 hours' AND now() + interval '12 hours'
				)
			RETURNING t.id`,
			team.InstallID, performanceID, team.Member.ID, team.Point.ID, code).Scan(&ticketID)
		if err == nil {
			ticket, err := doorTicketByID(ctx, tx, team.InstallID, ticketID)
			if err != nil {
				return err
			}
			reply.Ticket = &ticket
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("mark ticket as admitted: %w", err)
		}
		if err := checkDoorPerformance(ctx, tx, team.InstallID, performanceID); err != nil {
			return err
		}
		return explainDoorCheckFailure(ctx, tx, team.InstallID, performanceID, code)
	})
	if err != nil {
		return DoorCheckReply{}, err
	}
	return reply, nil
}

func checkDoorPerformance(ctx context.Context, tx pgx.Tx, install, performanceID uuid.UUID) error {
	var status string
	err := tx.QueryRow(ctx, `
		SELECT status
		FROM performances
		WHERE install_id = $1 AND id = $2
			AND starts_at BETWEEN now() - interval '6 hours' AND now() + interval '12 hours'`,
		install, performanceID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return &doorCheckError{status: http.StatusNotFound, message: "No encontramos esa función."}
	}
	if err != nil {
		return fmt.Errorf("find door performance: %w", err)
	}
	if status == "cancelled" {
		return &doorCheckError{status: http.StatusConflict, message: "Esta función se canceló."}
	}
	if status != "on_sale" {
		return &doorCheckError{status: http.StatusNotFound, message: "No encontramos esa función."}
	}
	return nil
}

func doorFolioTickets(
	ctx context.Context,
	tx pgx.Tx,
	install, performanceID uuid.UUID,
	folio string,
) ([]DoorTicketView, error) {
	var orderID, orderPerformanceID uuid.UUID
	var showTitle string
	var startsAt time.Time
	err := tx.QueryRow(ctx, `
		SELECT o.id, o.performance_id, sh.title, p.starts_at
		FROM orders o
		JOIN performances p ON p.install_id = o.install_id AND p.id = o.performance_id
		JOIN shows sh ON sh.install_id = p.install_id AND sh.id = p.show_id
		WHERE o.install_id = $1 AND o.folio = $2`,
		install, folio).Scan(&orderID, &orderPerformanceID, &showTitle, &startsAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, &doorCheckError{status: http.StatusNotFound, message: "No encontramos ese boleto."}
	}
	if err != nil {
		return nil, fmt.Errorf("find door folio: %w", err)
	}
	if orderPerformanceID != performanceID {
		message, err := doorOtherPerformanceMessage(ctx, tx, install, showTitle, startsAt)
		if err != nil {
			return nil, err
		}
		return nil, &doorCheckError{status: http.StatusConflict, message: message}
	}
	rows, err := tx.Query(ctx, `
		SELECT CASE
				WHEN seat.id IS NOT NULL THEN seat.row_label || seat.seat_number::text
				WHEN o.needs_seat THEN 'Pagó sin butaca'
				ELSE 'Cupo general'
			END,
			zone.name, t.checked_in_at IS NOT NULL, t.code
		FROM tickets t
		JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
		LEFT JOIN seats seat ON seat.install_id = t.install_id AND seat.hall_id = t.hall_id AND seat.id = t.seat_id
		JOIN zones zone ON zone.install_id = t.install_id AND zone.hall_id = t.hall_id AND zone.zone_number = t.zone_number
		WHERE t.install_id = $1 AND t.order_id = $2 AND t.performance_id = $3
		ORDER BY seat.row_label NULLS LAST, seat.seat_number NULLS LAST, t.id`,
		install, orderID, performanceID)
	if err != nil {
		return nil, fmt.Errorf("read folio tickets: %w", err)
	}
	defer rows.Close()
	tickets := make([]DoorTicketView, 0)
	for rows.Next() {
		var ticket DoorTicketView
		if err := rows.Scan(&ticket.Label, &ticket.ZoneName, &ticket.Admitted, &ticket.Code); err != nil {
			return nil, fmt.Errorf("scan folio tickets: %w", err)
		}
		tickets = append(tickets, ticket)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read folio tickets: %w", err)
	}
	return tickets, nil
}

func explainDoorCheckFailure(
	ctx context.Context,
	tx pgx.Tx,
	install, performanceID uuid.UUID,
	code string,
) error {
	var facts doorTicketFacts
	err := tx.QueryRow(ctx, `
		SELECT t.performance_id, o.status, o.needs_seat, t.checked_in_at, sh.title, p.starts_at
		FROM tickets t
		JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
		JOIN performances p ON p.install_id = t.install_id AND p.id = t.performance_id
		JOIN shows sh ON sh.install_id = p.install_id AND sh.id = p.show_id
		WHERE t.install_id = $1 AND t.code = $2`,
		install, code).Scan(&facts.PerformanceID, &facts.OrderStatus, &facts.NeedsSeat,
		&facts.CheckedInAt, &facts.ShowTitle, &facts.StartsAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return &doorCheckError{status: http.StatusNotFound, message: "No encontramos ese boleto."}
	}
	if err != nil {
		return fmt.Errorf("find ticket state: %w", err)
	}
	if facts.PerformanceID != performanceID {
		message, err := doorOtherPerformanceMessage(ctx, tx, install, facts.ShowTitle, facts.StartsAt)
		if err != nil {
			return err
		}
		return &doorCheckError{status: http.StatusConflict, message: message}
	}
	if facts.OrderStatus != "paid" && facts.OrderStatus != "outside" {
		return &doorCheckError{status: http.StatusConflict, message: "Este boleto no está pagado."}
	}
	if facts.NeedsSeat {
		return &doorCheckError{
			status: http.StatusConflict, message: "Este boleto pagó sin butaca. Que el dueño lo reubique.",
		}
	}
	if facts.CheckedInAt.Valid {
		location, err := doorBusinessLocation(ctx, tx, install)
		if err != nil {
			return err
		}
		return &doorCheckError{
			status:  http.StatusConflict,
			message: fmt.Sprintf("Ya entró a las %s", facts.CheckedInAt.Time.In(location).Format("15:04")),
		}
	}
	return errors.New("admission update did not change the ticket")
}

func doorOtherPerformanceMessage(
	ctx context.Context,
	tx pgx.Tx,
	install uuid.UUID,
	showTitle string,
	startsAt time.Time,
) (string, error) {
	location, err := doorBusinessLocation(ctx, tx, install)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Este boleto es para %s, %s.",
		showTitle, startsAt.In(location).Format("2/1/2006 15:04")), nil
}

func doorBusinessLocation(ctx context.Context, tx pgx.Tx, install uuid.UUID) (*time.Location, error) {
	var timeZone string
	err := tx.QueryRow(ctx, `SELECT time_zone FROM settings WHERE install_id = $1`, install).Scan(&timeZone)
	if errors.Is(err, pgx.ErrNoRows) {
		timeZone = defaultTimeZone
	} else if err != nil {
		return nil, fmt.Errorf("read business time zone: %w", err)
	}
	location, err := time.LoadLocation(timeZone)
	if err != nil {
		return nil, fmt.Errorf("load business time zone: %w", err)
	}
	return location, nil
}

func doorTicketByID(ctx context.Context, tx pgx.Tx, install, ticketID uuid.UUID) (DoorTicketView, error) {
	var ticket DoorTicketView
	err := tx.QueryRow(ctx, `
		SELECT CASE
				WHEN seat.id IS NOT NULL THEN seat.row_label || seat.seat_number::text
				WHEN o.needs_seat THEN 'Pagó sin butaca'
				ELSE 'Cupo general'
			END,
			zone.name, t.checked_in_at IS NOT NULL
		FROM tickets t
		JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
		LEFT JOIN seats seat ON seat.install_id = t.install_id AND seat.hall_id = t.hall_id AND seat.id = t.seat_id
		JOIN zones zone ON zone.install_id = t.install_id AND zone.hall_id = t.hall_id AND zone.zone_number = t.zone_number
		WHERE t.install_id = $1 AND t.id = $2`,
		install, ticketID).Scan(&ticket.Label, &ticket.ZoneName, &ticket.Admitted)
	if err != nil {
		return DoorTicketView{}, fmt.Errorf("read ticket data: %w", err)
	}
	return ticket, nil
}

func normalizeDoorCode(code string) string {
	code = strings.Map(func(character rune) rune {
		if unicode.IsSpace(character) {
			return -1
		}
		return character
	}, code)
	return strings.ToUpper(code)
}

func validDoorFolio(code string) bool {
	if len(code) != 6 {
		return false
	}
	for _, character := range code {
		if !strings.ContainsRune(folioAlphabet, character) {
			return false
		}
	}
	return true
}
