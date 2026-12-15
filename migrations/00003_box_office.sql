-- +goose Up
ALTER TABLE orders ADD COLUMN needs_seat boolean NOT NULL DEFAULT false;
UPDATE orders SET status = 'paid', needs_seat = true WHERE status = 'needs_seat';
ALTER TABLE orders DROP CONSTRAINT orders_total_cents_check;
ALTER TABLE orders ADD CONSTRAINT orders_total_cents_check CHECK (total_cents BETWEEN 1 AND 5000000);
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
ALTER TABLE orders ADD CONSTRAINT orders_status_check CHECK (status IN ('held', 'paid', 'outside'));
ALTER TABLE orders DROP CONSTRAINT orders_check;
ALTER TABLE orders ADD CONSTRAINT orders_payment_state_check CHECK (
    (status = 'held' AND paid_amount_cents IS NULL AND payment_id IS NULL AND paid_at IS NULL)
    OR (status IN ('paid', 'outside') AND paid_amount_cents IS NOT NULL AND payment_id IS NOT NULL AND paid_at IS NOT NULL)
);
ALTER TABLE orders ADD CONSTRAINT orders_needs_seat_check CHECK (
    NOT needs_seat OR status IN ('paid', 'outside')
);

CREATE TABLE discounts (
    install_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 20),
    percent integer NOT NULL CHECK (percent BETWEEN 1 AND 99),
    active boolean NOT NULL DEFAULT true,
    PRIMARY KEY (install_id, id)
);

ALTER TABLE tickets ADD COLUMN base_price_cents bigint;
UPDATE tickets SET base_price_cents = price_cents;
-- +goose StatementBegin
CREATE FUNCTION set_ticket_base_price_compatibility() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.base_price_cents := coalesce(NEW.base_price_cents, NEW.price_cents);
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER tickets_base_price_compatibility
    BEFORE INSERT ON tickets
    FOR EACH ROW EXECUTE FUNCTION set_ticket_base_price_compatibility();
ALTER TABLE tickets ALTER COLUMN base_price_cents SET NOT NULL;
ALTER TABLE tickets ADD CONSTRAINT tickets_base_price_cents_check CHECK (base_price_cents BETWEEN 100 AND 5000000);
ALTER TABLE tickets ADD COLUMN discount_id uuid;
ALTER TABLE tickets ADD COLUMN discount_name text;
ALTER TABLE tickets DROP CONSTRAINT tickets_price_cents_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_price_cents_check CHECK (price_cents BETWEEN 1 AND 5000000);
ALTER TABLE tickets DROP CONSTRAINT tickets_discount_percent_check;
ALTER TABLE tickets ADD CONSTRAINT tickets_discount_percent_check CHECK (discount_percent BETWEEN 0 AND 99);
ALTER TABLE tickets ADD CONSTRAINT tickets_discount_fk
    FOREIGN KEY (install_id, discount_id) REFERENCES discounts (install_id, id);
ALTER TABLE tickets ADD CONSTRAINT tickets_discount_snapshot_check CHECK (
    (discount_id IS NULL AND discount_name IS NULL AND discount_percent = 0)
    OR (discount_id IS NOT NULL AND discount_name IS NOT NULL
        AND char_length(discount_name) BETWEEN 1 AND 20 AND discount_percent BETWEEN 1 AND 99)
);

-- +goose StatementBegin
CREATE FUNCTION normalize_legacy_needs_seat() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.status = 'needs_seat' THEN
        NEW.status := 'paid';
        NEW.needs_seat := true;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER orders_legacy_needs_seat_compatibility
    BEFORE UPDATE OF status ON orders
    FOR EACH ROW WHEN (NEW.status = 'needs_seat')
    EXECUTE FUNCTION normalize_legacy_needs_seat();

-- +goose Down
DROP TRIGGER orders_legacy_needs_seat_compatibility ON orders;
DROP FUNCTION normalize_legacy_needs_seat();
ALTER TABLE tickets DROP CONSTRAINT tickets_discount_snapshot_check;
ALTER TABLE tickets DROP CONSTRAINT tickets_discount_fk;
ALTER TABLE tickets DROP CONSTRAINT tickets_discount_percent_check;
ALTER TABLE tickets DROP CONSTRAINT tickets_price_cents_check;
ALTER TABLE tickets DROP CONSTRAINT tickets_base_price_cents_check;
DROP TRIGGER tickets_base_price_compatibility ON tickets;
DROP FUNCTION set_ticket_base_price_compatibility();
ALTER TABLE tickets DROP COLUMN base_price_cents;
ALTER TABLE tickets DROP COLUMN discount_id;
ALTER TABLE tickets DROP COLUMN discount_name;
ALTER TABLE tickets ADD CONSTRAINT tickets_price_cents_check CHECK (price_cents BETWEEN 1 AND 5000000);
ALTER TABLE tickets ADD CONSTRAINT tickets_discount_percent_check CHECK (discount_percent BETWEEN 0 AND 100);
DROP TABLE discounts;

ALTER TABLE orders DROP CONSTRAINT orders_needs_seat_check;
ALTER TABLE orders DROP CONSTRAINT orders_payment_state_check;
ALTER TABLE orders DROP CONSTRAINT orders_status_check;
UPDATE orders SET status = 'needs_seat' WHERE needs_seat AND status = 'paid';
ALTER TABLE orders DROP COLUMN needs_seat;
ALTER TABLE orders ADD CONSTRAINT orders_status_check CHECK (status IN ('held', 'paid', 'needs_seat', 'outside'));
ALTER TABLE orders ADD CONSTRAINT orders_check CHECK (
    (status = 'held' AND paid_amount_cents IS NULL AND payment_id IS NULL AND paid_at IS NULL)
    OR (status IN ('paid', 'needs_seat') AND paid_amount_cents IS NOT NULL AND payment_id IS NOT NULL AND paid_at IS NOT NULL)
    OR status = 'outside'
);
