package butaca

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type PointSalesView struct {
	Name         string `json:"name"`
	Tickets      int    `json:"tickets"`
	SaleCents    int64  `json:"sale_cents"`
	OutsideCents int64  `json:"outside_cents"`
}

type MemberSalesView struct {
	Name        string `json:"name"`
	SoldTickets int    `json:"sold_tickets"`
	SoldCents   int64  `json:"sold_cents"`
	Admitted    int    `json:"admitted"`
}

type DiscountSalesView struct {
	Name    string `json:"name"`
	Percent int    `json:"percent"`
	Tickets int    `json:"tickets"`
}

type RefundView struct {
	OrderID         uuid.UUID  `json:"order_id"`
	Folio           string     `json:"folio"`
	PaidAmountCents int64      `json:"paid_amount_cents"`
	Method          string     `json:"method"`
	PointName       string     `json:"point_name"`
	PaidAt          time.Time  `json:"paid_at"`
	RefundedAt      *time.Time `json:"refunded_at"`
}

type NeedsSeatTicketView struct {
	TicketID uuid.UUID `json:"ticket_id"`
	ZoneName string    `json:"zone_name"`
}

func (s *Service) salesByPoint(ctx context.Context, install, performance uuid.UUID) ([]PointSalesView, error) {
	rows, err := s.db.Query(ctx, `
		WITH order_totals AS (
			SELECT o.id, o.point_id, o.status, o.paid_amount_cents,
				count(t.id)::int AS tickets,
				coalesce(sum(t.price_cents) FILTER (WHERE o.status = 'paid'), 0) AS sale_cents
			FROM orders o
			JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
			WHERE o.install_id = $1 AND o.performance_id = $2 AND o.status IN ('paid', 'outside')
			GROUP BY o.install_id, o.id, o.point_id, o.status, o.paid_amount_cents
		)
		SELECT coalesce(p.name, 'Sin QR'), sum(order_totals.tickets)::int,
			sum(order_totals.sale_cents),
			sum(CASE WHEN order_totals.status = 'outside' THEN order_totals.paid_amount_cents ELSE 0 END)
		FROM order_totals
		LEFT JOIN points p ON p.install_id = $1 AND p.point_id = order_totals.point_id
		GROUP BY order_totals.point_id, p.name
		ORDER BY p.name NULLS LAST, order_totals.point_id`, install, performance)
	if err != nil {
		return nil, fmt.Errorf("leer ventas por QR: %w", err)
	}
	defer rows.Close()
	sales := make([]PointSalesView, 0)
	for rows.Next() {
		var sale PointSalesView
		if err := rows.Scan(&sale.Name, &sale.Tickets, &sale.SaleCents, &sale.OutsideCents); err != nil {
			return nil, fmt.Errorf("leer ventas por QR: %w", err)
		}
		sales = append(sales, sale)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer ventas por QR: %w", err)
	}
	return sales, nil
}

func (s *Service) salesByMember(ctx context.Context, install, performance uuid.UUID) ([]MemberSalesView, error) {
	rows, err := s.db.Query(ctx, `
		WITH order_totals AS (
			SELECT o.id, o.member_id, o.status, o.paid_amount_cents,
				count(t.id)::int AS tickets,
				coalesce(sum(t.price_cents) FILTER (WHERE o.status = 'paid'), 0) AS sale_cents
			FROM orders o
			JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
			WHERE o.install_id = $1 AND o.performance_id = $2 AND o.channel = 'team'
				AND o.member_id IS NOT NULL AND o.status IN ('paid', 'outside')
			GROUP BY o.install_id, o.id, o.member_id, o.status, o.paid_amount_cents
		), sales AS (
			SELECT member_id, sum(tickets)::int AS sold_tickets,
				sum(sale_cents + CASE WHEN status = 'outside' THEN paid_amount_cents ELSE 0 END) AS sold_cents
			FROM order_totals
			GROUP BY member_id
		), admissions AS (
			SELECT t.checked_in_by AS member_id, count(*)::int AS admitted
			FROM tickets t
			JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
			WHERE t.install_id = $1 AND t.performance_id = $2
				AND o.status IN ('paid', 'outside') AND t.checked_in_at IS NOT NULL
				AND t.checked_in_by IS NOT NULL
			GROUP BY t.checked_in_by
		), member_ids AS (
			SELECT member_id FROM sales
			UNION
			SELECT member_id FROM admissions
		)
		SELECT coalesce(nullif(tm.name, ''), 'Sin nombre'),
			coalesce(sales.sold_tickets, 0), coalesce(sales.sold_cents, 0),
			coalesce(admissions.admitted, 0)
		FROM member_ids
		LEFT JOIN team_members tm ON tm.install_id = $1 AND tm.member_id = member_ids.member_id
		LEFT JOIN sales ON sales.member_id = member_ids.member_id
		LEFT JOIN admissions ON admissions.member_id = member_ids.member_id
		ORDER BY coalesce(nullif(tm.name, ''), 'Sin nombre')`, install, performance)
	if err != nil {
		return nil, fmt.Errorf("leer ventas por integrante: %w", err)
	}
	defer rows.Close()
	sales := make([]MemberSalesView, 0)
	for rows.Next() {
		var sale MemberSalesView
		if err := rows.Scan(&sale.Name, &sale.SoldTickets, &sale.SoldCents, &sale.Admitted); err != nil {
			return nil, fmt.Errorf("leer ventas por integrante: %w", err)
		}
		sales = append(sales, sale)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer ventas por integrante: %w", err)
	}
	return sales, nil
}

func (s *Service) salesByDiscount(ctx context.Context, install, performance uuid.UUID) ([]DiscountSalesView, error) {
	rows, err := s.db.Query(ctx, `
		SELECT t.discount_name, t.discount_percent, count(*)::int
		FROM tickets t
		JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
		WHERE t.install_id = $1 AND t.performance_id = $2
			AND o.status IN ('paid', 'outside') AND t.discount_name IS NOT NULL
			AND t.discount_percent IS NOT NULL
		GROUP BY t.discount_name, t.discount_percent
		ORDER BY t.discount_name, t.discount_percent`, install, performance)
	if err != nil {
		return nil, fmt.Errorf("leer ventas por descuento: %w", err)
	}
	defer rows.Close()
	sales := make([]DiscountSalesView, 0)
	for rows.Next() {
		var sale DiscountSalesView
		if err := rows.Scan(&sale.Name, &sale.Percent, &sale.Tickets); err != nil {
			return nil, fmt.Errorf("leer ventas por descuento: %w", err)
		}
		sales = append(sales, sale)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer ventas por descuento: %w", err)
	}
	return sales, nil
}

func (s *Service) refunds(ctx context.Context, install, performance uuid.UUID, status string) ([]RefundView, error) {
	rows, err := s.db.Query(ctx, `
		SELECT o.id, o.folio, o.paid_amount_cents,
			CASE WHEN o.status = 'outside' THEN 'outside' ELSE 'sale' END,
			coalesce(points.name, 'Sin QR'), o.paid_at, o.refunded_at
		FROM orders o
		JOIN performances p ON p.install_id = o.install_id AND p.id = o.performance_id
		LEFT JOIN points ON points.install_id = o.install_id AND points.point_id = o.point_id
		WHERE o.install_id = $1 AND o.performance_id = $2 AND o.status IN ('paid', 'outside')
			AND ($3 = 'cancelled' OR o.refund_requested)
		ORDER BY o.paid_at, o.id`, install, performance, status)
	if err != nil {
		return nil, fmt.Errorf("leer devoluciones: %w", err)
	}
	defer rows.Close()
	refunds := make([]RefundView, 0)
	for rows.Next() {
		var refund RefundView
		var paidAt, refundedAt pgtype.Timestamptz
		if err := rows.Scan(&refund.OrderID, &refund.Folio, &refund.PaidAmountCents, &refund.Method,
			&refund.PointName, &paidAt, &refundedAt); err != nil {
			return nil, fmt.Errorf("leer devoluciones: %w", err)
		}
		refund.PaidAt = paidAt.Time
		if refundedAt.Valid {
			refund.RefundedAt = &refundedAt.Time
		}
		refunds = append(refunds, refund)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer devoluciones: %w", err)
	}
	return refunds, nil
}

func (s *Service) ordersWithoutSeats(ctx context.Context, install, performance uuid.UUID) ([]OrderWithoutSeats, error) {
	rows, err := s.db.Query(ctx, `
		SELECT o.id, o.folio, count(t.id)::int, o.total_cents
		FROM orders o
		JOIN halls h ON h.install_id = o.install_id AND h.id = o.hall_id
		JOIN performances p ON p.install_id = o.install_id AND p.id = o.performance_id
		JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
		WHERE o.install_id = $1 AND o.performance_id = $2 AND o.needs_seat
			AND o.status IN ('paid', 'outside') AND NOT o.refund_requested
			AND p.status = 'on_sale' AND h.type = 'seated' AND t.seat_id IS NULL
		GROUP BY o.install_id, o.id
		ORDER BY o.paid_at, o.folio`, install, performance)
	if err != nil {
		return nil, fmt.Errorf("leer pedidos sin butaca: %w", err)
	}
	orders := make([]OrderWithoutSeats, 0)
	indices := make(map[uuid.UUID]int)
	for rows.Next() {
		var order OrderWithoutSeats
		if err := rows.Scan(&order.OrderID, &order.Folio, &order.MissingSeats, &order.TotalCents); err != nil {
			rows.Close()
			return nil, fmt.Errorf("leer pedidos sin butaca: %w", err)
		}
		order.Tickets = []NeedsSeatTicketView{}
		indices[order.OrderID] = len(orders)
		orders = append(orders, order)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("leer pedidos sin butaca: %w", err)
	}
	rows.Close()
	if len(orders) == 0 {
		return orders, nil
	}
	tickets, err := s.db.Query(ctx, `
		SELECT t.order_id, t.id, zone.name
		FROM tickets t
		JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
		JOIN halls h ON h.install_id = o.install_id AND h.id = o.hall_id
		JOIN performances p ON p.install_id = o.install_id AND p.id = o.performance_id
		JOIN zones zone ON zone.install_id = t.install_id AND zone.hall_id = t.hall_id
			AND zone.zone_number = t.zone_number
		WHERE t.install_id = $1 AND t.performance_id = $2 AND o.needs_seat
			AND o.status IN ('paid', 'outside') AND NOT o.refund_requested
			AND p.status = 'on_sale' AND h.type = 'seated' AND t.seat_id IS NULL
		ORDER BY t.order_id, t.id`, install, performance)
	if err != nil {
		return nil, fmt.Errorf("leer boletos sin butaca: %w", err)
	}
	defer tickets.Close()
	for tickets.Next() {
		var orderID uuid.UUID
		var ticket NeedsSeatTicketView
		if err := tickets.Scan(&orderID, &ticket.TicketID, &ticket.ZoneName); err != nil {
			return nil, fmt.Errorf("leer boletos sin butaca: %w", err)
		}
		if index, ok := indices[orderID]; ok {
			orders[index].Tickets = append(orders[index].Tickets, ticket)
		}
	}
	if err := tickets.Err(); err != nil {
		return nil, fmt.Errorf("leer boletos sin butaca: %w", err)
	}
	return orders, nil
}

func (s *Service) cancelPerformance(ctx context.Context, install, performance uuid.UUID) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var status string
		err := tx.QueryRow(ctx, `
			SELECT status FROM performances
			WHERE install_id = $1 AND id = $2 FOR UPDATE`, install, performance).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("buscar la función que se cancelará: %w", err)
		}
		if status == "on_sale" {
			if _, err := tx.Exec(ctx, `
				UPDATE performances SET status = 'cancelled'
				WHERE install_id = $1 AND id = $2 AND status = 'on_sale'`, install, performance); err != nil {
				return fmt.Errorf("cancelar la función: %w", err)
			}
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM seat_claims
			WHERE install_id = $1 AND performance_id = $2 AND until IS NOT NULL`, install, performance); err != nil {
			return fmt.Errorf("liberar apartados de la función: %w", err)
		}
		return nil
	})
}

func (s *Service) markRefunded(ctx context.Context, install, order uuid.UUID) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE orders o SET refunded_at = coalesce(o.refunded_at, now())
		FROM performances p
		WHERE o.install_id = $1 AND o.id = $2 AND p.install_id = o.install_id
			AND p.id = o.performance_id AND o.status IN ('paid', 'outside')
			AND (p.status = 'cancelled' OR o.refund_requested)`, install, order)
	if err != nil {
		return fmt.Errorf("anotar la devolución: %w", err)
	}
	if tag.RowsAffected() > 0 {
		return nil
	}
	return s.refundEligibilityError(ctx, install, order)
}

func (s *Service) requestRefund(ctx context.Context, install, order uuid.UUID) error {
	notEligible := false
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `
			UPDATE orders SET refund_requested = true
			WHERE install_id = $1 AND id = $2 AND status IN ('paid', 'outside') AND needs_seat`,
			install, order)
		if err != nil {
			return fmt.Errorf("pedir la devolución: %w", err)
		}
		if tag.RowsAffected() == 0 {
			notEligible = true
			return nil
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM seat_claims WHERE install_id = $1 AND order_id = $2`,
			install, order); err != nil {
			return fmt.Errorf("liberar butacas de la devolución: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if notEligible {
		return s.refundEligibilityError(ctx, install, order)
	}
	return nil
}

func (s *Service) refundEligibilityError(ctx context.Context, install, order uuid.UUID) error {
	var exists bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM orders WHERE install_id = $1 AND id = $2)`,
		install, order).Scan(&exists); err != nil {
		return fmt.Errorf("revisar el pedido: %w", err)
	}
	if !exists {
		return ErrNotFound
	}
	return ErrRefundUnavailable
}

func (s *Service) reassignTicket(ctx context.Context, install, ticketID, seatID uuid.UUID) error {
	if ticketID == uuid.Nil || seatID == uuid.Nil {
		return ErrInvalidSelection
	}
	occupied := false
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var orderID, performanceID, hallID uuid.UUID
		var status string
		var needsSeat bool
		var refundRequested bool
		var performanceStatus string
		var currentSeat *uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT o.id, o.performance_id, o.hall_id, o.status, o.needs_seat, o.refund_requested,
				p.status, t.seat_id
			FROM tickets t
			JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
			JOIN performances p ON p.install_id = o.install_id AND p.id = o.performance_id
			WHERE t.install_id = $1 AND t.id = $2
			FOR UPDATE OF o, t FOR SHARE OF p`, install, ticketID).
			Scan(&orderID, &performanceID, &hallID, &status, &needsSeat,
				&refundRequested, &performanceStatus, &currentSeat)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("buscar boleto sin butaca: %w", err)
		}
		if (status != "paid" && status != "outside") || !needsSeat ||
			refundRequested || performanceStatus != "on_sale" || currentSeat != nil {
			return ErrTicketNotReassignable
		}
		var zone int
		err = tx.QueryRow(ctx, `
			SELECT seat.zone_number
			FROM seats seat
			JOIN prices price ON price.install_id = seat.install_id
				AND price.performance_id = $2 AND price.hall_id = seat.hall_id
				AND price.zone_number = seat.zone_number
			WHERE seat.install_id = $1 AND seat.hall_id = $3
				AND seat.id = $4 AND seat.active
			FOR SHARE OF seat`, install, performanceID, hallID, seatID).Scan(&zone)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrInvalidSelection
		}
		if err != nil {
			return fmt.Errorf("validar la butaca nueva: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			DELETE FROM seat_claims
			WHERE install_id = $1 AND performance_id = $2 AND seat_id = $3
				AND until IS NOT NULL AND until <= now()`, install, performanceID, seatID); err != nil {
			return fmt.Errorf("liberar apartado vencido: %w", err)
		}
		tag, err := tx.Exec(ctx, `
			INSERT INTO seat_claims (install_id, performance_id, hall_id, seat_id, order_id, until)
			VALUES ($1, $2, $3, $4, $5, NULL)
			ON CONFLICT (performance_id, seat_id) DO NOTHING`,
			install, performanceID, hallID, seatID, orderID)
		if err != nil {
			return fmt.Errorf("apartar la butaca nueva: %w", err)
		}
		if tag.RowsAffected() == 0 {
			occupied = true
			return nil
		}
		if _, err := tx.Exec(ctx, `
			UPDATE tickets SET seat_id = $3, zone_number = $4
			WHERE install_id = $1 AND id = $2 AND seat_id IS NULL`,
			install, ticketID, seatID, zone); err != nil {
			return fmt.Errorf("asignar la butaca al boleto: %w", err)
		}
		var missing bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM tickets WHERE install_id = $1 AND order_id = $2 AND seat_id IS NULL
			)`, install, orderID).Scan(&missing); err != nil {
			return fmt.Errorf("revisar boletos pendientes: %w", err)
		}
		if !missing {
			if _, err := tx.Exec(ctx, `
				UPDATE orders SET needs_seat = false
				WHERE install_id = $1 AND id = $2`, install, orderID); err != nil {
				return fmt.Errorf("cerrar reubicación del pedido: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if occupied {
		return ErrSeatOccupied
	}
	return nil
}
