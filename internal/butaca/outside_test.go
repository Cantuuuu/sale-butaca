package butaca

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"modulo/kit/sale"
	"modulo/kit/saletest"
)

func TestOlderPointObservationDoesNotRewindName(t *testing.T) {
	m := newButacaModule(t)
	install, pointID := uuid.New(), uuid.New()
	seen := time.Now().UTC().Truncate(time.Microsecond)
	err := pgx.BeginFunc(t.Context(), m.db, func(tx pgx.Tx) error {
		if err := savePoint(t.Context(), tx, install, sale.Point{ID: pointID, Name: "Taquilla nueva"}, seen); err != nil {
			return err
		}
		return savePoint(t.Context(), tx, install, sale.Point{ID: pointID, Name: "Taquilla anterior"},
			seen.Add(-time.Minute))
	})
	if err != nil {
		t.Fatal(err)
	}

	var name string
	var lastSeen time.Time
	if err := m.db.QueryRow(t.Context(), `
		SELECT name, last_seen FROM points WHERE install_id = $1 AND point_id = $2`,
		install, pointID).Scan(&name, &lastSeen); err != nil {
		t.Fatal(err)
	}
	if name != "Taquilla nueva" || !lastSeen.Equal(seen) {
		t.Fatalf("punto guardado: nombre=%q, última observación=%s", name, lastSeen)
	}
}

func TestClosedOutsideMarksOrderAndKeepsTickets(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	receiver := m.receiver(t)
	point := &sale.Point{ID: uuid.New(), Name: "Taquilla"}
	paymentID := uuid.New()
	event := sale.Payment{
		InstallID: setup.install, PaymentID: paymentID, AmountCents: 2500, Point: point,
		Metadata: map[string]string{"order_id": order.OrderID.String()},
	}
	for range 2 {
		if status := saletest.SendEvent(t, receiver, "event-outside-once", "payment.closed_outside", event); status != http.StatusNoContent {
			t.Fatalf("evento de cobro fuera: HTTP %d", status)
		}
	}

	var status string
	var needsSeat bool
	var paidAmount int64
	var savedPayment uuid.UUID
	var hasSeat, permanent bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT o.status, o.needs_seat, o.paid_amount_cents, o.payment_id,
			t.seat_id IS NOT NULL, claim.until IS NULL
		FROM orders o
		JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
		JOIN seat_claims claim ON claim.install_id = t.install_id AND claim.order_id = o.id AND claim.seat_id = t.seat_id
		WHERE o.install_id = $1 AND o.id = $2`,
		setup.install, order.OrderID).Scan(&status, &needsSeat, &paidAmount, &savedPayment, &hasSeat, &permanent); err != nil {
		t.Fatal(err)
	}
	if status != "outside" || needsSeat || paidAmount != 2500 || savedPayment != paymentID || !hasSeat || !permanent {
		t.Fatal("el cobro fuera no guardó el pedido y el apartado permanente")
	}
	var savedPoints int
	if err := m.db.QueryRow(t.Context(), `
		SELECT count(*) FROM points WHERE install_id = $1 AND point_id = $2`,
		setup.install, point.ID).Scan(&savedPoints); err != nil || savedPoints != 1 {
		t.Fatalf("no guardó el punto del cobro: %d, %v", savedPoints, err)
	}
	orders, err := m.service.myOrders(t.Context(), setup.install, []string{order.OrderToken})
	if err != nil || len(orders) != 1 || orders[0].Status != "outside" || len(orders[0].Tickets) != 1 {
		t.Fatalf("no mostró los boletos cobrados fuera: %v", err)
	}
}

func TestClosedOutsideDoesNotTakeAClaimFromAnotherOrder(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	first, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.expireClaim(t, setup, first.OrderID)
	second, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	paymentID := uuid.New()
	event := sale.Payment{
		InstallID: setup.install, PaymentID: paymentID, AmountCents: 2500,
		Metadata: map[string]string{"order_id": first.OrderID.String()},
	}
	if status := saletest.SendEvent(t, m.receiver(t), "event-outside-late", "payment.closed_outside", event); status != http.StatusNoContent {
		t.Fatalf("evento tardío de cobro fuera: HTTP %d", status)
	}
	var status string
	var needsSeat, hasSeat bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT o.status, o.needs_seat, t.seat_id IS NOT NULL
		FROM orders o JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
		WHERE o.install_id = $1 AND o.id = $2`, setup.install, first.OrderID).Scan(&status, &needsSeat, &hasSeat); err != nil {
		t.Fatal(err)
	}
	if status != "outside" || !needsSeat || hasSeat {
		t.Fatal("el pedido tardío no quedó marcado sin butaca")
	}
	var owner uuid.UUID
	if err := m.db.QueryRow(t.Context(), `
		SELECT order_id FROM seat_claims WHERE install_id = $1 AND performance_id = $2 AND seat_id = $3`,
		setup.install, setup.performanceID, setup.seatIDs[0]).Scan(&owner); err != nil || owner != second.OrderID {
		t.Fatalf("el cobro fuera desplazó el apartado vigente: %v", err)
	}
}

func TestClosedOutsideReclaimsAnExpiredFreeSeat(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.expireClaim(t, setup, order.OrderID)
	payment := sale.Payment{
		InstallID: setup.install, PaymentID: uuid.New(), AmountCents: 2500,
		Metadata: map[string]string{"order_id": order.OrderID.String()},
	}
	if status := saletest.SendEvent(t, m.receiver(t), "event-outside-free", "payment.closed_outside", payment); status != http.StatusNoContent {
		t.Fatalf("evento de cobro fuera: HTTP %d", status)
	}
	var status string
	var needsSeat, hasSeat, permanent bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT o.status, o.needs_seat, t.seat_id IS NOT NULL, claim.until IS NULL
		FROM orders o
		JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
		JOIN seat_claims claim ON claim.install_id = t.install_id AND claim.order_id = o.id AND claim.seat_id = t.seat_id
		WHERE o.install_id = $1 AND o.id = $2`,
		setup.install, order.OrderID).Scan(&status, &needsSeat, &hasSeat, &permanent); err != nil {
		t.Fatal(err)
	}
	if status != "outside" || needsSeat || !hasSeat || !permanent {
		t.Fatal("el cobro fuera no reclamó el asiento vencido que seguía libre")
	}
}

func TestPerformanceSalesSeparatesSaleAndOutsideTotals(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"111"}, 2500)
	discountID, err := m.service.saveDiscount(t.Context(), setup.install,
		DiscountInput{Name: "Estudiante", Percent: 50}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	point := sale.Point{ID: uuid.New(), Name: "Taquilla"}
	team := sale.Team{
		InstallID: setup.install,
		Point:     point,
		Member:    sale.Member{ID: "equipo"},
	}
	m.core.SignInTeam(&team)
	input := quotedTeamOrder(t, m.service, team, TeamOrderInput{
		PerformanceID: setup.performanceID,
		Seats: []TeamSeatInput{
			{SeatID: setup.seatIDs[1], DiscountID: discountID},
			{SeatID: setup.seatIDs[2], DiscountID: discountID},
		},
	})
	reply, err := m.service.ProposeTeam(t.Context(), team, "", input)
	if err != nil {
		t.Fatal(err)
	}
	var outsideOrderID uuid.UUID
	if err := m.db.QueryRow(t.Context(), `SELECT id FROM orders WHERE install_id = $1 AND folio = $2`,
		setup.install, reply.Folio).Scan(&outsideOrderID); err != nil {
		t.Fatal(err)
	}
	customerOrder, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	receiver := m.receiver(t)
	m.paid(t, receiver, "event-report-paid", setup.install, customerOrder.OrderID, nil)
	outside := sale.Payment{
		InstallID: setup.install, PaymentID: uuid.New(), AmountCents: 3125, Point: &point,
		Metadata: map[string]string{"order_id": outsideOrderID.String()},
	}
	if status := saletest.SendEvent(t, receiver, "event-report-outside", "payment.closed_outside", outside); status != http.StatusNoContent {
		t.Fatalf("evento de cobro fuera: HTTP %d", status)
	}

	sales, err := m.service.performanceSales(t.Context(), setup.install, setup.performanceID)
	if err != nil {
		t.Fatal(err)
	}
	if sales.SoldCount != 3 || sales.PaidCount != 1 || sales.PaidTotalCents != 2500 ||
		sales.OutsideCount != 2 || sales.OutsideTotalCents != 3125 || len(sales.Tickets) != 3 {
		t.Fatalf("resumen de ventas: %+v", sales)
	}
	var foundDiscount bool
	for _, ticket := range sales.Tickets {
		if ticket.DiscountName == "Estudiante" && ticket.DiscountPercent == 50 && ticket.PriceCents == 1250 {
			foundDiscount = true
		}
	}
	if !foundDiscount {
		t.Fatal("el reporte no mostró el descuento del boleto")
	}
	teamSales, err := m.service.teamSales(t.Context(), setup.install, point.ID)
	if err != nil || len(teamSales.Sales) != 1 || teamSales.More ||
		teamSales.Sales[0].TotalCents != 3125 || teamSales.Sales[0].TicketCount != 2 {
		t.Fatalf("total de efectivo en taquilla: %+v, %v", teamSales, err)
	}
}

func TestOutsideAndPaidEventsDoNotChangeAnAlreadyClosedOrder(t *testing.T) {
	t.Run("pago después del cobro fuera", func(t *testing.T) {
		m := newButacaModule(t)
		setup := newFixture(t, m, []string{"11"}, 2500)
		order, err := m.propose(t, setup, setup.seatIDs[0])
		if err != nil {
			t.Fatal(err)
		}
		receiver := m.receiver(t)
		outsideID := uuid.New()
		outside := sale.Payment{
			InstallID: setup.install, PaymentID: outsideID, AmountCents: 2500,
			Metadata: map[string]string{"order_id": order.OrderID.String()},
		}
		if status := saletest.SendEvent(t, receiver, "event-outside-first", "payment.closed_outside", outside); status != http.StatusNoContent {
			t.Fatalf("evento de cobro fuera: HTTP %d", status)
		}
		if status := saletest.SendEvent(t, receiver, "event-paid-after-outside", sale.PaymentPaid, outside); status != http.StatusNoContent {
			t.Fatalf("evento de pago posterior: HTTP %d", status)
		}
		var status string
		var paymentID uuid.UUID
		if err := m.db.QueryRow(t.Context(), `
			SELECT status, payment_id FROM orders WHERE install_id = $1 AND id = $2`,
			setup.install, order.OrderID).Scan(&status, &paymentID); err != nil || status != "outside" || paymentID != outsideID {
			t.Fatalf("el pago posterior alteró el pedido: %v", err)
		}
	})

	t.Run("cobro fuera después del pago SALE", func(t *testing.T) {
		m := newButacaModule(t)
		setup := newFixture(t, m, []string{"11"}, 2500)
		order, err := m.propose(t, setup, setup.seatIDs[0])
		if err != nil {
			t.Fatal(err)
		}
		receiver := m.receiver(t)
		paidID := m.paid(t, receiver, "event-paid-before-outside", setup.install, order.OrderID, nil)
		outside := sale.Payment{
			InstallID: setup.install, PaymentID: uuid.New(), AmountCents: 2500,
			Metadata: map[string]string{"order_id": order.OrderID.String()},
		}
		if status := saletest.SendEvent(t, receiver, "event-outside-after-paid", "payment.closed_outside", outside); status != http.StatusNoContent {
			t.Fatalf("evento de cobro fuera posterior: HTTP %d", status)
		}
		var status string
		var paymentID uuid.UUID
		if err := m.db.QueryRow(t.Context(), `
			SELECT status, payment_id FROM orders WHERE install_id = $1 AND id = $2`,
			setup.install, order.OrderID).Scan(&status, &paymentID); err != nil || status != "paid" || paymentID != paidID {
			t.Fatalf("el cobro fuera alteró el pago confirmado: %v", err)
		}
	})
}
