package butaca

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"modulo/kit/sale"
	"modulo/kit/saletest"
)

func TestTeamDoorPerformancesCountPaidAndOutsideTickets(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"11"}, 2500)
	paid, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.paid(t, m.receiver(t), "door-paid-ticket", setup.install, paid.OrderID, nil)
	outside, err := m.propose(t, setup, setup.seatIDs[1])
	if err != nil {
		t.Fatal(err)
	}
	closeDoorOrderOutside(t, m, setup.install, outside.OrderID)

	start := time.Now().UTC().Add(-5 * time.Hour)
	setDoorPerformanceStart(t, m, setup.install, setup.performanceID, start)
	cancelledID := addDoorTestPerformance(t, m, setup, "Función cancelada", time.Now().Add(time.Hour))
	if _, err := m.db.Exec(t.Context(),
		`UPDATE performances SET status = 'cancelled' WHERE install_id = $1 AND id = $2`,
		setup.install, cancelledID); err != nil {
		t.Fatal(err)
	}
	outsideWindowID := addDoorTestPerformance(t, m, setup, "Función fuera de ventana", time.Now().Add(13*time.Hour))

	signInDoorTeam(m, setup.install)
	response := requestTeam(t, m, http.MethodGet, "/api/team/door/performances", "")
	if response.Code != http.StatusOK {
		t.Fatalf("funciones de puerta: HTTP %d, %s", response.Code, response.Body.String())
	}
	var result struct {
		Performances []struct {
			ID       uuid.UUID `json:"id"`
			Status   string    `json:"status"`
			Sold     int       `json:"sold"`
			Admitted int       `json:"admitted"`
		} `json:"performances"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Performances) != 2 {
		t.Fatalf("funciones de puerta: %d; esperaba 2", len(result.Performances))
	}
	var foundCurrent, foundCancelled bool
	for _, performance := range result.Performances {
		switch performance.ID {
		case setup.performanceID:
			foundCurrent = performance.Status == "on_sale" && performance.Sold == 2 && performance.Admitted == 0
		case cancelledID:
			foundCancelled = performance.Status == "cancelled"
		case outsideWindowID:
			t.Fatal("incluyó una función fuera de la ventana")
		}
	}
	if !foundCurrent || !foundCancelled {
		t.Fatalf("no contó la función vigente o no incluyó la cancelada")
	}
}

func TestTeamDoorCheckAdmitsOnceAndUsesBusinessTimeZone(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"11"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.paid(t, m.receiver(t), "door-admit-paid", setup.install, order.OrderID, nil)
	setDoorPerformanceStart(t, m, setup.install, setup.performanceID, time.Now().UTC().Add(time.Hour))
	if err := m.service.setTimeZone(t.Context(), setup.install, "America/Tijuana"); err != nil {
		t.Fatal(err)
	}
	code := doorTicketCode(t, m, setup.install, order.OrderID)
	scannedCode := strings.ToLower(code[:5] + " " + code[5:])
	team := signInDoorTeam(m, setup.install)

	response := postDoorCheck(t, m, setup.performanceID, scannedCode)
	if response.Code != http.StatusOK {
		t.Fatalf("dejar pasar: HTTP %d, %s", response.Code, response.Body.String())
	}
	var result struct {
		Ticket struct {
			Label    string `json:"label"`
			ZoneName string `json:"zone_name"`
			Admitted bool   `json:"admitted"`
		} `json:"ticket"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Ticket.Label != "A1" || result.Ticket.ZoneName != "Zona 1" || !result.Ticket.Admitted {
		t.Fatalf("resultado de entrada: label=%q zona=%q admitted=%t",
			result.Ticket.Label, result.Ticket.ZoneName, result.Ticket.Admitted)
	}
	if strings.Contains(response.Body.String(), `"code"`) {
		t.Fatal("la respuesta de entrada mostró el código completo")
	}

	var checkedInAt time.Time
	var memberID string
	var pointID uuid.UUID
	if err := m.db.QueryRow(t.Context(), `
		SELECT checked_in_at, checked_in_by, checked_in_point
		FROM tickets WHERE install_id = $1 AND order_id = $2`,
		setup.install, order.OrderID).Scan(&checkedInAt, &memberID, &pointID); err != nil {
		t.Fatal(err)
	}
	if memberID != team.Member.ID || pointID != team.Point.ID {
		t.Fatalf("guardó una identidad distinta: member_id=%q point_id=%s", memberID, pointID)
	}
	location, err := time.LoadLocation("America/Tijuana")
	if err != nil {
		t.Fatal(err)
	}
	want := "Ya entró a las " + checkedInAt.In(location).Format("15:04")
	response = postDoorCheck(t, m, setup.performanceID, scannedCode)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), want) {
		t.Fatalf("repetición: HTTP %d, %s; esperaba %q", response.Code, response.Body.String(), want)
	}

	response = requestTeam(t, m, http.MethodGet, "/api/team/door/performances", "")
	var counter struct {
		Performances []struct {
			ID       uuid.UUID `json:"id"`
			Sold     int       `json:"sold"`
			Admitted int       `json:"admitted"`
		} `json:"performances"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &counter); err != nil {
		t.Fatal(err)
	}
	if len(counter.Performances) != 1 || counter.Performances[0].ID != setup.performanceID ||
		counter.Performances[0].Sold != 1 || counter.Performances[0].Admitted != 1 {
		t.Fatalf("contador de puerta: %+v", counter.Performances)
	}
}

func TestTeamDoorConcurrentChecksAdmitOnlyOnce(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.paid(t, m.receiver(t), "door-concurrent-paid", setup.install, order.OrderID, nil)
	setDoorPerformanceStart(t, m, setup.install, setup.performanceID, time.Now().UTC().Add(time.Hour))
	code := doorTicketCode(t, m, setup.install, order.OrderID)
	team := signInDoorTeam(m, setup.install)

	var group sync.WaitGroup
	start := make(chan struct{})
	results := make(chan error, 2)
	for range 2 {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			_, err := m.service.checkDoorTicket(t.Context(), team, setup.performanceID, code)
			results <- err
		}()
	}
	close(start)
	group.Wait()
	close(results)
	admitted, alreadyAdmitted := 0, 0
	for err := range results {
		if err == nil {
			admitted++
		} else if strings.HasPrefix(err.Error(), "Ya entró a las ") {
			alreadyAdmitted++
		} else {
			t.Fatalf("entrada concurrente: %v", err)
		}
	}
	if admitted != 1 || alreadyAdmitted != 1 {
		t.Fatalf("resultado concurrente: entradas=%d ya_entró=%d", admitted, alreadyAdmitted)
	}
	var count int
	if err := m.db.QueryRow(t.Context(), `
		SELECT count(*) FROM tickets
		WHERE install_id = $1 AND order_id = $2 AND checked_in_at IS NOT NULL`,
		setup.install, order.OrderID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("boletos marcados: %d, %v", count, err)
	}
}

func TestTeamDoorCheckReportsWrongPerformanceBeforeUnpaid(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	setDoorPerformanceStart(t, m, setup.install, setup.performanceID, time.Now().UTC().Add(time.Hour))
	otherPerformance := addDoorTestPerformance(t, m, setup, "La otra obra", time.Now().Add(2*time.Hour))
	code := doorTicketCode(t, m, setup.install, order.OrderID)
	signInDoorTeam(m, setup.install)

	response := postDoorCheck(t, m, otherPerformance, code)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(),
		"Este boleto es para Función de prueba, ") {
		t.Fatalf("boleto de otra función: HTTP %d, %s", response.Code, response.Body.String())
	}
}

func TestTeamDoorCheckRejectsUnpaidAndNeedsSeat(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		paid      bool
		needsSeat bool
		want      string
		eventID   string
	}{
		{name: "unpaid", want: "Este boleto no está pagado.", eventID: "door-unpaid"},
		{name: "needs seat", paid: true, needsSeat: true, want: "Este boleto pagó sin butaca. Que el dueño lo reubique.", eventID: "door-needs-seat"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			m := newButacaModule(t)
			setup := newFixture(t, m, []string{"1"}, 2500)
			order, err := m.propose(t, setup, setup.seatIDs[0])
			if err != nil {
				t.Fatal(err)
			}
			if testCase.paid {
				m.paid(t, m.receiver(t), testCase.eventID, setup.install, order.OrderID, nil)
			}
			if testCase.needsSeat {
				if _, err := m.db.Exec(t.Context(),
					`UPDATE orders SET needs_seat = true WHERE install_id = $1 AND id = $2`,
					setup.install, order.OrderID); err != nil {
					t.Fatal(err)
				}
			}
			setDoorPerformanceStart(t, m, setup.install, setup.performanceID, time.Now().UTC().Add(time.Hour))
			code := doorTicketCode(t, m, setup.install, order.OrderID)
			signInDoorTeam(m, setup.install)

			response := postDoorCheck(t, m, setup.performanceID, code)
			if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), testCase.want) {
				t.Fatalf("validación de entrada: HTTP %d, %s", response.Code, response.Body.String())
			}
			var admitted int
			if err := m.db.QueryRow(t.Context(), `
				SELECT count(*) FROM tickets
				WHERE install_id = $1 AND order_id = $2 AND checked_in_at IS NOT NULL`,
				setup.install, order.OrderID).Scan(&admitted); err != nil || admitted != 0 {
				t.Fatalf("marcó un boleto no admitido: %d, %v", admitted, err)
			}
		})
	}
}

func TestTeamDoorCheckRejectsCancelledPerformance(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, setup, setup.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	m.paid(t, m.receiver(t), "door-cancelled-paid", setup.install, order.OrderID, nil)
	setDoorPerformanceStart(t, m, setup.install, setup.performanceID, time.Now().UTC().Add(time.Hour))
	if _, err := m.db.Exec(t.Context(),
		`UPDATE performances SET status = 'cancelled' WHERE install_id = $1 AND id = $2`,
		setup.install, setup.performanceID); err != nil {
		t.Fatal(err)
	}
	code := doorTicketCode(t, m, setup.install, order.OrderID)
	signInDoorTeam(m, setup.install)

	response := postDoorCheck(t, m, setup.performanceID, code)
	if response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "Esta función se canceló.") {
		t.Fatalf("función cancelada: HTTP %d, %s", response.Code, response.Body.String())
	}
}

func TestTeamDoorCheckDoesNotCrossInstallations(t *testing.T) {
	m := newButacaModule(t)
	other := newFixture(t, m, []string{"1"}, 2500)
	current := newFixture(t, m, []string{"1"}, 2500)
	order, err := m.propose(t, other, other.seatIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	setDoorPerformanceStart(t, m, current.install, current.performanceID, time.Now().UTC().Add(time.Hour))
	code := doorTicketCode(t, m, other.install, order.OrderID)
	signInDoorTeam(m, current.install)

	response := postDoorCheck(t, m, current.performanceID, code)
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), "No encontramos ese boleto.") {
		t.Fatalf("boleto de otra instalación: HTTP %d, %s", response.Code, response.Body.String())
	}
}

func TestTeamDoorFolioReturnsTwoTicketsAndChecksIndividually(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"11"}, 2500)
	order, err := m.service.Propose(t.Context(), sale.Customer{InstallID: setup.install}, "", PurchaseInput{
		PerformanceID: setup.performanceID, SeatIDs: setup.seatIDs,
	})
	if err != nil {
		t.Fatal(err)
	}
	m.paid(t, m.receiver(t), "door-folio-paid", setup.install, order.OrderID, nil)
	setDoorPerformanceStart(t, m, setup.install, setup.performanceID, time.Now().UTC().Add(time.Hour))
	var folio string
	if err := m.db.QueryRow(t.Context(), `SELECT folio FROM orders WHERE install_id = $1 AND id = $2`,
		setup.install, order.OrderID).Scan(&folio); err != nil {
		t.Fatal(err)
	}
	team := signInDoorTeam(m, setup.install)

	response := postDoorCheck(t, m, setup.performanceID, strings.ToLower(folio[:3]+" "+folio[3:]))
	if response.Code != http.StatusOK {
		t.Fatalf("leer folio: HTTP %d, %s", response.Code, response.Body.String())
	}
	var result struct {
		Tickets []struct {
			Label    string `json:"label"`
			ZoneName string `json:"zone_name"`
			Admitted bool   `json:"admitted"`
			Code     string `json:"code"`
		} `json:"tickets"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Tickets) != 2 || result.Tickets[0].Label != "A1" || result.Tickets[1].Label != "A2" ||
		result.Tickets[0].ZoneName != "Zona 1" || result.Tickets[1].ZoneName != "Zona 1" ||
		result.Tickets[0].Admitted || result.Tickets[1].Admitted ||
		len(result.Tickets[0].Code) != 26 || len(result.Tickets[1].Code) != 26 {
		t.Fatalf("respuesta de folio incompleta: cantidad=%d", len(result.Tickets))
	}
	if team.InstallID != setup.install {
		t.Fatal("la sesión de equipo no pertenece a la instalación")
	}

	response = postDoorCheck(t, m, setup.performanceID, strings.ToLower(result.Tickets[0].Code[:5]+" "+result.Tickets[0].Code[5:]))
	if response.Code != http.StatusOK {
		t.Fatalf("dejar pasar desde folio: HTTP %d, %s", response.Code, response.Body.String())
	}
}

func signInDoorTeam(m butacaModule, install uuid.UUID) sale.Team {
	team := sale.Team{
		InstallID: install,
		Point:     sale.Point{ID: uuid.New(), Name: "Puerta"},
		Member:    sale.Member{ID: "equipo-puerta"},
	}
	m.core.SignInTeam(&team)
	return team
}

func doorTicketCode(t *testing.T, m butacaModule, install, orderID uuid.UUID) string {
	t.Helper()
	var code string
	if err := m.db.QueryRow(t.Context(),
		`SELECT code FROM tickets WHERE install_id = $1 AND order_id = $2 ORDER BY id LIMIT 1`,
		install, orderID).Scan(&code); err != nil {
		t.Fatal(err)
	}
	return code
}

func postDoorCheck(t *testing.T, m butacaModule, performanceID uuid.UUID, code string) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(struct {
		PerformanceID uuid.UUID `json:"performance_id"`
		Code          string    `json:"code"`
	}{PerformanceID: performanceID, Code: code})
	if err != nil {
		t.Fatal(err)
	}
	return requestTeam(t, m, http.MethodPost, "/api/team/door/check", string(body))
}

func setDoorPerformanceStart(t *testing.T, m butacaModule, install, performanceID uuid.UUID, startsAt time.Time) {
	t.Helper()
	command, err := m.db.Exec(t.Context(),
		`UPDATE performances SET starts_at = $3 WHERE install_id = $1 AND id = $2`,
		install, performanceID, startsAt)
	if err != nil {
		t.Fatal(err)
	}
	if command.RowsAffected() != 1 {
		t.Fatal("no actualizó la fecha de la función")
	}
}

func addDoorTestPerformance(t *testing.T, m butacaModule, setup fixture, title string, startsAt time.Time) uuid.UUID {
	t.Helper()
	showID, err := m.service.addShow(t.Context(), setup.install, ShowInput{Title: title})
	if err != nil {
		t.Fatal(err)
	}
	location, err := time.LoadLocation(defaultTimeZone)
	if err != nil {
		t.Fatal(err)
	}
	performanceID, err := m.service.addPerformance(t.Context(), setup.install, PerformanceInput{
		ShowID:   showID,
		HallID:   setup.hallID,
		StartsAt: startsAt.In(location).Format("2006-01-02T15:04"),
		Prices:   map[int]int64{1: 2500},
	})
	if err != nil {
		t.Fatal(err)
	}
	return performanceID
}

func closeDoorOrderOutside(t *testing.T, m butacaModule, install, orderID uuid.UUID) {
	t.Helper()
	point := &sale.Point{ID: uuid.New(), Name: "Taquilla"}
	event := sale.Payment{
		InstallID: install, PaymentID: uuid.New(), AmountCents: 2500, PaidAt: time.Now().UTC(),
		Point: point, Metadata: map[string]string{"order_id": orderID.String()},
	}
	if status := saletest.SendEvent(t, m.receiver(t), "door-outside-payment", "payment.closed_outside", event); status != http.StatusNoContent {
		t.Fatalf("pago fuera de SALE: HTTP %d", status)
	}
}
