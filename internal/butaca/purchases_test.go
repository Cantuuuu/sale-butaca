package butaca

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"modulo/kit/sale"
	"modulo/kit/saletest"
	"modulo/migrations"
)

type butacaModule struct {
	db      *pgxpool.Pool
	core    *saletest.Core
	service *Service
	routes  *http.ServeMux
}

type fixture struct {
	install       uuid.UUID
	hallID        uuid.UUID
	performanceID uuid.UUID
	seatIDs       []uuid.UUID
}

func (m butacaModule) do(method, path, body string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	m.routes.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
	return response
}

func newButacaModule(t *testing.T) butacaModule {
	t.Helper()
	return newButacaModuleWithMigrations(t, migrations.FS)
}

func newButacaModuleWithMigrations(t *testing.T, migrationFS fs.FS) butacaModule {
	t.Helper()
	db, core := saletest.DB(t, migrationFS), saletest.NewCore(t)
	origins := sale.Origins{
		Customer: "https://sale.example", Merchant: "https://negocio.example", Team: "https://cobros.example",
	}
	service := New(db, core.Client(t, "butaca"), origins, slog.New(slog.DiscardHandler))
	routes := http.NewServeMux()
	service.Routes(routes)
	return butacaModule{db: db, core: core, service: service, routes: routes}
}

func TestMigrationBackfillsNeedsSeatOrders(t *testing.T) {
	legacyMigrations := fstest.MapFS{}
	for _, name := range []string{"00001_eventos.sql", "00002_butaca.sql"} {
		data, err := migrations.FS.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		legacyMigrations[name] = &fstest.MapFile{Data: data}
	}
	m := newButacaModuleWithMigrations(t, legacyMigrations)
	setup := newFixture(t, m, []string{"1"}, 2500)
	orderID, paymentID := uuid.New(), uuid.New()
	ticketID := uuid.New()
	code, err := newTicketCode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		INSERT INTO orders (
			install_id, id, performance_id, hall_id, total_cents, status,
			paid_amount_cents, payment_id, paid_at, folio, order_token_hash
		) VALUES ($1, $2, $3, $4, 2500, 'needs_seat', 1, $5, now(), 'ABC234', $6)`,
		setup.install, orderID, setup.performanceID, setup.hallID, paymentID, make([]byte, 32)); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		INSERT INTO tickets (
			install_id, id, order_id, performance_id, hall_id, zone_number, price_cents, code
		) VALUES ($1, $2, $3, $4, $5, 1, 2500, $6)`,
		setup.install, ticketID, orderID, setup.performanceID, setup.hallID, code); err != nil {
		t.Fatal(err)
	}
	if err := sale.Migrate(t.Context(), m.db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	var status string
	var needsSeat bool
	if err := m.db.QueryRow(t.Context(), `SELECT status, needs_seat FROM orders WHERE install_id = $1 AND id = $2`,
		setup.install, orderID).Scan(&status, &needsSeat); err != nil {
		t.Fatal(err)
	}
	if status != "paid" || !needsSeat {
		t.Fatalf("migró status=%q, needs_seat=%t", status, needsSeat)
	}
	var basePrice int64
	if err := m.db.QueryRow(t.Context(), `
		SELECT base_price_cents FROM tickets WHERE install_id = $1 AND id = $2`,
		setup.install, ticketID).Scan(&basePrice); err != nil || basePrice != 2500 {
		t.Fatalf("migró el precio base=%d: %v", basePrice, err)
	}
}

func TestTicketInsertStoresExplicitBasePrice(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"11"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	code, err := newTicketCode()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		INSERT INTO tickets (
			install_id, id, order_id, performance_id, hall_id, seat_id, zone_number,
			base_price_cents, price_cents, code
		) VALUES ($1, $2, $3, $4, $5, $6, 1, 2500, 2500, $7)`,
		setup.install, uuid.New(), order.OrderID, setup.performanceID, setup.hallID, setup.seatIDs[1], code); err != nil {
		t.Fatal(err)
	}
	var basePrice int64
	if err := m.db.QueryRow(t.Context(), `
		SELECT base_price_cents FROM tickets WHERE install_id = $1 AND code = $2`,
		setup.install, code).Scan(&basePrice); err != nil || basePrice != 2500 {
		t.Fatalf("precio base explícito: %d, %v", basePrice, err)
	}
}

func TestNeedsSeatStateIsStoredExplicitly(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE orders SET status = 'paid', needs_seat = true, paid_amount_cents = 1, payment_id = $3, paid_at = now()
		WHERE install_id = $1 AND id = $2`,
		setup.install, order.OrderID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	var status string
	var needsSeat bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT status, needs_seat FROM orders WHERE install_id = $1 AND id = $2`,
		setup.install, order.OrderID).Scan(&status, &needsSeat); err != nil || status != "paid" || !needsSeat {
		t.Fatalf("no guardó explícitamente el pedido sin butaca: status=%q needs_seat=%t, %v", status, needsSeat, err)
	}
}

func newFixture(t *testing.T, m butacaModule, rows []string, price int64) fixture {
	t.Helper()
	result := fixture{install: uuid.New()}
	zones, prices := make(map[int]string), make(map[int]int64)
	for _, row := range rows {
		for _, cell := range row {
			if cell < '1' || cell > '9' {
				continue
			}
			zone := int(cell - '0')
			zones[zone] = "Zona " + string(cell)
			prices[zone] = price
		}
	}
	hallID, err := m.service.saveHall(t.Context(), result.install, HallInput{
		Name:  "Sala de prueba",
		Type:  "seated",
		Rows:  rows,
		Zones: zones,
	}, uuid.Nil)
	if err != nil {
		t.Fatalf("crear sala: %v", err)
	}
	result.hallID = hallID
	showID, err := m.service.addShow(t.Context(), result.install, ShowInput{Title: "Función de prueba"})
	if err != nil {
		t.Fatalf("crear obra: %v", err)
	}
	location, err := time.LoadLocation(defaultTimeZone)
	if err != nil {
		t.Fatal(err)
	}
	startsAt := time.Now().Add(48 * time.Hour).In(location).Format("2006-01-02T15:04")
	performanceID, err := m.service.addPerformance(t.Context(), result.install, PerformanceInput{
		ShowID: showID, HallID: hallID, StartsAt: startsAt, Prices: prices,
	})
	if err != nil {
		t.Fatalf("crear función: %v", err)
	}
	result.performanceID = performanceID
	rowsInDB, err := m.db.Query(t.Context(), `
		SELECT id FROM seats WHERE install_id = $1 AND hall_id = $2 AND active
		ORDER BY row_label, position`, result.install, hallID)
	if err != nil {
		t.Fatalf("leer butacas: %v", err)
	}
	defer rowsInDB.Close()
	for rowsInDB.Next() {
		var id uuid.UUID
		if err := rowsInDB.Scan(&id); err != nil {
			t.Fatalf("leer butaca: %v", err)
		}
		result.seatIDs = append(result.seatIDs, id)
	}
	if err := rowsInDB.Err(); err != nil {
		t.Fatalf("leer butacas: %v", err)
	}
	return result
}

func (m butacaModule) propose(t *testing.T, setup fixture, seats ...uuid.UUID) (PurchaseReply, error) {
	t.Helper()
	return m.service.Propose(t.Context(), sale.Customer{InstallID: setup.install}, "", PurchaseInput{
		PerformanceID: setup.performanceID, SeatIDs: seats,
	})
}

func (m butacaModule) receiver(t *testing.T) http.Handler {
	t.Helper()
	receiver, err := sale.Receiver(m.db, slog.New(slog.DiscardHandler), "butaca", saletest.Secret,
		sale.Handlers{
			sale.PaymentPaid:         MarkPaid,
			"payment.closed_outside": MarkClosedOutside,
		})
	if err != nil {
		t.Fatalf("crear receptor: %v", err)
	}
	return receiver
}

func (m butacaModule) paid(t *testing.T, receiver http.Handler, eventID string, install uuid.UUID, orderID uuid.UUID, point *sale.Point) uuid.UUID {
	t.Helper()
	paymentID := uuid.New()
	data := sale.Payment{
		InstallID: install, PaymentID: paymentID, AmountCents: 1, Point: point,
		Metadata: map[string]string{"order_id": orderID.String()},
	}
	if status := saletest.SendEvent(t, receiver, eventID, sale.PaymentPaid, data); status != http.StatusNoContent {
		t.Fatalf("evento de pago: HTTP %d", status)
	}
	return paymentID
}

func (m butacaModule) expireClaim(t *testing.T, setup fixture, order uuid.UUID) {
	t.Helper()
	if _, err := m.db.Exec(t.Context(), `
		UPDATE seat_claims SET until = now() - interval '1 second'
		WHERE install_id = $1 AND performance_id = $2 AND order_id = $3`,
		setup.install, setup.performanceID, order); err != nil {
		t.Fatalf("vencer el apartado: %v", err)
	}
}

func TestScreensRenderWithoutAPrivateSession(t *testing.T) {
	m := newButacaModule(t)
	for _, path := range []string{"/", "/panel", "/team"} {
		if response := m.do(http.MethodGet, path, ""); response.Code != http.StatusOK {
			t.Errorf("%s: HTTP %d", path, response.Code)
		}
	}
}

func TestInvalidSelectionsAreClientErrors(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	seat := setup.seatIDs[0]
	cases := []struct {
		name    string
		install uuid.UUID
		input   PurchaseInput
	}{
		{
			name:    "instalación nula",
			install: uuid.Nil,
			input:   PurchaseInput{PerformanceID: setup.performanceID, SeatIDs: []uuid.UUID{seat}},
		},
		{
			name:    "función nula",
			install: setup.install,
			input:   PurchaseInput{SeatIDs: []uuid.UUID{seat}},
		},
		{
			name:    "butaca nula",
			install: setup.install,
			input:   PurchaseInput{PerformanceID: setup.performanceID, SeatIDs: []uuid.UUID{uuid.Nil}},
		},
		{
			name:    "butaca repetida",
			install: setup.install,
			input:   PurchaseInput{PerformanceID: setup.performanceID, SeatIDs: []uuid.UUID{seat, seat}},
		},
		{
			name:    "butacas y cantidad",
			install: setup.install,
			input:   PurchaseInput{PerformanceID: setup.performanceID, SeatIDs: []uuid.UUID{seat}, Quantity: 1},
		},
		{
			name:    "ninguna selección",
			install: setup.install,
			input:   PurchaseInput{PerformanceID: setup.performanceID},
		},
		{
			name:    "cantidad negativa",
			install: setup.install,
			input:   PurchaseInput{PerformanceID: setup.performanceID, Quantity: -1},
		},
		{
			name:    "cantidad en sala con butacas",
			install: setup.install,
			input:   PurchaseInput{PerformanceID: setup.performanceID, Quantity: 1},
		},
		{
			name:    "butaca ajena a la función",
			install: setup.install,
			input:   PurchaseInput{PerformanceID: setup.performanceID, SeatIDs: []uuid.UUID{uuid.New()}},
		},
	}
	for _, one := range cases {
		t.Run(one.name, func(t *testing.T) {
			_, err := m.service.Propose(t.Context(), sale.Customer{InstallID: one.install}, "", one.input)
			if err == nil || err.Error() != "Revisa lo que elegiste." {
				t.Fatalf("error %v; esperaba una selección inválida", err)
			}
		})
	}
	if _, err := m.db.Exec(t.Context(), `DELETE FROM prices WHERE install_id = $1 AND performance_id = $2`,
		setup.install, setup.performanceID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.propose(t, setup, seat); err == nil || err.Error() != "Revisa lo que elegiste." {
		t.Fatalf("zona sin precio: error %v; esperaba una selección inválida", err)
	}

	m.core.OpenAsCustomer(&sale.Customer{InstallID: setup.install})
	body, err := json.Marshal(PurchaseInput{
		PerformanceID: setup.performanceID,
		SeatIDs:       []uuid.UUID{uuid.Nil},
	})
	if err != nil {
		t.Fatal(err)
	}
	response := m.do(http.MethodPost, "/api/orders", string(body))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "Revisa lo que elegiste.") {
		t.Fatalf("selección inválida: HTTP %d, cuerpo %s", response.Code, response.Body.String())
	}
}

func TestOrderTicketsIncludeZoneName(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.paid(t, m.receiver(t), "event-zone-name", setup.install, order.OrderID, nil)
	orders, err := m.service.myOrders(t.Context(), setup.install, []string{order.OrderToken})
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 || len(orders[0].Tickets) != 1 {
		t.Fatalf("pedidos recuperados: %d", len(orders))
	}
	data, err := json.Marshal(orders[0].Tickets[0])
	if err != nil {
		t.Fatal(err)
	}
	var ticket map[string]any
	if err := json.Unmarshal(data, &ticket); err != nil {
		t.Fatal(err)
	}
	if ticket["zone_name"] != "Zona 1" {
		t.Fatalf("nombre de zona %v; esperaba Zona 1", ticket["zone_name"])
	}
}

func TestMyOrdersHidesRefundRequestedTickets(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE orders SET status = 'paid', needs_seat = true, paid_amount_cents = 1,
			payment_id = $3, paid_at = now()
		WHERE install_id = $1 AND id = $2`, setup.install, order.OrderID, uuid.New()); err != nil {
		t.Fatal(err)
	}
	if err := m.service.requestRefund(t.Context(), setup.install, order.OrderID); err != nil {
		t.Fatal(err)
	}
	orders, err := m.service.myOrders(t.Context(), setup.install, []string{order.OrderToken})
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 {
		t.Fatalf("pedidos recuperados con devolución pendiente: %d", len(orders))
	}
	if len(orders[0].Tickets) != 0 {
		t.Fatalf("la compra con devolución pendiente mostró %d boletos", len(orders[0].Tickets))
	}
	encoded, err := json.Marshal(orders[0])
	if err != nil {
		t.Fatal(err)
	}
	var customerOrder struct {
		RefundRequested bool `json:"refund_requested"`
	}
	if err := json.Unmarshal(encoded, &customerOrder); err != nil {
		t.Fatal(err)
	}
	if !customerOrder.RefundRequested {
		t.Fatal("no mostró la devolución pendiente al público")
	}
}

func TestMyOrdersShowsRecordedRefundWithoutTickets(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.paid(t, m.receiver(t), "event-recorded-refund", setup.install, order.OrderID, nil)
	if _, err := m.db.Exec(t.Context(), `
		UPDATE performances SET status = 'cancelled'
		WHERE install_id = $1 AND id = $2`, setup.install, setup.performanceID); err != nil {
		t.Fatal(err)
	}
	if err := m.service.markRefunded(t.Context(), setup.install, order.OrderID); err != nil {
		t.Fatal(err)
	}

	orders, err := m.service.myOrders(t.Context(), setup.install, []string{order.OrderToken})
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 1 || len(orders[0].Tickets) != 0 {
		t.Fatalf("pedido devuelto recuperado con boletos: pedidos=%d", len(orders))
	}
	encoded, err := json.Marshal(orders[0])
	if err != nil {
		t.Fatal(err)
	}
	var customerOrder map[string]any
	if err := json.Unmarshal(encoded, &customerOrder); err != nil {
		t.Fatal(err)
	}
	if customerOrder["refunded"] != true {
		t.Fatalf("el pedido no indicó la devolución registrada: %v", customerOrder["refunded"])
	}
}

func TestConcurrentPurchasesForOneSeatHaveOneWinner(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	var group sync.WaitGroup
	errorsFound := make(chan error, 2)
	for range 2 {
		group.Add(1)
		go func() {
			defer group.Done()
			_, err := m.service.Propose(t.Context(), sale.Customer{InstallID: setup.install}, "", PurchaseInput{
				PerformanceID: setup.performanceID, SeatIDs: setup.seatIDs,
			})
			errorsFound <- err
		}()
	}
	group.Wait()
	close(errorsFound)
	winners, unavailable := 0, 0
	for err := range errorsFound {
		switch {
		case err == nil:
			winners++
		case errors.Is(err, ErrSeatUnavailable):
			unavailable++
		default:
			t.Fatalf("compra concurrente: %v", err)
		}
	}
	if winners != 1 || unavailable != 1 {
		t.Fatalf("ganadores %d, butacas en conflicto %d", winners, unavailable)
	}
	var count int
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM seat_claims WHERE install_id = $1 AND performance_id = $2`,
		setup.install, setup.performanceID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("apartados %d: %v", count, err)
	}
}

func TestExpiredSeatClaimCanBeReused(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	first, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.expireClaim(t, setup, first.OrderID)
	second, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatalf("reutilizar apartado vencido: %v", err)
	}
	var owner uuid.UUID
	var held bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT order_id, until > now() FROM seat_claims
		WHERE install_id = $1 AND performance_id = $2 AND seat_id = $3`,
		setup.install, setup.performanceID, setup.seatIDs[0]).Scan(&owner, &held); err != nil {
		t.Fatal(err)
	}
	if owner != second.OrderID || !held {
		t.Fatal("el apartado vigente no pertenece al pedido nuevo")
	}
}

func TestSaleRejectionReleasesTheSeatClaim(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	m.core.Reject("El cobro no se pudo preparar.")
	if _, err := m.propose(t, setup, setup.seatIDs[0]); err == nil {
		t.Fatal("aceptó una propuesta rechazada por SALE")
	}
	for _, table := range []string{"orders", "tickets", "seat_claims"} {
		var count int
		if err := m.db.QueryRow(t.Context(), "SELECT count(*) FROM "+table+" WHERE install_id = $1", setup.install).Scan(&count); err != nil || count != 0 {
			t.Errorf("quedaron %d filas en %s: %v", count, table, err)
		}
	}
}

func TestProposalIDPersistenceFailureStillReturnsCheckout(t *testing.T) {
	for _, screen := range []string{"customer", "team"} {
		t.Run(screen, func(t *testing.T) {
			m := newButacaModule(t)
			setup := newFixture(t, m, []string{"1"}, 2500)
			if _, err := m.db.Exec(t.Context(), `
				CREATE FUNCTION reject_proposal_id_update() RETURNS trigger
				LANGUAGE plpgsql AS $$
				BEGIN
					RAISE EXCEPTION 'proposal persistence unavailable';
				END;
				$$;
				CREATE TRIGGER reject_proposal_id_update
				BEFORE UPDATE OF proposal_id ON orders
				FOR EACH ROW WHEN (NEW.proposal_id IS DISTINCT FROM OLD.proposal_id)
				EXECUTE FUNCTION reject_proposal_id_update();`); err != nil {
				t.Fatal(err)
			}

			var proposalID string
			if screen == "customer" {
				reply, err := m.propose(t, setup, setup.seatIDs[0])
				if err != nil {
					t.Fatal(err)
				}
				proposalID = reply.ProposalID
			} else {
				team := sale.Team{
					InstallID: setup.install,
					Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
					Member:    sale.Member{ID: "equipo"},
				}
				input := quotedTeamOrder(t, m.service, team, TeamOrderInput{
					PerformanceID: setup.performanceID,
					Seats:         []TeamSeatInput{{SeatID: setup.seatIDs[0]}},
				})
				reply, err := m.service.ProposeTeam(t.Context(), team, "", input)
				if err != nil {
					t.Fatal(err)
				}
				proposalID = reply.ProposalID
			}
			if proposalID == "" || len(m.core.Proposals()) != 1 {
				t.Fatal("no devolvió la propuesta aceptada por SALE")
			}
			var orders, claims int
			if err := m.db.QueryRow(t.Context(), `
				SELECT (SELECT count(*) FROM orders WHERE install_id = $1),
					(SELECT count(*) FROM seat_claims WHERE install_id = $1)`,
				setup.install).Scan(&orders, &claims); err != nil || orders != 1 || claims != 1 {
				t.Fatalf("pedido aceptado por SALE: pedidos=%d apartados=%d, %v", orders, claims, err)
			}
		})
	}
}

func TestLatePaymentReclaimsFreeSeatOrMarksNeedsSeat(t *testing.T) {
	t.Run("libre", func(t *testing.T) {
		m := newButacaModule(t)
		setup := newFixture(t, m, []string{"1"}, 2500)
		order, err := m.propose(t, setup, setup.seatIDs[0])
		if err != nil {
			t.Fatal(err)
		}
		m.expireClaim(t, setup, order.OrderID)
		point := &sale.Point{ID: uuid.New(), Name: "Punto de prueba"}
		paymentID := m.paid(t, m.receiver(t), "event-free", setup.install, order.OrderID, point)
		var status string
		var paidAmount int64
		var hasSeat bool
		var permanent bool
		var savedPayment uuid.UUID
		if err := m.db.QueryRow(t.Context(), `
			SELECT o.status, o.paid_amount_cents, t.seat_id IS NOT NULL, claim.until IS NULL, o.payment_id
			FROM orders o
			JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
			JOIN seat_claims claim ON claim.install_id = t.install_id AND claim.order_id = o.id AND claim.seat_id = t.seat_id
			WHERE o.install_id = $1 AND o.id = $2`,
			setup.install, order.OrderID).Scan(&status, &paidAmount, &hasSeat, &permanent, &savedPayment); err != nil {
			t.Fatal(err)
		}
		if status != "paid" || paidAmount != 1 || !hasSeat || !permanent || savedPayment != paymentID {
			t.Fatal("el pago tardío no conservó el asiento libre")
		}
		var points int
		if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM points WHERE install_id = $1 AND point_id = $2`,
			setup.install, point.ID).Scan(&points); err != nil || points != 1 {
			t.Fatalf("no guardó el punto del pago: %v", err)
		}
	})

	t.Run("ocupada", func(t *testing.T) {
		m := newButacaModule(t)
		setup := newFixture(t, m, []string{"1"}, 2500)
		first, err := m.propose(t, setup, setup.seatIDs[0])
		if err != nil {
			t.Fatal(err)
		}
		m.expireClaim(t, setup, first.OrderID)
		second, err := m.propose(t, setup, setup.seatIDs[0])
		if err != nil {
			t.Fatalf("segunda compra: %v", err)
		}
		m.paid(t, m.receiver(t), "event-occupied", setup.install, first.OrderID, nil)
		var firstStatus string
		var firstNeedsSeat bool
		var firstHasSeat bool
		if err := m.db.QueryRow(t.Context(), `
			SELECT o.status, o.needs_seat, t.seat_id IS NOT NULL
			FROM orders o JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
			WHERE o.install_id = $1 AND o.id = $2`, setup.install, first.OrderID).Scan(&firstStatus, &firstNeedsSeat, &firstHasSeat); err != nil {
			t.Fatal(err)
		}
		var claimOwner uuid.UUID
		if err := m.db.QueryRow(t.Context(), `
			SELECT order_id FROM seat_claims
			WHERE install_id = $1 AND performance_id = $2 AND seat_id = $3`,
			setup.install, setup.performanceID, setup.seatIDs[0]).Scan(&claimOwner); err != nil {
			t.Fatal(err)
		}
		if firstStatus != "paid" || !firstNeedsSeat || firstHasSeat || claimOwner != second.OrderID {
			t.Fatal("el pago tardío desplazó la compra vigente")
		}
	})
}

func TestPaidEventsAreIdempotentAndInstallationScoped(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	receiver := m.receiver(t)
	missingOrder := sale.Payment{InstallID: setup.install, PaymentID: uuid.New(), AmountCents: 1}
	if status := saletest.SendEvent(t, receiver, "event-without-order", sale.PaymentPaid, missingOrder); status != http.StatusNoContent {
		t.Fatalf("evento sin pedido: HTTP %d", status)
	}
	var status string
	if err := m.db.QueryRow(t.Context(), `SELECT status FROM orders WHERE install_id = $1 AND id = $2`,
		setup.install, order.OrderID).Scan(&status); err != nil || status != "held" {
		t.Fatalf("un evento sin order_id cambió el pedido: %v", err)
	}
	m.paid(t, receiver, "event-other-install", uuid.New(), order.OrderID, &sale.Point{ID: uuid.New(), Name: "Otro QR"})
	if err := m.db.QueryRow(t.Context(), `SELECT status FROM orders WHERE install_id = $1 AND id = $2`,
		setup.install, order.OrderID).Scan(&status); err != nil || status != "held" {
		t.Fatalf("otro comercio cambió el pedido: %v", err)
	}
	var receivedPoints int
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM points WHERE install_id = $1`, setup.install).Scan(&receivedPoints); err != nil || receivedPoints != 0 {
		t.Fatalf("otro comercio guardó su punto: %v", err)
	}
	paymentID := uuid.New()
	payment := sale.Payment{
		InstallID: setup.install, PaymentID: paymentID, AmountCents: 1,
		Metadata: map[string]string{"order_id": order.OrderID.String()},
	}
	for range 2 {
		if result := saletest.SendEvent(t, receiver, "event-paid-once", sale.PaymentPaid, payment); result != http.StatusNoContent {
			t.Fatalf("evento repetido: HTTP %d", result)
		}
	}
	var savedPayment uuid.UUID
	if err := m.db.QueryRow(t.Context(), `SELECT status, payment_id FROM orders WHERE install_id = $1 AND id = $2`,
		setup.install, order.OrderID).Scan(&status, &savedPayment); err != nil || status != "paid" || savedPayment != paymentID {
		t.Fatalf("el pago no se guardó una vez: %v", err)
	}
	var eventCount int
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM received_events WHERE module = 'butaca' AND event_id = 'event-paid-once'`).Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("eventos guardados %d: %v", eventCount, err)
	}
}

func TestPurchaseUsesSavedPricesAndEnforcesTicketAndOrderCaps(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"11111111111"}, 275)
	if _, err := m.propose(t, setup, setup.seatIDs[:10]...); err != nil {
		t.Fatal(err)
	}
	proposals := m.core.Proposals()
	if len(proposals) != 1 || proposals[0].AmountCents != 2750 {
		t.Fatalf("la propuesta no sumó los precios guardados en centavos")
	}
	if _, err := m.propose(t, setup, setup.seatIDs...); !errors.Is(err, ErrTooManyTickets) {
		t.Fatalf("aceptó 11 boletos: %v", err)
	}
	if got := len(m.core.Proposals()); got != 1 {
		t.Fatalf("mandó %d propuestas a SALE", got)
	}
	tooExpensive := newFixture(t, m, []string{"11111111111"}, 5_000_000)
	if _, err := m.propose(t, tooExpensive, tooExpensive.seatIDs[0], tooExpensive.seatIDs[1]); !errors.Is(err, ErrTotalTooHigh) {
		t.Fatalf("aceptó un pedido arriba de $50,000: %v", err)
	}
	if got := len(m.core.Proposals()); got != 1 {
		t.Fatalf("mandó a SALE un pedido arriba del tope: %d", got)
	}
}

func TestGeneralAdmissionUsesServerChosenSeats(t *testing.T) {
	m := newButacaModule(t)
	install := uuid.New()
	hallID, err := m.service.saveHall(t.Context(), install, HallInput{
		Name: "Cupo general", Type: "general", Capacity: 3,
	}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	showID, err := m.service.addShow(t.Context(), install, ShowInput{Title: "Concierto"})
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
		Prices:   map[int]int64{1: 700},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.service.Propose(t.Context(), sale.Customer{InstallID: install}, "", PurchaseInput{
		PerformanceID: performanceID, SeatIDs: []uuid.UUID{uuid.New()},
	}); err == nil || err.Error() != "Revisa lo que elegiste." {
		t.Fatalf("butacas en cupo general: error %v; esperaba una selección inválida", err)
	}
	reply, err := m.service.Propose(t.Context(), sale.Customer{InstallID: install}, "", PurchaseInput{
		PerformanceID: performanceID, Quantity: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	var tickets, seats int
	if err := m.db.QueryRow(t.Context(), `
		SELECT count(*), count(DISTINCT seat_id)
		FROM tickets WHERE install_id = $1 AND order_id = $2`, install, reply.OrderID).Scan(&tickets, &seats); err != nil {
		t.Fatal(err)
	}
	if tickets != 2 || seats != 2 {
		t.Fatalf("boletos %d, lugares distintos %d", tickets, seats)
	}
	proposals := m.core.Proposals()
	if len(proposals) != 1 || proposals[0].AmountCents != 1400 {
		t.Fatal("el total no salió de los precios guardados")
	}
}

func TestPublicAvailabilityExcludesSeatsWithoutAZonePrice(t *testing.T) {
	m := newButacaModule(t)
	seated := newFixture(t, m, []string{"12"}, 700)
	if _, err := m.db.Exec(t.Context(), `
		DELETE FROM prices WHERE install_id = $1 AND performance_id = $2 AND zone_number = 2`,
		seated.install, seated.performanceID); err != nil {
		t.Fatal(err)
	}
	seatedMap, err := m.service.performanceMap(t.Context(), seated.install, seated.performanceID)
	if err != nil {
		t.Fatal(err)
	}
	if seatedMap.Available != 1 || len(seatedMap.Rows) != 1 || len(seatedMap.Rows[0].Cells) != 2 {
		t.Fatalf("disponibilidad del mapa con zona sin precio: %+v", seatedMap)
	}
	if !seatedMap.Rows[0].Cells[0].Available || seatedMap.Rows[0].Cells[1].Available {
		t.Fatal("la butaca de la zona sin precio quedó disponible")
	}
	performances, err := m.service.publicPerformances(t.Context(), seated.install)
	if err != nil {
		t.Fatal(err)
	}
	if len(performances) != 1 || performances[0].Available != 1 {
		t.Fatalf("disponibilidad de la cartelera: %+v", performances)
	}

	install := uuid.New()
	hallID, err := m.service.saveHall(t.Context(), install, HallInput{
		Name: "Cupo sin precio", Type: "general", Capacity: 2,
	}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	showID, err := m.service.addShow(t.Context(), install, ShowInput{Title: "Función sin precio"})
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
		Prices:   map[int]int64{1: 700},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(),
		`INSERT INTO zones (install_id, hall_id, zone_number, name) VALUES ($1, $2, 2, 'Zona 2')`,
		install, hallID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE seats SET zone_number = 2
		WHERE install_id = $1 AND hall_id = $2 AND seat_number = 2`,
		install, hallID); err != nil {
		t.Fatal(err)
	}
	generalMap, err := m.service.performanceMap(t.Context(), install, performanceID)
	if err != nil {
		t.Fatal(err)
	}
	performances, err = m.service.publicPerformances(t.Context(), install)
	if err != nil {
		t.Fatal(err)
	}
	if generalMap.Available != 1 || len(performances) != 1 || performances[0].Available != 1 {
		t.Fatalf("disponibilidad de cupo general con una zona sin precio: mapa %+v, cartelera %+v", generalMap, performances)
	}
	if _, err := m.service.Propose(t.Context(), sale.Customer{InstallID: install}, "", PurchaseInput{
		PerformanceID: performanceID, Quantity: 2,
	}); !errors.Is(err, ErrSeatUnavailable) {
		t.Fatalf("cupo general eligió lugares sin precio: %v", err)
	}
	if _, err := m.service.Propose(t.Context(), sale.Customer{InstallID: install}, "", PurchaseInput{
		PerformanceID: performanceID, Quantity: 1,
	}); err != nil {
		t.Fatalf("no pudo vender el lugar con precio: %v", err)
	}
}

func TestPaidHallCannotBeEditedButCanBeDuplicated(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.paid(t, m.receiver(t), "event-hall-sold", setup.install, order.OrderID, nil)
	_, err = m.service.saveHall(t.Context(), setup.install, HallInput{
		Name: "Sala modificada", Type: "seated", Rows: []string{"1"}, Zones: map[int]string{1: "Zona 1"},
	}, setup.hallID)
	if !errors.Is(err, ErrHallSold) {
		t.Fatalf("permitió editar una sala con venta: %v", err)
	}
	duplicate, err := m.service.duplicateHall(t.Context(), setup.install, setup.hallID, "Sala duplicada")
	if err != nil || duplicate == setup.hallID {
		t.Fatalf("no duplicó la sala vendida: %v", err)
	}
}

func TestMyOrdersRequiresCustomerAndUsesItsInstallation(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(MyOrdersInput{Tokens: []string{order.OrderToken}})
	if err != nil {
		t.Fatal(err)
	}

	m.core.OpenAsCustomer(nil)
	response := m.do(http.MethodPost, "/api/my-orders?install_id="+setup.install.String(), string(body))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("sin sesión customer devolvió HTTP %d", response.Code)
	}

	m.core.OpenAsCustomer(&sale.Customer{InstallID: uuid.New()})
	response = m.do(http.MethodPost, "/api/my-orders?install_id="+setup.install.String(), string(body))
	if response.Code != http.StatusOK {
		t.Fatalf("my-orders: HTTP %d", response.Code)
	}
	var result struct {
		Orders []OrderView `json:"orders"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Orders) != 0 {
		t.Fatal("un token ajeno reveló un pedido")
	}
}

func TestMerchantRoutesUseTheSessionInstallationOnEveryRequest(t *testing.T) {
	m := newButacaModule(t)
	own := newFixture(t, m, []string{"1"}, 2500)
	other := newFixture(t, m, []string{"1"}, 2500)
	m.core.SignIn(&sale.Merchant{InstallID: own.install})
	response := m.do(http.MethodGet, "/api/panel", "")
	if response.Code != http.StatusOK {
		t.Fatalf("panel del dueño: HTTP %d", response.Code)
	}
	var panel PanelData
	if err := json.Unmarshal(response.Body.Bytes(), &panel); err != nil {
		t.Fatal(err)
	}
	if len(panel.Halls) != 1 || panel.Halls[0].ID != own.hallID || panel.Halls[0].ID == other.hallID {
		t.Fatal("el panel mostró datos de otra instalación")
	}
	m.core.SignIn(nil)
	if response := m.do(http.MethodGet, "/api/panel", ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("el pase revocado siguió leyendo el panel: HTTP %d", response.Code)
	}
	if response := m.do(http.MethodPost, "/api/panel/settings", `{"time_zone":"America/Mexico_City"}`); response.Code != http.StatusUnauthorized {
		t.Fatalf("el pase revocado siguió cambiando la configuración: HTTP %d", response.Code)
	}
	var settings int
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM settings WHERE install_id = $1`, own.install).Scan(&settings); err != nil || settings != 0 {
		t.Fatalf("un pase revocado guardó configuración: %v", err)
	}
}

func TestCustomerSessionStoresObservedPointForItsInstallation(t *testing.T) {
	m := newButacaModule(t)
	install, pointID := uuid.New(), uuid.New()
	m.core.OpenAsCustomer(&sale.Customer{
		InstallID: install,
		Point:     sale.Point{ID: pointID, Name: "QR de prueba"},
	})
	response := m.do(http.MethodGet, "/api/customer/session", "")
	if response.Code != http.StatusOK {
		t.Fatalf("sesión customer: HTTP %d", response.Code)
	}
	var points int
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM points WHERE install_id = $1 AND point_id = $2`,
		install, pointID).Scan(&points); err != nil || points != 1 {
		t.Fatalf("no guardó el QR observado: %v", err)
	}
}
