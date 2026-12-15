package butaca

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type TeamMemberView struct {
	Key             string    `json:"key"`
	Name            *string   `json:"name"`
	LastSeen        time.Time `json:"last_seen"`
	SoldTickets     int       `json:"sold_tickets"`
	AdmittedTickets int       `json:"admitted_tickets"`
}

type PanelPointView struct {
	PointID  uuid.UUID  `json:"point_id"`
	Name     string     `json:"name"`
	LastSeen time.Time  `json:"last_seen"`
	ShowID   *uuid.UUID `json:"show_id"`
}

func saveTeamMember(ctx context.Context, tx pgx.Tx, install uuid.UUID, memberID string, seen time.Time) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO team_members (install_id, member_id, first_seen, last_seen)
		VALUES ($1, $2, $3, $3)
		ON CONFLICT (install_id, member_id) DO UPDATE
		SET last_seen = greatest(team_members.last_seen, excluded.last_seen)`,
		install, memberID, seen); err != nil {
		return fmt.Errorf("guardar integrante del equipo: %w", err)
	}
	return nil
}

func teamMemberKey(install uuid.UUID, memberID string) string {
	digest := sha256.Sum256([]byte(install.String() + ":" + memberID))
	return hex.EncodeToString(digest[:])[:16]
}

func (s *Service) teamMembers(ctx context.Context, install uuid.UUID) ([]TeamMemberView, error) {
	rows, err := s.db.Query(ctx, `
		WITH sold AS (
			SELECT o.member_id, count(t.id)::int AS tickets
			FROM orders o
			JOIN tickets t ON t.install_id = o.install_id AND t.order_id = o.id
			WHERE o.install_id = $1 AND o.channel = 'team' AND o.status IN ('paid', 'outside')
			GROUP BY o.member_id
		), admitted AS (
			SELECT t.checked_in_by, count(*)::int AS tickets
			FROM tickets t
			JOIN orders o ON o.install_id = t.install_id AND o.id = t.order_id
			WHERE t.install_id = $1 AND o.status IN ('paid', 'outside')
				AND t.checked_in_at IS NOT NULL AND t.checked_in_by IS NOT NULL
			GROUP BY t.checked_in_by
		)
		SELECT tm.member_id, coalesce(tm.name, ''), tm.last_seen,
			coalesce(sold.tickets, 0), coalesce(admitted.tickets, 0)
		FROM team_members tm
		LEFT JOIN sold ON sold.member_id = tm.member_id
		LEFT JOIN admitted ON admitted.checked_in_by = tm.member_id
		WHERE tm.install_id = $1
		ORDER BY tm.last_seen DESC, tm.member_id`, install)
	if err != nil {
		return nil, fmt.Errorf("leer el equipo: %w", err)
	}
	defer rows.Close()
	members := make([]TeamMemberView, 0)
	for rows.Next() {
		var memberID, name string
		var member TeamMemberView
		if err := rows.Scan(&memberID, &name, &member.LastSeen, &member.SoldTickets, &member.AdmittedTickets); err != nil {
			return nil, fmt.Errorf("leer el equipo: %w", err)
		}
		member.Key = teamMemberKey(install, memberID)
		if name != "" {
			member.Name = &name
		}
		members = append(members, member)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer el equipo: %w", err)
	}
	return members, nil
}

func (s *Service) setTeamMemberName(ctx context.Context, install uuid.UUID, key, value string) error {
	name := strings.TrimSpace(value)
	if utf8.RuneCountInString(name) > 40 {
		return ErrInvalidName
	}
	var memberID string
	rows, err := s.db.Query(ctx, `SELECT member_id FROM team_members WHERE install_id = $1`, install)
	if err != nil {
		return fmt.Errorf("buscar integrante del equipo: %w", err)
	}
	for rows.Next() {
		var candidate string
		if err := rows.Scan(&candidate); err != nil {
			rows.Close()
			return fmt.Errorf("buscar integrante del equipo: %w", err)
		}
		if teamMemberKey(install, candidate) == key {
			memberID = candidate
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("buscar integrante del equipo: %w", err)
	}
	rows.Close()
	if memberID == "" {
		return ErrNotFound
	}
	var savedName any
	if name != "" {
		savedName = name
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE team_members SET name = $3
		WHERE install_id = $1 AND member_id = $2`,
		install, memberID, savedName)
	if err != nil {
		return fmt.Errorf("guardar nombre del equipo: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Service) panelPoints(ctx context.Context, install uuid.UUID) ([]PanelPointView, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.point_id, p.name, p.last_seen, ps.show_id
		FROM points p
		LEFT JOIN point_shows ps ON ps.install_id = p.install_id AND ps.point_id = p.point_id
		WHERE p.install_id = $1
		ORDER BY p.name, p.point_id`, install)
	if err != nil {
		return nil, fmt.Errorf("leer los QR: %w", err)
	}
	defer rows.Close()
	points := make([]PanelPointView, 0)
	for rows.Next() {
		var point PanelPointView
		if err := rows.Scan(&point.PointID, &point.Name, &point.LastSeen, &point.ShowID); err != nil {
			return nil, fmt.Errorf("leer los QR: %w", err)
		}
		points = append(points, point)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("leer los QR: %w", err)
	}
	return points, nil
}

func (s *Service) customerShow(ctx context.Context, install, point uuid.UUID) (*uuid.UUID, error) {
	var show uuid.UUID
	err := s.db.QueryRow(ctx, `
		SELECT show_id FROM point_shows WHERE install_id = $1 AND point_id = $2`, install, point).Scan(&show)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("leer la obra del QR: %w", err)
	}
	return &show, nil
}

func (s *Service) setPointShow(ctx context.Context, install, point uuid.UUID, show *uuid.UUID) error {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM points WHERE install_id = $1 AND point_id = $2)`,
			install, point).Scan(&exists); err != nil {
			return fmt.Errorf("buscar el QR: %w", err)
		}
		if !exists {
			return ErrNotFound
		}
		if show == nil {
			if _, err := tx.Exec(ctx, `
				DELETE FROM point_shows WHERE install_id = $1 AND point_id = $2`, install, point); err != nil {
				return fmt.Errorf("desligar el QR: %w", err)
			}
			return nil
		}
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM shows WHERE install_id = $1 AND id = $2)`,
			install, *show).Scan(&exists); err != nil {
			return fmt.Errorf("buscar la obra del QR: %w", err)
		}
		if !exists {
			return ErrNotFound
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO point_shows (install_id, point_id, show_id)
			VALUES ($1, $2, $3)
			ON CONFLICT (install_id, point_id) DO UPDATE SET show_id = excluded.show_id`,
			install, point, *show); err != nil {
			return fmt.Errorf("ligar el QR a la obra: %w", err)
		}
		return nil
	})
	return err
}
