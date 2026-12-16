package butaca

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"modulo/kit/sale"
	"modulo/kit/saletest"
)

func TestTeamOrderQuotesDiscountAndScopesSalesToItsPoint(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"11"}, 10_050)
	discountID, err := m.service.saveDiscount(t.Context(), setup.install,
		DiscountInput{Name: "Estudiante", Percent: 33}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	pointID := uuid.New()
	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: pointID, Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo-a"},
	})
	input := teamOrderRequest{
		PerformanceID: setup.performanceID,
		Seats: []teamSeatRequest{{
			SeatID: setup.seatIDs[0], DiscountID: discountID,
		}},
	}
	response := requestTeam(t, m, http.MethodGet, "/api/team/session", "")
	if response.Code != http.StatusOK {
		t.Fatalf("abrir taquilla: HTTP %d", response.Code)
	}
	var savedPoints int
	if err := m.db.QueryRow(t.Context(), `
		SELECT count(*) FROM points WHERE install_id = $1 AND point_id = $2`,
		setup.install, pointID).Scan(&savedPoints); err != nil || savedPoints != 1 {
		t.Fatalf("no guardó el punto: %d, %v", savedPoints, err)
	}
	response = requestTeam(t, m, http.MethodPost, "/api/team/quote", marshalTeamOrder(t, input))
	if response.Code != http.StatusOK {
		t.Fatalf("cotizar en taquilla: HTTP %d, %s", response.Code, response.Body.String())
	}
	var quote struct {
		TotalCents int64 `json:"total_cents"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &quote); err != nil || quote.TotalCents != 6734 {
		t.Fatalf("cotización: %d centavos, %v; esperaba 6734", quote.TotalCents, err)
	}
	input.QuotedTotalCents = quote.TotalCents
	response = requestTeam(t, m, http.MethodPost, "/api/team/orders", marshalTeamOrder(t, input))
	if response.Code != http.StatusCreated {
		t.Fatalf("proponer en taquilla: HTTP %d, %s", response.Code, response.Body.String())
	}
	var orderReply struct {
		Folio      string `json:"folio"`
		ProposalID string `json:"proposal_id"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &orderReply); err != nil || orderReply.Folio == "" || orderReply.ProposalID == "" {
		t.Fatalf("respuesta de taquilla: %v", err)
	}
	proposals := m.core.Proposals()
	if len(proposals) != 1 || proposals[0].Screen != sale.TeamScreen || proposals[0].AmountCents != 6734 {
		t.Fatalf("propuesta de taquilla: %+v", proposals)
	}
	var orderID uuid.UUID
	var channel, memberID string
	var savedPoint uuid.UUID
	var total int64
	if err := m.db.QueryRow(t.Context(), `
		SELECT id, channel, member_id, point_id, total_cents
		FROM orders WHERE install_id = $1 AND folio = $2`,
		setup.install, orderReply.Folio).Scan(&orderID, &channel, &memberID, &savedPoint, &total); err != nil {
		t.Fatal(err)
	}
	if channel != "team" || memberID != "equipo-a" || savedPoint != pointID || total != 6734 {
		t.Fatalf("pedido: channel=%q member=%q point=%s total=%d", channel, memberID, savedPoint, total)
	}
	var base, price int64
	var name string
	var percent int
	if err := m.db.QueryRow(t.Context(), `
		SELECT base_price_cents, price_cents, discount_name, discount_percent
		FROM tickets WHERE install_id = $1 AND order_id = $2`,
		setup.install, orderID).Scan(&base, &price, &name, &percent); err != nil {
		t.Fatal(err)
	}
	if base != 10_050 || price != 6_734 || name != "Estudiante" || percent != 33 {
		t.Fatalf("boleto team: base=%d precio=%d descuento=%q porcentaje=%d", base, price, name, percent)
	}
	response = requestTeam(t, m, http.MethodGet, "/api/team/sales", "")
	if response.Code != http.StatusOK {
		t.Fatalf("ventas de hoy: HTTP %d, %s", response.Code, response.Body.String())
	}
	var sales TeamSalesReply
	if err := json.Unmarshal(response.Body.Bytes(), &sales); err != nil || len(sales.Sales) != 1 || sales.More ||
		sales.Sales[0].Folio != orderReply.Folio || sales.Sales[0].TotalCents != 6734 ||
		sales.Sales[0].ProposalID != orderReply.ProposalID || sales.Sales[0].Status != "held" ||
		sales.Sales[0].TicketCount != 1 {
		t.Fatalf("ventas del punto: %+v, %v", sales, err)
	}
	otherPoint := uuid.New()
	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: otherPoint, Name: "Otra taquilla"},
		Member:    sale.Member{ID: "equipo-b"},
	})
	otherInput := teamOrderRequest{
		PerformanceID: setup.performanceID,
		Seats:         []teamSeatRequest{{SeatID: setup.seatIDs[1]}},
	}
	otherInput = quoteTeamRequest(t, m, otherInput)
	response = requestTeam(t, m, http.MethodPost, "/api/team/orders", marshalTeamOrder(t, otherInput))
	if response.Code != http.StatusCreated {
		t.Fatalf("segunda venta: HTTP %d, %s", response.Code, response.Body.String())
	}
	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: pointID, Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo-a"},
	})
	response = requestTeam(t, m, http.MethodGet, "/api/team/sales", "")
	if response.Code != http.StatusOK {
		t.Fatalf("ventas del primer punto: HTTP %d", response.Code)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &sales); err != nil || len(sales.Sales) != 1 || sales.More ||
		sales.Sales[0].Folio != orderReply.Folio {
		t.Fatalf("la taquilla vio ventas de otro QR: %+v, %v", sales, err)
	}
}

func TestTeamOrderRejectsAChangedQuoteWithoutReservingSeats(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	discountID, err := m.service.saveDiscount(t.Context(), setup.install,
		DiscountInput{Name: "Estudiante", Percent: 50}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	})
	input := teamOrderRequest{
		PerformanceID: setup.performanceID,
		Seats:         []teamSeatRequest{{SeatID: setup.seatIDs[0], DiscountID: discountID}},
	}
	response := requestTeam(t, m, http.MethodPost, "/api/team/quote", marshalTeamOrder(t, input))
	if response.Code != http.StatusOK {
		t.Fatalf("cotizar pedido: HTTP %d, %s", response.Code, response.Body.String())
	}
	var quote TeamQuote
	if err := json.Unmarshal(response.Body.Bytes(), &quote); err != nil || quote.TotalCents != 1250 {
		t.Fatalf("cotización original: %+v, %v", quote, err)
	}
	input.QuotedTotalCents = quote.TotalCents
	if _, err := m.service.saveDiscount(t.Context(), setup.install,
		DiscountInput{Name: "Estudiante", Percent: 25}, discountID); err != nil {
		t.Fatal(err)
	}

	response = requestTeam(t, m, http.MethodPost, "/api/team/orders", marshalTeamOrder(t, input))
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), ErrTeamQuoteChanged.Error()) {
		t.Fatalf("aceptó una cotización vieja: HTTP %d, %s", response.Code, response.Body.String())
	}
	var orders, tickets, claims int
	if err := m.db.QueryRow(t.Context(), `
		SELECT
			(SELECT count(*) FROM orders WHERE install_id = $1),
			(SELECT count(*) FROM tickets WHERE install_id = $1),
			(SELECT count(*) FROM seat_claims WHERE install_id = $1)`, setup.install).
		Scan(&orders, &tickets, &claims); err != nil {
		t.Fatal(err)
	}
	if orders != 0 || tickets != 0 || claims != 0 || len(m.core.Proposals()) != 0 {
		t.Fatalf("la cotización vieja dejó datos: pedidos=%d boletos=%d apartados=%d propuestas=%d",
			orders, tickets, claims, len(m.core.Proposals()))
	}
}

func TestTeamQuoteRejectsInactiveAndOtherInstallDiscounts(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	inactiveID, err := m.service.saveDiscount(t.Context(), setup.install,
		DiscountInput{Name: "Inactivo", Percent: 25}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.service.setDiscountActive(t.Context(), setup.install, inactiveID, false); err != nil {
		t.Fatal(err)
	}
	otherID, err := m.service.saveDiscount(t.Context(), uuid.New(),
		DiscountInput{Name: "Ajeno", Percent: 50}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	})
	for _, discountID := range []uuid.UUID{inactiveID, otherID} {
		body := marshalTeamOrder(t, teamOrderRequest{
			PerformanceID: setup.performanceID,
			Seats:         []teamSeatRequest{{SeatID: setup.seatIDs[0], DiscountID: discountID}},
		})
		response := requestTeam(t, m, http.MethodPost, "/api/team/quote", body)
		if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), ErrInvalidSelection.Error()) {
			t.Fatalf("aceptó descuento inactivo o ajeno: HTTP %d, %s", response.Code, response.Body.String())
		}
	}
}

func TestCustomerOrderCannotApplyTeamDiscount(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	discountID, err := m.service.saveDiscount(t.Context(), setup.install,
		DiscountInput{Name: "Equipo", Percent: 99}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	m.core.OpenAsCustomer(&sale.Customer{InstallID: setup.install})
	body, err := json.Marshal(struct {
		PerformanceID uuid.UUID   `json:"performance_id"`
		SeatIDs       []uuid.UUID `json:"seat_ids"`
		DiscountID    uuid.UUID   `json:"discount_id"`
	}{
		PerformanceID: setup.performanceID,
		SeatIDs:       []uuid.UUID{setup.seatIDs[0]},
		DiscountID:    discountID,
	})
	if err != nil {
		t.Fatal(err)
	}
	response := m.do(http.MethodPost, "/api/orders", string(body))
	if response.Code != http.StatusCreated {
		t.Fatalf("la compra pública no se preparó: HTTP %d, %s", response.Code, response.Body.String())
	}
	var order PurchaseReply
	if err := json.Unmarshal(response.Body.Bytes(), &order); err != nil {
		t.Fatal(err)
	}
	var total int64
	var discounted bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT o.total_cents, t.discount_id IS NOT NULL
		FROM orders o JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
		WHERE o.install_id = $1 AND o.id = $2`, setup.install, order.OrderID).Scan(&total, &discounted); err != nil {
		t.Fatal(err)
	}
	if total != 2500 || discounted {
		t.Fatalf("la compra pública aplicó un descuento: total=%d, con descuento=%t", total, discounted)
	}
}

func TestTeamDiscountedOneDollarSeatProposesOneCent(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 100)
	discountID, err := m.service.saveDiscount(t.Context(), setup.install,
		DiscountInput{Name: "Estudiante", Percent: 99}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	})
	input := teamOrderRequest{
		PerformanceID: setup.performanceID,
		Seats:         []teamSeatRequest{{SeatID: setup.seatIDs[0], DiscountID: discountID}},
	}
	input = quoteTeamRequest(t, m, input)
	response := requestTeam(t, m, http.MethodPost, "/api/team/orders", marshalTeamOrder(t, input))
	if response.Code != http.StatusCreated {
		t.Fatalf("no propuso el boleto de 1 centavo: HTTP %d, %s", response.Code, response.Body.String())
	}
	var orderReply struct {
		Folio string `json:"folio"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &orderReply); err != nil || orderReply.Folio == "" {
		t.Fatalf("respuesta de taquilla: %v", err)
	}
	proposals := m.core.Proposals()
	if len(proposals) != 1 || proposals[0].AmountCents != 1 {
		t.Fatalf("importe propuesto: %+v; esperaba 1 centavo", proposals)
	}
	var total int64
	if err := m.db.QueryRow(t.Context(), `
		SELECT total_cents FROM orders WHERE install_id = $1 AND folio = $2`,
		setup.install, orderReply.Folio).Scan(&total); err != nil || total != 1 {
		t.Fatalf("total guardado: %d, %v; esperaba 1 centavo", total, err)
	}
}

func TestTeamAppliesDiscountToGeneralAdmissionQuantity(t *testing.T) {
	m := newButacaModule(t)
	install := uuid.New()
	hallID, err := m.service.saveHall(t.Context(), install, HallInput{
		Name: "Cupo general", Type: "general", Capacity: 3,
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
		ShowID: showID, HallID: hallID, StartsAt: time.Now().Add(48 * time.Hour).In(location).Format("2006-01-02T15:04"),
		Prices: map[int]int64{1: 1000},
	})
	if err != nil {
		t.Fatal(err)
	}
	discountID, err := m.service.saveDiscount(t.Context(), install,
		DiscountInput{Name: "Estudiante", Percent: 50}, uuid.Nil)
	if err != nil {
		t.Fatal(err)
	}
	m.core.SignInTeam(&sale.Team{
		InstallID: install,
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	})
	input := teamOrderRequest{PerformanceID: performanceID, Quantity: 2, DiscountID: discountID}
	response := requestTeam(t, m, http.MethodPost, "/api/team/quote", marshalTeamOrder(t, input))
	if response.Code != http.StatusOK {
		t.Fatalf("cotizar cupo general: HTTP %d, %s", response.Code, response.Body.String())
	}
	var quote TeamQuote
	if err := json.Unmarshal(response.Body.Bytes(), &quote); err != nil || quote.TotalCents != 1000 || len(quote.Tickets) != 2 {
		t.Fatalf("cotización de cupo general: %+v, %v", quote, err)
	}
	input.QuotedTotalCents = quote.TotalCents
	response = requestTeam(t, m, http.MethodPost, "/api/team/orders", marshalTeamOrder(t, input))
	if response.Code != http.StatusCreated {
		t.Fatalf("proponer cupo general: HTTP %d, %s", response.Code, response.Body.String())
	}
	var order TeamOrderReply
	if err := json.Unmarshal(response.Body.Bytes(), &order); err != nil {
		t.Fatal(err)
	}
	var ticketCount int
	var discountedTotal int64
	var discountName string
	var discountPercent int
	if err := m.db.QueryRow(t.Context(), `
		SELECT count(*), sum(price_cents), min(discount_name), min(discount_percent)
		FROM tickets t JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
		WHERE o.install_id = $1 AND o.folio = $2`,
		install, order.Folio).Scan(&ticketCount, &discountedTotal, &discountName, &discountPercent); err != nil {
		t.Fatal(err)
	}
	if ticketCount != 2 || discountedTotal != 1000 || discountName != "Estudiante" || discountPercent != 50 {
		t.Fatalf("boletos de cupo general: cantidad=%d total=%d descuento=%q %d%%",
			ticketCount, discountedTotal, discountName, discountPercent)
	}
}

func TestTeamCanListPerformancesStartedWithinAnHour(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	if _, err := m.db.Exec(t.Context(), `
		UPDATE performances SET starts_at = now() - interval '59 minutes'
		WHERE install_id = $1 AND id = $2`, setup.install, setup.performanceID); err != nil {
		t.Fatal(err)
	}
	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	})
	response := requestTeam(t, m, http.MethodGet, "/api/team/performances", "")
	if response.Code != http.StatusOK {
		t.Fatalf("funciones de taquilla: HTTP %d, %s", response.Code, response.Body.String())
	}
	var result struct {
		Performances []PublicPerformance `json:"performances"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || len(result.Performances) != 1 ||
		result.Performances[0].ID != setup.performanceID {
		t.Fatalf("no mostró función iniciada hace menos de una hora: %+v, %v", result, err)
	}
	response = requestTeam(t, m, http.MethodGet, "/api/team/performances/"+setup.performanceID.String(), "")
	if response.Code != http.StatusOK {
		t.Fatalf("mapa de función recién iniciada: HTTP %d, %s", response.Code, response.Body.String())
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE performances SET starts_at = now() - interval '61 minutes'
		WHERE install_id = $1 AND id = $2`, setup.install, setup.performanceID); err != nil {
		t.Fatal(err)
	}
	response = requestTeam(t, m, http.MethodGet, "/api/team/performances", "")
	if response.Code != http.StatusOK {
		t.Fatalf("funciones vencidas: HTTP %d", response.Code)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || len(result.Performances) != 0 {
		t.Fatalf("mostró función que empezó hace más de una hora: %+v, %v", result, err)
	}
}

func TestPanelPerformanceMapUsesDoorWindow(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	if _, err := m.db.Exec(t.Context(), `
		UPDATE performances SET starts_at = now() - interval '2 hours'
		WHERE install_id = $1 AND id = $2`, setup.install, setup.performanceID); err != nil {
		t.Fatal(err)
	}

	m.core.SignIn(&sale.Merchant{InstallID: setup.install})
	response := m.do(http.MethodGet, "/api/panel/performances/"+setup.performanceID.String()+"/map", "")
	if response.Code != http.StatusOK {
		t.Fatalf("mapa del panel durante la puerta: HTTP %d, %s", response.Code, response.Body.String())
	}

	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	})
	response = requestTeam(t, m, http.MethodGet, "/api/team/performances/"+setup.performanceID.String(), "")
	if response.Code != http.StatusNotFound {
		t.Fatalf("el mapa de taquilla siguió abierto después de una hora: HTTP %d, %s", response.Code, response.Body.String())
	}
}

func TestTeamSalesDoNotExposeCustomerProposalsForResumption(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	point := sale.Point{ID: uuid.New(), Name: "Taquilla"}
	_, err := m.service.Propose(t.Context(), sale.Customer{
		InstallID: setup.install,
		Point:     point,
	}, "", PurchaseInput{
		PerformanceID: setup.performanceID,
		SeatIDs:       []uuid.UUID{setup.seatIDs[0]},
	})
	if err != nil {
		t.Fatal(err)
	}
	var channel string
	if err := m.db.QueryRow(t.Context(), `
		SELECT channel FROM orders WHERE install_id = $1 AND point_id = $2`,
		setup.install, point.ID).Scan(&channel); err != nil || channel != "customer" {
		t.Fatalf("pedido público en el punto: canal=%q, %v", channel, err)
	}

	sales, err := m.service.teamSales(t.Context(), setup.install, point.ID)
	if err != nil || len(sales.Sales) != 1 || sales.More {
		t.Fatalf("ventas del punto: %+v, %v", sales, err)
	}
	if sales.Sales[0].ProposalID != "" {
		t.Fatal("la taquilla recibió una propuesta creada desde customer para reanudarla")
	}
}

func TestTeamMemberIDIsStoredAsOpaqueText(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	team := sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
	}
	input := quotedTeamOrder(t, m.service, team, TeamOrderInput{
		PerformanceID: setup.performanceID,
		Seats:         []TeamSeatInput{{SeatID: setup.seatIDs[0]}},
	})
	if _, err := m.service.ProposeTeam(t.Context(), team, "", input); err != nil {
		t.Fatal(err)
	}
	var memberID string
	var isNull bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT coalesce(member_id, ''), member_id IS NULL
		FROM orders WHERE install_id = $1 AND channel = 'team'`,
		setup.install).Scan(&memberID, &isNull); err != nil {
		t.Fatal(err)
	}
	if memberID != "" || isNull {
		t.Fatal("no guardó el member.id opaco tal como lo entregó SALE")
	}
}

func TestExpiredTeamProposalIsNotOfferedForResumption(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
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
	var orderID uuid.UUID
	if err := m.db.QueryRow(t.Context(), `
		SELECT id FROM orders WHERE install_id = $1 AND folio = $2`,
		setup.install, reply.Folio).Scan(&orderID); err != nil {
		t.Fatal(err)
	}
	timeZoneSet := false
	for _, zone := range mexicoTimeZones {
		location, err := time.LoadLocation(zone)
		if err != nil {
			t.Fatal(err)
		}
		localNow := time.Now().In(location)
		if localNow.Hour() == 0 && localNow.Minute() < 11 {
			continue
		}
		if err := m.service.setTimeZone(t.Context(), setup.install, zone); err != nil {
			t.Fatal(err)
		}
		timeZoneSet = true
		break
	}
	if !timeZoneSet {
		t.Fatal("no se encontró una zona horaria con más de 11 minutos del inicio del día")
	}
	sales, err := m.service.teamSales(t.Context(), setup.install, team.Point.ID)
	if err != nil || len(sales.Sales) != 1 || sales.More || sales.Sales[0].ProposalID == "" {
		t.Fatalf("no ofreció una propuesta vigente: %+v, %v", sales, err)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE orders SET created_at = now() - interval '11 minutes'
		WHERE install_id = $1 AND id = $2`, setup.install, orderID); err != nil {
		t.Fatal(err)
	}
	var claimActive bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT until > now() FROM seat_claims WHERE install_id = $1 AND order_id = $2`,
		setup.install, orderID).Scan(&claimActive); err != nil || !claimActive {
		t.Fatalf("el apartado debía seguir vigente: %t, %v", claimActive, err)
	}
	sales, err = m.service.teamSales(t.Context(), setup.install, team.Point.ID)
	if err != nil || len(sales.Sales) != 1 || sales.More || sales.Sales[0].ProposalID != "" {
		t.Fatalf("ofreció reanudar un cobro de hace 11 minutos: %+v, %v", sales, err)
	}
	m.expireClaim(t, setup, orderID)
	sales, err = m.service.teamSales(t.Context(), setup.install, team.Point.ID)
	if err != nil || len(sales.Sales) != 1 || sales.More || sales.Sales[0].ProposalID != "" {
		t.Fatalf("ofreció reanudar una propuesta sin apartado vigente: %+v, %v", sales, err)
	}
}

func TestTeamRoutesRejectWrongScreen(t *testing.T) {
	m := newButacaModule(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sale.Reply(w, http.StatusConflict, map[string]any{
			"error": map[string]string{"code": "wrong_screen", "message": "La pantalla no coincide."},
		})
	}))
	defer server.Close()
	client, err := sale.NewClient(server.URL, "butaca", saletest.Secret)
	if err != nil {
		t.Fatal(err)
	}
	service := New(m.db, client, sale.Origins{Team: "https://cobros.example"}, slog.New(slog.DiscardHandler))
	routes := http.NewServeMux()
	service.Routes(routes)
	response := httptest.NewRecorder()
	routes.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/team/session", nil))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("el pase de otra pantalla no se rechazó: HTTP %d", response.Code)
	}
}

func TestTeamOrderLimitIsFifty(t *testing.T) {
	team := sale.Team{
		InstallID: uuid.New(),
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	}
	seats := make([]TeamSeatInput, maxTeamTickets+1)
	_, err := teamReservation(team, TeamOrderInput{PerformanceID: uuid.New(), Seats: seats})
	if !errors.Is(err, ErrTooManyTeamTickets) {
		t.Fatalf("aceptó más de 50 boletos: %v", err)
	}
	_, err = teamReservation(team, TeamOrderInput{PerformanceID: uuid.New(), Quantity: maxTeamTickets + 1})
	if !errors.Is(err, ErrTooManyTeamTickets) {
		t.Fatalf("aceptó más de 50 boletos de cupo general: %v", err)
	}
	_, err = teamReservation(team, TeamOrderInput{PerformanceID: uuid.New(), Quantity: -1})
	if !errors.Is(err, ErrInvalidSelection) {
		t.Fatalf("clasificó una cantidad negativa como exceso de boletos: %v", err)
	}
}

func TestRejectedTeamProposalReleasesItsSeatClaim(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	})
	m.core.Reject("No se pudo preparar la propuesta.")
	input := quoteTeamRequest(t, m, teamOrderRequest{
		PerformanceID: setup.performanceID,
		Seats:         []teamSeatRequest{{SeatID: setup.seatIDs[0]}},
	})
	response := requestTeam(t, m, http.MethodPost, "/api/team/orders", marshalTeamOrder(t, input))
	if response.Code != http.StatusConflict {
		t.Fatalf("SALE rechazó la propuesta: HTTP %d, %s", response.Code, response.Body.String())
	}
	for _, table := range []string{"orders", "tickets", "seat_claims"} {
		var count int
		if err := m.db.QueryRow(t.Context(), "SELECT count(*) FROM "+table+" WHERE install_id = $1", setup.install).Scan(&count); err != nil || count != 0 {
			t.Errorf("quedaron %d filas en %s: %v", count, table, err)
		}
	}
}

func TestAmbiguousTeamProposalFailureKeepsItsSeatClaim(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	recorded := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		recorded <- struct{}{}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = w.Write([]byte(`{"error":{"code":"unavailable","message":"Intenta más tarde."}}`))
	}))
	defer server.Close()
	client, err := sale.NewClient(server.URL, "butaca", saletest.Secret)
	if err != nil {
		t.Fatal(err)
	}
	service := New(m.db, client, sale.Origins{Team: "https://cobros.example"}, slog.New(slog.DiscardHandler))
	team := sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: uuid.New(), Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	}
	input := quotedTeamOrder(t, service, team, TeamOrderInput{
		PerformanceID: setup.performanceID,
		Seats:         []TeamSeatInput{{SeatID: setup.seatIDs[0]}},
	})
	_, err = service.ProposeTeam(t.Context(), team, "", input)
	if err == nil {
		t.Fatal("aceptó una respuesta ambigua de SALE")
	}
	select {
	case <-recorded:
	default:
		t.Fatal("SALE no recibió la propuesta")
	}
	var orders, tickets, claims int
	if err := m.db.QueryRow(t.Context(), `
		SELECT
			(SELECT count(*) FROM orders WHERE install_id = $1),
			(SELECT count(*) FROM tickets WHERE install_id = $1),
			(SELECT count(*) FROM seat_claims WHERE install_id = $1)`, setup.install).
		Scan(&orders, &tickets, &claims); err != nil {
		t.Fatal(err)
	}
	if orders != 1 || tickets != 1 || claims != 1 {
		t.Fatalf("liberó una propuesta ambigua: pedidos=%d boletos=%d apartados=%d", orders, tickets, claims)
	}
}

type teamSeatRequest struct {
	SeatID     uuid.UUID `json:"seat_id"`
	DiscountID uuid.UUID `json:"discount_id,omitempty"`
}

type teamOrderRequest struct {
	PerformanceID    uuid.UUID         `json:"performance_id"`
	Seats            []teamSeatRequest `json:"seats,omitempty"`
	Quantity         int               `json:"quantity,omitempty"`
	DiscountID       uuid.UUID         `json:"discount_id,omitempty"`
	QuotedTotalCents int64             `json:"quoted_total_cents"`
}

func marshalTeamOrder(t *testing.T, input teamOrderRequest) string {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func requestTeam(t *testing.T, m butacaModule, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	if m.routes == nil {
		t.Fatal("no existe el servidor de pruebas")
	}
	return m.do(method, path, body)
}

func quoteTeamRequest(t *testing.T, m butacaModule, input teamOrderRequest) teamOrderRequest {
	t.Helper()
	response := requestTeam(t, m, http.MethodPost, "/api/team/quote", marshalTeamOrder(t, input))
	if response.Code != http.StatusOK {
		t.Fatalf("cotizar pedido de taquilla: HTTP %d, %s", response.Code, response.Body.String())
	}
	var quote TeamQuote
	if err := json.Unmarshal(response.Body.Bytes(), &quote); err != nil {
		t.Fatal(err)
	}
	input.QuotedTotalCents = quote.TotalCents
	return input
}

func quotedTeamOrder(t *testing.T, service *Service, team sale.Team, input TeamOrderInput) TeamOrderInput {
	t.Helper()
	quote, err := service.quoteTeam(t.Context(), team, input)
	if err != nil {
		t.Fatal(err)
	}
	input.QuotedTotalCents = quote.TotalCents
	return input
}

func TestTeamSalesReturnFiftyMostRecentAndIndicateMore(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	pointID := uuid.New()
	location, err := time.LoadLocation(defaultTimeZone)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(location)
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	folios := make([]string, 51)
	for i := range folios {
		orderID := uuid.New()
		folios[i], err = newFolio()
		if err != nil {
			t.Fatal(err)
		}
		_, proof, err := newOrderToken()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := m.db.Exec(t.Context(), `
			INSERT INTO orders (
				install_id, id, performance_id, hall_id, channel, point_id, total_cents,
				folio, order_token_hash, created_at
			) VALUES ($1, $2, $3, $4, 'team', $5, 2500, $6, $7, $8)`,
			setup.install, orderID, setup.performanceID, setup.hallID, pointID,
			folios[i], proof[:], start.Add(time.Duration(i+1)*time.Second)); err != nil {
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
			setup.install, uuid.New(), orderID, setup.performanceID, setup.hallID,
			setup.seatIDs[0], code); err != nil {
			t.Fatal(err)
		}
	}
	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: pointID, Name: "Taquilla"},
		Member:    sale.Member{ID: "equipo"},
	})
	response := requestTeam(t, m, http.MethodGet, "/api/team/sales", "")
	if response.Code != http.StatusOK {
		t.Fatalf("ventas de taquilla: HTTP %d, %s", response.Code, response.Body.String())
	}
	var result struct {
		Sales []TeamSaleView `json:"sales"`
		More  bool           `json:"more"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Sales) != 50 || !result.More ||
		result.Sales[0].Folio != folios[50] || result.Sales[49].Folio != folios[1] {
		t.Fatalf("lista de ventas: cantidad=%d, hay más=%t", len(result.Sales), result.More)
	}
}
