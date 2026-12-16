package butaca

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"modulo/kit/sale"
)

func TestDiscountedPriceRoundsHalfUpPerTicket(t *testing.T) {
	for _, test := range []struct {
		base    int64
		percent int
		want    int64
	}{
		{base: 10_000, percent: 50, want: 5_000},
		{base: 10_050, percent: 33, want: 6_734},
		{base: 100, percent: 99, want: 1},
		{base: 999, percent: 50, want: 500},
	} {
		got, err := discountedPriceCents(test.base, test.percent)
		if err != nil || got != test.want {
			t.Errorf("%d @ %d%% = %d, %v; esperaba %d", test.base, test.percent, got, err, test.want)
		}
	}
	if _, err := discountedPriceCents(100, 100); !errors.Is(err, ErrInvalidSelection) {
		t.Fatalf("aceptó un descuento de 100%%: %v", err)
	}
	if _, err := discountedPriceCents(99, 50); !errors.Is(err, ErrInvalidPrice) {
		t.Fatalf("aceptó un precio base inválido: %v", err)
	}
}

func TestMerchantDiscountRoutesAreScopedAndRecheckSession(t *testing.T) {
	m := newButacaModule(t)
	owner, other := uuid.New(), uuid.New()
	m.core.SignIn(&sale.Merchant{InstallID: owner})
	response := m.do(http.MethodPost, "/api/panel/discounts", `{"name":"Estudiante","percent":50}`)
	if response.Code != http.StatusCreated {
		t.Fatalf("crear descuento: HTTP %d, %s", response.Code, response.Body.String())
	}
	var created struct {
		ID uuid.UUID `json:"id"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil || created.ID == uuid.Nil {
		t.Fatalf("respuesta de descuento: %v", err)
	}
	response = m.do(http.MethodPost, "/api/panel/discounts", `{"name":"Inválido","percent":100}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("aceptó un porcentaje inválido: HTTP %d", response.Code)
	}

	response = m.do(http.MethodPut, "/api/panel/discounts/"+created.ID.String(), `{"name":"INAPAM","percent":33}`)
	if response.Code != http.StatusNoContent {
		t.Fatalf("editar descuento: HTTP %d, %s", response.Code, response.Body.String())
	}
	response = m.do(http.MethodPatch, "/api/panel/discounts/"+created.ID.String()+"/active", `{"active":false}`)
	if response.Code != http.StatusNoContent {
		t.Fatalf("desactivar descuento: HTTP %d, %s", response.Code, response.Body.String())
	}

	var name string
	var percent int
	var active bool
	if err := m.db.QueryRow(t.Context(), `
		SELECT name, percent, active FROM discounts WHERE install_id = $1 AND id = $2`,
		owner, created.ID).Scan(&name, &percent, &active); err != nil || name != "INAPAM" || percent != 33 || active {
		t.Fatalf("descuento editado: %q %d %t, %v", name, percent, active, err)
	}
	m.core.SignIn(&sale.Merchant{InstallID: other})
	response = m.do(http.MethodPut, "/api/panel/discounts/"+created.ID.String(), `{"name":"Ajeno","percent":50}`)
	if response.Code != http.StatusNotFound {
		t.Fatalf("otra instalación pudo editar el descuento: HTTP %d", response.Code)
	}
	var otherDiscounts int
	if err := m.db.QueryRow(t.Context(), `SELECT count(*) FROM discounts WHERE install_id = $1`, other).Scan(&otherDiscounts); err != nil || otherDiscounts != 0 {
		t.Fatalf("descuentos en otra instalación: %d, %v", otherDiscounts, err)
	}
	m.core.SignIn(nil)
	response = m.do(http.MethodPatch, "/api/panel/discounts/"+created.ID.String()+"/active", `{"active":true}`)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("el pase revocado siguió editando descuentos: HTTP %d", response.Code)
	}
}

func TestCustomerTicketsStoreTheBasePriceWithoutDiscount(t *testing.T) {
	m := newButacaModule(t)
	setup := newFixture(t, m, []string{"1"}, 2500)
	if _, err := m.propose(t, setup, setup.seatIDs[0]); err != nil {
		t.Fatal(err)
	}
	var base, price int64
	var percent int
	var discountID *uuid.UUID
	var discountName *string
	if err := m.db.QueryRow(t.Context(), `
		SELECT base_price_cents, price_cents, discount_percent, discount_id, discount_name
		FROM tickets WHERE install_id = $1 AND performance_id = $2`,
		setup.install, setup.performanceID).Scan(&base, &price, &percent, &discountID, &discountName); err != nil {
		t.Fatal(err)
	}
	if base != 2500 || price != 2500 || percent != 0 || discountID != nil || discountName != nil {
		t.Fatalf("boleto sin descuento: base=%d precio=%d porcentaje=%d descuento=%v nombre=%v",
			base, price, percent, discountID, discountName)
	}
}
