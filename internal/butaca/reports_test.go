package butaca

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"modulo/kit/sale"
	"modulo/kit/saletest"
)

type performanceReportResponse struct {
	Status            string `json:"status"`
	SoldCount         int    `json:"sold_count"`
	PaidCount         int    `json:"paid_count"`
	PaidTotalCents    int64  `json:"paid_total_cents"`
	OutsideCount      int    `json:"outside_count"`
	OutsideTotalCents int64  `json:"outside_total_cents"`
	AdmittedCount     int    `json:"admitted_count"`
	ByPoint           []struct {
		Name         string `json:"name"`
		Tickets      int    `json:"tickets"`
		SaleCents    int64  `json:"sale_cents"`
		OutsideCents int64  `json:"outside_cents"`
	} `json:"by_point"`
	ByMember []struct {
		Name        string `json:"name"`
		SoldTickets int    `json:"sold_tickets"`
		SoldCents   int64  `json:"sold_cents"`
		Admitted    int    `json:"admitted"`
	} `json:"by_member"`
	ByDiscount []struct {
		Name    string `json:"name"`
		Percent int    `json:"percent"`
		Tickets int    `json:"tickets"`
	} `json:"by_discount"`
	Refunds []struct {
		OrderID         uuid.UUID  `json:"order_id"`
		Folio           string     `json:"folio"`
		PaidAmountCents int64      `json:"paid_amount_cents"`
		Method          string     `json:"method"`
		PointName       string     `json:"point_name"`
		PaidAt          time.Time  `json:"paid_at"`
		RefundedAt      *time.Time `json:"refunded_at"`
	} `json:"refunds"`
	NeedsSeat []struct {
		OrderID      uuid.UUID `json:"order_id"`
		Folio        string    `json:"folio"`
		MissingSeats int       `json:"missing_seats"`
		Tickets      []struct {
			TicketID uuid.UUID `json:"ticket_id"`
			ZoneName string    `json:"zone_name"`
		} `json:"tickets"`
	} `json:"needs_seat"`
}

func TestPerformanceSalesAggregatePointMemberAndDiscountTotals(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1122"}, 2500)
	pointA, pointB := uuid.New(), uuid.New()
	memberA, memberB := "equipo-a", "equipo-b"
	if err := pgx.BeginFunc(t.Context(), m.db, func(tx pgx.Tx) error {
		now := time.Now()
		if err := savePoint(t.Context(), tx, setup.install, sale.Point{ID: pointA, Name: "Taquilla A"}, now); err != nil {
			return err
		}
		if err := savePoint(t.Context(), tx, setup.install, sale.Point{ID: pointB, Name: "Taquilla B"}, now); err != nil {
			return err
		}
		if err := saveTeamMember(t.Context(), tx, setup.install, memberA, now); err != nil {
			return err
		}
		if err := saveTeamMember(t.Context(), tx, setup.install, memberB, now); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `
			UPDATE team_members SET name = CASE member_id
				WHEN $2 THEN 'Lupita, taquilla' ELSE 'Caja B' END
			WHERE install_id = $1`, setup.install, memberA)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	paidOrder, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	outsideOrder, err := m.propose(t, setup, setup.seatIDs[1], setup.seatIDs[2])
	if err != nil {
		t.Fatal(err)
	}
	m.settleReportOrder(t, setup.install, paidOrder.OrderID, "paid", memberA, pointA, 1)
	m.settleReportOrder(t, setup.install, outsideOrder.OrderID, "outside", memberB, pointB, 3210)
	discountID, err := m.service.saveDiscount(t.Context(), setup.install,
		DiscountInput{Name: "Preventa", Percent: 50}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	var paidTicketID uuid.UUID
	if err := m.db.QueryRow(t.Context(), `
		SELECT id FROM tickets WHERE install_id = $1 AND order_id = $2`,
		setup.install, paidOrder.OrderID).Scan(&paidTicketID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE tickets SET price_cents = 1250, discount_id = $3,
			discount_name = 'Preventa', discount_percent = 50,
			checked_in_at = now(), checked_in_by = $4, checked_in_point = $5
		WHERE install_id = $1 AND id = $2`,
		setup.install, paidTicketID, discountID, memberA, pointA); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE tickets SET checked_in_at = now(), checked_in_by = $3, checked_in_point = $4
		WHERE install_id = $1 AND order_id = $2
			AND id = (SELECT id FROM tickets WHERE install_id = $1 AND order_id = $2 LIMIT 1)`,
		setup.install, outsideOrder.OrderID, memberB, pointB); err != nil {
		t.Fatal(err)
	}

	m.core.SignIn(&sale.Merchant{InstallID: setup.install})
	response := m.do(http.MethodGet, "/api/panel/performances/"+setup.performanceID.String(), "")
	if response.Code != http.StatusOK {
		t.Fatalf("leer el reporte: HTTP %d, %s", response.Code, response.Body.String())
	}
	var report performanceReportResponse
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.SoldCount != 3 || report.PaidCount != 1 || report.PaidTotalCents != 1250 ||
		report.OutsideCount != 2 || report.OutsideTotalCents != 3210 || report.AdmittedCount != 2 {
		t.Fatalf("totales del reporte: %+v", report)
	}
	points := make(map[string]struct {
		tickets int
		sale    int64
		outside int64
	})
	for _, point := range report.ByPoint {
		points[point.Name] = struct {
			tickets int
			sale    int64
			outside int64
		}{point.Tickets, point.SaleCents, point.OutsideCents}
	}
	if points["Taquilla A"].tickets != 1 || points["Taquilla A"].sale != 1250 ||
		points["Taquilla B"].tickets != 2 || points["Taquilla B"].outside != 3210 {
		t.Fatalf("reporte por QR: %+v", report.ByPoint)
	}
	members := make(map[string]struct {
		tickets  int
		cents    int64
		admitted int
	})
	for _, member := range report.ByMember {
		members[member.Name] = struct {
			tickets  int
			cents    int64
			admitted int
		}{member.SoldTickets, member.SoldCents, member.Admitted}
	}
	if members["Lupita, taquilla"].tickets != 1 || members["Lupita, taquilla"].cents != 1250 ||
		members["Lupita, taquilla"].admitted != 1 || members["Caja B"].tickets != 2 ||
		members["Caja B"].cents != 3210 || members["Caja B"].admitted != 1 {
		t.Fatalf("reporte por persona: %+v", report.ByMember)
	}
	if len(report.ByDiscount) != 1 || report.ByDiscount[0].Name != "Preventa" ||
		report.ByDiscount[0].Percent != 50 || report.ByDiscount[0].Tickets != 1 {
		t.Fatalf("reporte por descuento: %+v", report.ByDiscount)
	}
}

func TestCancellationReleasesHoldsAndLatePaymentNeedsRefund(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"11"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.core.SignIn(&sale.Merchant{InstallID: setup.install})
	response := m.do(http.MethodPost, "/api/panel/performances/"+setup.performanceID.String()+"/cancel", "")
	if response.Code != http.StatusOK {
		t.Fatalf("cancelar función: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodPost, "/api/panel/performances/"+setup.performanceID.String()+"/cancel", "")
	if response.Code != http.StatusOK {
		t.Fatalf("cancelar de nuevo: HTTP %d, %s", response.Code, response.Body.String())
	}
	var claims int
	if err := m.db.QueryRow(t.Context(), `
		SELECT count(*) FROM seat_claims
		WHERE install_id = $1 AND performance_id = $2 AND until IS NOT NULL`,
		setup.install, setup.performanceID).Scan(&claims); err != nil || claims != 0 {
		t.Fatalf("quedaron apartados vigentes: %d, %v", claims, err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE seats SET active = false
		WHERE install_id = $1 AND hall_id = $2 AND id = $3`,
		setup.install, setup.hallID, setup.seatIDs[0]); err != nil {
		t.Fatal(err)
	}
	public := m.do(http.MethodGet, "/api/public/performances?install_id="+setup.install.String(), "")
	if public.Code != http.StatusOK || strings.Contains(public.Body.String(), setup.performanceID.String()) {
		t.Fatalf("la función cancelada siguió en el público: HTTP %d, %s", public.Code, public.Body.String())
	}
	if _, err := m.service.Propose(t.Context(), sale.Customer{InstallID: setup.install}, "", PurchaseInput{
		PerformanceID: setup.performanceID, SeatIDs: []uuid.UUID{setup.seatIDs[1]},
	}); !errors.Is(err, ErrPerformanceClosed) {
		t.Fatalf("el público pudo proponer una función cancelada: %v", err)
	}
	team := sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	}
	if _, err := m.service.ProposeTeam(t.Context(), team, "", TeamOrderInput{
		PerformanceID: setup.performanceID,
		Seats:         []TeamSeatInput{{SeatID: setup.seatIDs[1]}},
	}); !errors.Is(err, ErrPerformanceClosed) {
		t.Fatalf("la taquilla pudo proponer una función cancelada: %v", err)
	}

	event := sale.Payment{
		InstallID: setup.install, PaymentID: uuid.New(), AmountCents: 1, PaidAt: time.Now(),
		Metadata: map[string]string{"order_id": order.OrderID.String()},
	}
	if status := saletest.SendEvent(t, m.receiver(t), "late-payment-after-cancel", sale.PaymentPaid, event); status != http.StatusNoContent {
		t.Fatalf("pago tardío: HTTP %d", status)
	}
	var needsSeat bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT needs_seat FROM orders WHERE install_id = $1 AND id = $2`,
		setup.install, order.OrderID).Scan(&needsSeat); err != nil || !needsSeat {
		t.Fatalf("el pago tardío no quedó marcado sin butaca: needs_seat=%t, %v", needsSeat, err)
	}
	response = m.do(http.MethodGet, "/api/panel/performances/"+setup.performanceID.String(), "")
	if response.Code != http.StatusOK {
		t.Fatalf("leer devoluciones: HTTP %d, %s", response.Code, response.Body.String())
	}
	var report performanceReportResponse
	if err := json.Unmarshal(response.Body.Bytes(), &report); err != nil || report.Status != "cancelled" ||
		len(report.Refunds) != 1 || report.Refunds[0].OrderID != order.OrderID ||
		report.Refunds[0].Method != "sale" || report.Refunds[0].RefundedAt != nil ||
		len(report.NeedsSeat) != 0 {
		t.Fatalf("el pago tardío no apareció por devolver: %+v, %v", report, err)
	}
	myOrders, err := m.service.myOrders(t.Context(), setup.install, []string{order.OrderToken})
	if err != nil || len(myOrders) != 1 || myOrders[0].PerformanceStatus != "cancelled" ||
		len(myOrders[0].Tickets) != 0 {
		t.Fatalf("el boleto cancelado aún reveló su QR: %+v, %v", myOrders, err)
	}
	var refundedAt time.Time
	for range 2 {
		response = m.do(http.MethodPost, "/api/panel/orders/"+order.OrderID.String()+"/refunded", "")
		if response.Code != http.StatusNoContent {
			t.Fatalf("marcar devolución: HTTP %d, %s", response.Code, response.Body.String())
		}
		var current time.Time
		if err := m.db.QueryRow(t.Context(), `
			SELECT refunded_at FROM orders WHERE install_id = $1 AND id = $2`,
			setup.install, order.OrderID).Scan(&current); err != nil {
			t.Fatalf("no guardó la devolución: %v", err)
		}
		if refundedAt.IsZero() {
			refundedAt = current
		} else if !current.Equal(refundedAt) {
			t.Fatalf("cambió la fecha al repetir la devolución: %s != %s", current, refundedAt)
		}
	}
	if refundedAt.IsZero() {
		t.Fatal("no guardó la devolución")
	}
}

func TestPaidOrderCannotBeMarkedRefundedWithoutRequest(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.settleReportOrder(t, setup.install, order.OrderID, "paid", "", uuid.Nil, 1)
	m.core.SignIn(&sale.Merchant{InstallID: setup.install})
	response := m.do(http.MethodPost, "/api/panel/orders/"+order.OrderID.String()+"/refunded", "")
	if response.Code != http.StatusConflict {
		t.Fatalf("aceptó una devolución no solicitada: HTTP %d, %s", response.Code, response.Body.String())
	}
}

func TestNeedsSeatOrdersCanBeRebookedOrMarkedForRefund(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1122"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0], setup.seatIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	ticketIDs := make([]uuid.UUID, 0, 2)
	rows, err := m.db.Query(t.Context(), `
		SELECT id FROM tickets WHERE install_id = $1 AND order_id = $2 ORDER BY id`,
		setup.install, order.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		ticketIDs = append(ticketIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if _, err := m.db.Exec(t.Context(), `
		UPDATE orders SET status = 'paid', needs_seat = true, paid_amount_cents = 1,
			payment_id = $3, paid_at = now()
		WHERE install_id = $1 AND id = $2`, setup.install, order.OrderID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE tickets SET seat_id = NULL
		WHERE install_id = $1 AND order_id = $2`, setup.install, order.OrderID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		DELETE FROM seat_claims WHERE install_id = $1 AND order_id = $2`, setup.install, order.OrderID); err != nil {
		t.Fatal(err)
	}
	m.core.SignIn(&sale.Merchant{InstallID: setup.install})
	response := m.do(http.MethodGet, "/api/panel/performances/"+setup.performanceID.String(), "")
	var report performanceReportResponse
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &report) != nil ||
		len(report.NeedsSeat) != 1 || report.NeedsSeat[0].OrderID != order.OrderID ||
		len(report.NeedsSeat[0].Tickets) != 2 {
		t.Fatalf("el reporte no mostró los boletos sin butaca: HTTP %d, %s", response.Code, response.Body.String())
	}
	var originalPrice int64
	if err := m.db.QueryRow(t.Context(), `
		SELECT price_cents FROM tickets WHERE install_id = $1 AND id = $2`,
		setup.install, ticketIDs[0]).Scan(&originalPrice); err != nil {
		t.Fatal(err)
	}
	response = m.do(http.MethodPost, "/api/panel/tickets/"+ticketIDs[0].String()+"/seat",
		`{"seat_id":"`+setup.seatIDs[2].String()+`"}`)
	if response.Code != http.StatusNoContent {
		t.Fatalf("reubicar primer boleto: HTTP %d, %s", response.Code, response.Body.String())
	}
	var stillNeedsSeat bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT needs_seat FROM orders WHERE install_id = $1 AND id = $2`,
		setup.install, order.OrderID).Scan(&stillNeedsSeat); err != nil || !stillNeedsSeat {
		t.Fatalf("limpió needs_seat antes de reubicar el último: %t, %v", stillNeedsSeat, err)
	}
	response = m.do(http.MethodPost, "/api/panel/tickets/"+ticketIDs[1].String()+"/seat",
		`{"seat_id":"`+setup.seatIDs[2].String()+`"}`)
	if response.Code != http.StatusConflict || response.Body.String() == "" ||
		!containsString(response.Body.String(), "Esa butaca ya está ocupada.") {
		t.Fatalf("no rechazó la butaca ocupada: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodPost, "/api/panel/tickets/"+ticketIDs[1].String()+"/seat",
		`{"seat_id":"`+setup.seatIDs[3].String()+`"}`)
	if response.Code != http.StatusNoContent {
		t.Fatalf("reubicar último boleto: HTTP %d, %s", response.Code, response.Body.String())
	}
	var needsSeat bool
	var finalPrice int64
	if err := m.db.QueryRow(t.Context(), `
		SELECT o.needs_seat, t.price_cents
		FROM orders o JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
		WHERE o.install_id = $1 AND o.id = $2 AND t.id = $3`,
		setup.install, order.OrderID, ticketIDs[0]).Scan(&needsSeat, &finalPrice); err != nil || needsSeat || finalPrice != originalPrice {
		t.Fatalf("pedido reubicado: needs_seat=%t precio=%d, %v", needsSeat, finalPrice, err)
	}
	response = m.do(http.MethodPost, "/api/panel/orders/"+order.OrderID.String()+"/refund-request", "")
	if response.Code != http.StatusConflict {
		t.Fatalf("aceptó devolución tras resolver el pedido: HTTP %d, %s", response.Code, response.Body.String())
	}
}

func TestRefundRequestedOrderCannotBeReassigned(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"11"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	var ticketID uuid.UUID
	if err := m.db.QueryRow(t.Context(), `
		SELECT id FROM tickets WHERE install_id = $1 AND order_id = $2`,
		setup.install, order.OrderID).Scan(&ticketID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE orders SET status = 'paid', needs_seat = true, paid_amount_cents = 1,
			payment_id = $3, paid_at = now()
		WHERE install_id = $1 AND id = $2`, setup.install, order.OrderID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE tickets SET seat_id = NULL
		WHERE install_id = $1 AND order_id = $2`, setup.install, order.OrderID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		DELETE FROM seat_claims WHERE install_id = $1 AND order_id = $2`, setup.install, order.OrderID); err != nil {
		t.Fatal(err)
	}
	m.core.SignIn(&sale.Merchant{InstallID: setup.install})
	response := m.do(http.MethodPost, "/api/panel/orders/"+order.OrderID.String()+"/refund-request", "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("pedir devolución: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodGet, "/api/panel/performances/"+setup.performanceID.String(), "")
	var report performanceReportResponse
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &report) != nil ||
		len(report.NeedsSeat) != 0 {
		t.Fatalf("el pedido con devolución pendiente apareció para reubicar: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodPost, "/api/panel/tickets/"+ticketID.String()+"/seat",
		`{"seat_id":"`+setup.seatIDs[1].String()+`"}`)
	if response.Code != http.StatusConflict {
		t.Fatalf("reubicó un boleto con devolución pendiente: HTTP %d, %s", response.Code, response.Body.String())
	}
}

func TestLateGeneralAdmissionPaymentAppearsForRefund(t *testing.T) {
	m := newButacaModule(t)
	install := uuid.New()
	hallID, err := m.service.saveHall(t.Context(), install, HallInput{
		Name: "Cupo general", Type: "general", Capacity: 1,
	}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	showID, err := m.service.addShow(t.Context(), install, ShowInput{Title: "Función general"})
	if err != nil {
		t.Fatal(err)
	}
	location, err := time.LoadLocation(defaultTimeZone)
	if err != nil {
		t.Fatal(err)
	}
	performanceID, err := m.service.addPerformance(t.Context(), install, PerformanceInput{
		ShowID: showID, HallID: hallID,
		StartsAt: time.Now().Add(48 * time.Hour).In(location).Format("2006-01-02T15:04"),
		Prices:   map[int]int64{1: 2500},
	})
	if err != nil {
		t.Fatal(err)
	}
	late, err := m.service.Propose(t.Context(), sale.Customer{InstallID: install}, "", PurchaseInput{
		PerformanceID: performanceID, Quantity: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE seat_claims SET until = now() - interval '1 second'
		WHERE install_id = $1 AND performance_id = $2 AND order_id = $3`,
		install, performanceID, late.OrderID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.service.Propose(t.Context(), sale.Customer{InstallID: install}, "", PurchaseInput{
		PerformanceID: performanceID, Quantity: 1,
	}); err != nil {
		t.Fatal(err)
	}
	m.paid(t, m.receiver(t), "event-general-late-payment", install, late.OrderID, nil)

	var needsSeat bool
	if err := m.db.QueryRow(t.Context(),
		`SELECT needs_seat FROM orders WHERE install_id = $1 AND id = $2`, install, late.OrderID).Scan(&needsSeat); err != nil || !needsSeat {
		t.Fatalf("el pago tardío no quedó sin lugar: needs_seat=%t, %v", needsSeat, err)
	}

	m.core.SignIn(&sale.Merchant{InstallID: install})
	response := m.do(http.MethodGet, "/api/panel/performances/"+performanceID.String(), "")
	var report performanceReportResponse
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &report) != nil ||
		len(report.NeedsSeat) != 1 || report.NeedsSeat[0].OrderID != late.OrderID ||
		report.NeedsSeat[0].MissingSeats != 1 || len(report.NeedsSeat[0].Tickets) != 0 {
		t.Fatalf("el pedido de cupo general no apareció para devolver: HTTP %d, %s", response.Code, response.Body.String())
	}

	response = m.do(http.MethodPost, "/api/panel/orders/"+late.OrderID.String()+"/refund-request", "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("pedir devolución del cupo general: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodGet, "/api/panel/performances/"+performanceID.String(), "")
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &report) != nil ||
		len(report.NeedsSeat) != 0 || len(report.Refunds) != 1 || report.Refunds[0].OrderID != late.OrderID {
		t.Fatalf("el reembolso de cupo general no quedó registrado: HTTP %d, %s", response.Code, response.Body.String())
	}
}

func TestCancelledPerformanceCannotBeReassigned(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"11"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	var ticketID uuid.UUID
	if err := m.db.QueryRow(t.Context(), `
		SELECT id FROM tickets WHERE install_id = $1 AND order_id = $2`,
		setup.install, order.OrderID).Scan(&ticketID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE orders SET status = 'paid', needs_seat = true, paid_amount_cents = 1,
			payment_id = $3, paid_at = now()
		WHERE install_id = $1 AND id = $2`, setup.install, order.OrderID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE tickets SET seat_id = NULL
		WHERE install_id = $1 AND order_id = $2`, setup.install, order.OrderID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		DELETE FROM seat_claims WHERE install_id = $1 AND order_id = $2`, setup.install, order.OrderID); err != nil {
		t.Fatal(err)
	}
	m.core.SignIn(&sale.Merchant{InstallID: setup.install})
	response := m.do(http.MethodPost, "/api/panel/performances/"+setup.performanceID.String()+"/cancel", "")
	if response.Code != http.StatusOK {
		t.Fatalf("cancelar función: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodPost, "/api/panel/tickets/"+ticketID.String()+"/seat",
		`{"seat_id":"`+setup.seatIDs[1].String()+`"}`)
	if response.Code != http.StatusConflict {
		t.Fatalf("reubicó un boleto de una función cancelada: HTTP %d, %s", response.Code, response.Body.String())
	}
}

func TestRequestRefundReleasesAssignedSeatFromPublicMap(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1122"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0], setup.seatIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	var ticketIDs []uuid.UUID
	rows, err := m.db.Query(t.Context(), `
		SELECT id FROM tickets WHERE install_id = $1 AND order_id = $2 ORDER BY id`,
		setup.install, order.OrderID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		ticketIDs = append(ticketIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		t.Fatal(err)
	}
	rows.Close()
	if _, err := m.db.Exec(t.Context(), `
		UPDATE orders SET status = 'paid', needs_seat = true, paid_amount_cents = 1,
			payment_id = $3, paid_at = now()
		WHERE install_id = $1 AND id = $2`, setup.install, order.OrderID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE tickets SET seat_id = NULL
		WHERE install_id = $1 AND order_id = $2`, setup.install, order.OrderID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		DELETE FROM seat_claims WHERE install_id = $1 AND order_id = $2`, setup.install, order.OrderID); err != nil {
		t.Fatal(err)
	}
	m.core.SignIn(&sale.Merchant{InstallID: setup.install})
	response := m.do(http.MethodPost, "/api/panel/tickets/"+ticketIDs[0].String()+"/seat",
		`{"seat_id":"`+setup.seatIDs[2].String()+`"}`)
	if response.Code != http.StatusNoContent {
		t.Fatalf("asignar la primera butaca: HTTP %d, %s", response.Code, response.Body.String())
	}
	if available := publicSeatAvailable(t, m, setup.install, setup.performanceID, setup.seatIDs[2]); available {
		t.Fatal("la butaca asignada siguió libre antes de pedir devolución")
	}
	response = m.do(http.MethodPost, "/api/panel/orders/"+order.OrderID.String()+"/refund-request", "")
	if response.Code != http.StatusNoContent {
		t.Fatalf("pedir devolución: HTTP %d, %s", response.Code, response.Body.String())
	}
	if available := publicSeatAvailable(t, m, setup.install, setup.performanceID, setup.seatIDs[2]); !available {
		t.Fatal("la butaca asignada siguió ocupada después de pedir devolución")
	}
}

func publicSeatAvailable(t *testing.T, m butacaModule, install, performance, seat uuid.UUID) bool {
	t.Helper()
	response := m.do(http.MethodGet,
		"/api/public/performances/"+performance.String()+"?install_id="+install.String(), "")
	var view PerformanceMap
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &view) != nil {
		t.Fatalf("leer el mapa público: HTTP %d, %s", response.Code, response.Body.String())
	}
	for _, row := range view.Rows {
		for _, cell := range row.Cells {
			if cell.SeatID != nil && *cell.SeatID == seat {
				return cell.Available
			}
		}
	}
	t.Fatalf("la butaca %s no apareció en el mapa", seat)
	return false
}

func (m butacaModule) settleReportOrder(
	t *testing.T,
	install, order uuid.UUID,
	status, member string,
	point uuid.UUID,
	paidAmount int64,
) {
	t.Helper()
	var pointID any
	if point != uuid.Nil {
		pointID = point
	}
	_, err := m.db.Exec(t.Context(), `
		UPDATE orders SET status = $3, channel = 'team', member_id = $4, point_id = $5,
			paid_amount_cents = $6, payment_id = $7, paid_at = now()
		WHERE install_id = $1 AND id = $2`,
		install, order, status, member, pointID, paidAmount, uuid.New())
	if err != nil {
		t.Fatal(err)
	}
}

func containsString(value, substring string) bool {
	return strings.Contains(value, substring)
}
