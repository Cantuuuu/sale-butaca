package butaca

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"modulo/kit/sale"
)

func TestTeamSessionUpsertsMemberWithoutChangingName(t *testing.T) {
	m := newButacaModule(t)
	install, pointID := uuid.New(), uuid.New()
	team := &sale.Team{
		InstallID: install,
		Point:     sale.Point{ID: pointID, Name: "Taquilla"},
		Member:    sale.Member{ID: "miembro-prueba"},
	}
	m.core.SignInTeam(team)
	if response := requestTeam(t, m, http.MethodGet, "/api/team/session", ""); response.Code != http.StatusOK {
		t.Fatalf("abrir taquilla: HTTP %d, %s", response.Code, response.Body.String())
	}

	var firstSeen, lastSeen time.Time
	if err := m.db.QueryRow(t.Context(), `
		SELECT first_seen, last_seen FROM team_members
		WHERE install_id = $1 AND member_id = $2`, install, team.Member.ID).
		Scan(&firstSeen, &lastSeen); err != nil {
		t.Fatal(err)
	}
	if firstSeen.IsZero() || lastSeen.Before(firstSeen) {
		t.Fatalf("fechas del integrante: first_seen=%s last_seen=%s", firstSeen, lastSeen)
	}
	if _, err := m.db.Exec(t.Context(), `
		UPDATE team_members SET name = $3, last_seen = $4
		WHERE install_id = $1 AND member_id = $2`,
		install, team.Member.ID, "Lupita, taquilla", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if response := requestTeam(t, m, http.MethodGet, "/api/team/session", ""); response.Code != http.StatusOK {
		t.Fatalf("volver a abrir taquilla: HTTP %d, %s", response.Code, response.Body.String())
	}
	var savedName string
	var savedFirstSeen, savedLastSeen time.Time
	if err := m.db.QueryRow(t.Context(), `
		SELECT name, first_seen, last_seen FROM team_members
		WHERE install_id = $1 AND member_id = $2`, install, team.Member.ID).
		Scan(&savedName, &savedFirstSeen, &savedLastSeen); err != nil {
		t.Fatal(err)
	}
	if savedName != "Lupita, taquilla" || !savedFirstSeen.Equal(firstSeen) || savedLastSeen.Before(lastSeen) {
		t.Fatalf("integrante actualizado: name=%q first_seen=%s last_seen=%s",
			savedName, savedFirstSeen, savedLastSeen)
	}
}

func TestPanelUpdatesTeamNamesAndQRShowLinks(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	pointID := uuid.New()
	memberID := "miembro-no-publico"
	m.core.SignInTeam(&sale.Team{
		InstallID: setup.install,
		Point:     sale.Point{ID: pointID, Name: "QR de prueba"},
		Member:    sale.Member{ID: memberID},
	})
	if response := requestTeam(t, m, http.MethodGet, "/api/team/session", ""); response.Code != http.StatusOK {
		t.Fatalf("abrir taquilla: HTTP %d, %s", response.Code, response.Body.String())
	}

	m.core.SignIn(&sale.Merchant{InstallID: setup.install})
	response := m.do(http.MethodGet, "/api/panel", "")
	if response.Code != http.StatusOK {
		t.Fatalf("leer panel: HTTP %d, %s", response.Code, response.Body.String())
	}
	type panelIdentity struct {
		Team []struct {
			Key             string    `json:"key"`
			Name            *string   `json:"name"`
			LastSeen        time.Time `json:"last_seen"`
			SoldTickets     int       `json:"sold_tickets"`
			AdmittedTickets int       `json:"admitted_tickets"`
		} `json:"team"`
		Points []struct {
			PointID  uuid.UUID  `json:"point_id"`
			Name     string     `json:"name"`
			LastSeen time.Time  `json:"last_seen"`
			ShowID   *uuid.UUID `json:"show_id"`
		} `json:"points"`
	}
	var panel panelIdentity
	if err := json.Unmarshal(response.Body.Bytes(), &panel); err != nil {
		t.Fatal(err)
	}
	if len(panel.Team) != 1 || len(panel.Team[0].Key) != 16 || strings.Contains(response.Body.String(), memberID) {
		t.Fatalf("el panel no ocultó la identidad: %s", response.Body.String())
	}
	key := panel.Team[0].Key
	if response := m.do(http.MethodPut, "/api/panel/team/"+key, `{"name":"Lupita, taquilla"}`); response.Code != http.StatusNoContent {
		t.Fatalf("asignar nombre: HTTP %d, %s", response.Code, response.Body.String())
	}
	if response := m.do(http.MethodGet, "/api/panel", ""); response.Code != http.StatusOK {
		t.Fatalf("volver a leer panel: HTTP %d, %s", response.Code, response.Body.String())
	} else if err := json.Unmarshal(response.Body.Bytes(), &panel); err != nil {
		t.Fatal(err)
	}
	if len(panel.Team) != 1 || panel.Team[0].Key != key || panel.Team[0].Name == nil ||
		*panel.Team[0].Name != "Lupita, taquilla" {
		t.Fatalf("llave o nombre del integrante: %+v", panel.Team)
	}
	if response := m.do(http.MethodPut, "/api/panel/team/"+key, `{"name":""}`); response.Code != http.StatusNoContent {
		t.Fatalf("quitar nombre: HTTP %d, %s", response.Code, response.Body.String())
	}
	if response := m.do(http.MethodPut, "/api/panel/team/"+key, `{"name":"Este nombre tiene más de cuarenta caracteres, no debe pasar"}`); response.Code != http.StatusBadRequest {
		t.Fatalf("aceptó un nombre demasiado largo: HTTP %d, %s", response.Code, response.Body.String())
	}
	if response := m.do(http.MethodPut, "/api/panel/team/0000000000000000", `{"name":"Nadie"}`); response.Code != http.StatusNotFound {
		t.Fatalf("editó un integrante inexistente: HTTP %d, %s", response.Code, response.Body.String())
	}

	otherShow, err := m.service.addShow(t.Context(), setup.install, ShowInput{Title: "Otra obra"})
	if err != nil {
		t.Fatal(err)
	}
	otherInstall := uuid.New()
	foreignShow, err := m.service.addShow(t.Context(), otherInstall, ShowInput{Title: "Obra ajena"})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]uuid.UUID{"show_id": otherShow})
	if err != nil {
		t.Fatal(err)
	}
	response = m.do(http.MethodPut, "/api/panel/points/"+pointID.String()+"/show", string(body))
	if response.Code != http.StatusNoContent {
		t.Fatalf("ligar QR a obra del comercio: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodGet, "/api/panel", "")
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &panel) != nil ||
		len(panel.Points) != 1 || panel.Points[0].PointID != pointID ||
		panel.Points[0].ShowID == nil || *panel.Points[0].ShowID != otherShow {
		t.Fatalf("el QR ligado no apareció en el panel: HTTP %d, %s", response.Code, response.Body.String())
	}
	m.core.OpenAsCustomer(&sale.Customer{
		InstallID: setup.install,
		Point:     sale.Point{ID: pointID, Name: "QR de prueba"},
	})
	response = m.do(http.MethodGet, "/api/customer/session", "")
	var customerSession struct {
		ShowID *uuid.UUID `json:"show_id"`
	}
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &customerSession) != nil ||
		customerSession.ShowID == nil || *customerSession.ShowID != otherShow {
		t.Fatalf("la sesión pública no recibió la obra ligada: HTTP %d, %s", response.Code, response.Body.String())
	}
	body, err = json.Marshal(map[string]uuid.UUID{"show_id": foreignShow})
	if err != nil {
		t.Fatal(err)
	}
	response = m.do(http.MethodPut, "/api/panel/points/"+pointID.String()+"/show", string(body))
	if response.Code != http.StatusNotFound {
		t.Fatalf("ligó el QR a una obra de otra instalación: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodPut, "/api/panel/points/"+pointID.String()+"/show", `{"show_id":null}`)
	if response.Code != http.StatusNoContent {
		t.Fatalf("desligar obra del QR: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodGet, "/api/customer/session", "")
	customerSession.ShowID = nil
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &customerSession) != nil ||
		customerSession.ShowID != nil {
		t.Fatalf("la sesión pública conserva una obra desligada: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodGet, "/api/panel", "")
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &panel) != nil ||
		len(panel.Points) != 1 || panel.Points[0].ShowID != nil {
		t.Fatalf("el QR quedó ligado: HTTP %d, %s", response.Code, response.Body.String())
	}
}
