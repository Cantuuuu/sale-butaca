package butaca

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var ErrDiscountNotFound = errors.New("No encontramos ese descuento.")

type DiscountInput struct {
	Name    string `json:"name"`
	Percent int    `json:"percent"`
}

type DiscountView struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Percent int       `json:"percent"`
	Active  bool      `json:"active"`
}

func discountedPriceCents(base int64, percent int) (int64, error) {
	if err := validatePrice(base); err != nil {
		return 0, err
	}
	if percent < 0 || percent > 99 {
		return 0, ErrInvalidSelection
	}
	price := (base*int64(100-percent) + 50) / 100
	if price < 1 {
		return 0, ErrInvalidPrice
	}
	return price, nil
}

func (s *Service) discounts(ctx context.Context, install uuid.UUID) ([]DiscountView, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, name, percent, active
		FROM discounts
		WHERE install_id = $1
		ORDER BY name, id`, install)
	if err != nil {
		return nil, fmt.Errorf("leer los descuentos: %w", err)
	}
	defer rows.Close()
	var discounts []DiscountView
	for rows.Next() {
		var discount DiscountView
		if err := rows.Scan(&discount.ID, &discount.Name, &discount.Percent, &discount.Active); err != nil {
			return nil, fmt.Errorf("leer los descuentos: %w", err)
		}
		discounts = append(discounts, discount)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer los descuentos: %w", err)
	}
	return discounts, nil
}

func (s *Service) saveDiscount(ctx context.Context, install uuid.UUID, input DiscountInput, id uuid.UUID) (uuid.UUID, error) {
	if !normalizeName(input.Name, 20) || input.Percent < 1 || input.Percent > 99 {
		return uuid.Nil, ErrInvalidDiscount
	}
	input.Name = strings.TrimSpace(input.Name)
	if id == uuid.Nil {
		id, err := uuid.NewRandom()
		if err != nil {
			return uuid.Nil, err
		}
		if _, err := s.db.Exec(ctx, `
			INSERT INTO discounts (install_id, id, name, percent)
			VALUES ($1, $2, $3, $4)`,
			install, id, input.Name, input.Percent); err != nil {
			return uuid.Nil, fmt.Errorf("guardar el descuento: %w", err)
		}
		return id, nil
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE discounts
		SET name = $3, percent = $4
		WHERE install_id = $1 AND id = $2`,
		install, id, input.Name, input.Percent)
	if err != nil {
		return uuid.Nil, fmt.Errorf("actualizar el descuento: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return uuid.Nil, ErrDiscountNotFound
	}
	return id, nil
}

func (s *Service) setDiscountActive(ctx context.Context, install, id uuid.UUID, active bool) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE discounts
		SET active = $3
		WHERE install_id = $1 AND id = $2`,
		install, id, active)
	if err != nil {
		return fmt.Errorf("cambiar el descuento: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrDiscountNotFound
	}
	return nil
}

func activeDiscount(ctx context.Context, tx pgx.Tx, install, id uuid.UUID) (DiscountView, error) {
	var discount DiscountView
	err := tx.QueryRow(ctx, `
		SELECT id, name, percent, active
		FROM discounts
		WHERE install_id = $1 AND id = $2 AND active
		FOR SHARE`,
		install, id).Scan(&discount.ID, &discount.Name, &discount.Percent, &discount.Active)
	if errors.Is(err, pgx.ErrNoRows) {
		return DiscountView{}, ErrInvalidSelection
	}
	if err != nil {
		return DiscountView{}, fmt.Errorf("leer el descuento: %w", err)
	}
	return discount, nil
}
