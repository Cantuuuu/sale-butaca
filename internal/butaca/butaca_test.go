package butaca

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"modulo/kit/saletest"
	"modulo/migrations"
)

func TestButacaSchemaInstalled(t *testing.T) {
	db := saletest.DB(t, migrations.FS)
	for _, table := range []string{
		"halls", "zones", "seats", "shows", "performances", "prices", "orders", "tickets",
		"seat_claims", "points", "settings", "discounts", "team_members", "point_shows",
	} {
		var found bool
		if err := db.QueryRow(t.Context(), "SELECT to_regclass($1) IS NOT NULL", table).Scan(&found); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
		if !found {
			t.Errorf("no existe la tabla %s", table)
		}
	}
}

func TestBuildSeatsSkipsAisles(t *testing.T) {
	got, err := buildSeats([]string{"11.121"})
	if err != nil {
		t.Fatal(err)
	}
	want := []seat{
		{RowLabel: "A", Number: 1, Position: 1, Zone: 1},
		{RowLabel: "A", Number: 2, Position: 2, Zone: 1},
		{RowLabel: "A", Number: 3, Position: 4, Zone: 1},
		{RowLabel: "A", Number: 4, Position: 5, Zone: 2},
		{RowLabel: "A", Number: 5, Position: 6, Zone: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v, esperaba %+v", got, want)
	}
}

func TestConceptFitsSaleAndKeepsFolio(t *testing.T) {
	got := makeConcept("ABC234", "Función Ñandú en el Teatro del Centro")
	if utf8.RuneCountInString(got) > 40 || !strings.HasPrefix(got, "Boletos ABC234 · ") {
		t.Fatalf("concepto inválido (%d caracteres): %q", utf8.RuneCountInString(got), got)
	}
}

func TestOrderTotalUsesIntegerCentsAndCaps(t *testing.T) {
	if got, err := totalCents([]int64{1}); err != nil || got != 1 {
		t.Fatalf("%d, %v; esperaba 1 centavo", got, err)
	}
	if got, err := totalCents([]int64{125, 275}); err != nil || got != 400 {
		t.Fatalf("%d, %v; esperaba 400 centavos", got, err)
	}
	if got, err := totalCents([]int64{5_000_000}); err != nil || got != 5_000_000 {
		t.Fatalf("%d, %v; esperaba el tope exacto", got, err)
	}
	if _, err := totalCents([]int64{5_000_000, 100}); !errors.Is(err, ErrTotalTooHigh) {
		t.Fatalf("no rechazó un total arriba del tope: %v", err)
	}
	for _, price := range []int64{100, 5_000_000} {
		if err := validatePrice(price); err != nil {
			t.Errorf("rechazó el precio permitido %d: %v", price, err)
		}
	}
	for _, price := range []int64{0, 99, 5_000_001} {
		if err := validatePrice(price); !errors.Is(err, ErrInvalidPrice) {
			t.Errorf("aceptó el precio %d: %v", price, err)
		}
	}
}
