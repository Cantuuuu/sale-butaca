-- +goose Up
CREATE TABLE settings (
    install_id uuid PRIMARY KEY,
    time_zone text NOT NULL DEFAULT 'America/Mexico_City'
        CHECK (time_zone IN (
            'America/Bahia_Banderas', 'America/Cancun', 'America/Chihuahua', 'America/Ciudad_Juarez',
            'America/Hermosillo', 'America/Matamoros', 'America/Mazatlan',
            'America/Merida', 'America/Mexico_City', 'America/Monterrey',
            'America/Ojinaga', 'America/Tijuana'
        ))
);

CREATE TABLE halls (
    install_id uuid NOT NULL,
    id uuid NOT NULL,
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 40),
    type text NOT NULL CHECK (type IN ('seated', 'general')),
    capacity integer NOT NULL DEFAULT 0,
    layout jsonb NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(layout) = 'array'),
    PRIMARY KEY (install_id, id),
    CHECK (
        (type = 'seated' AND capacity = 0)
        OR (type = 'general' AND capacity BETWEEN 1 AND 2000 AND layout = '[]'::jsonb)
    )
);

CREATE TABLE zones (
    install_id uuid NOT NULL,
    hall_id uuid NOT NULL,
    zone_number integer NOT NULL CHECK (zone_number BETWEEN 1 AND 9),
    name text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 20),
    active boolean NOT NULL DEFAULT true,
    PRIMARY KEY (install_id, hall_id, zone_number),
    FOREIGN KEY (install_id, hall_id) REFERENCES halls (install_id, id)
);

CREATE TABLE seats (
    install_id uuid NOT NULL,
    id uuid NOT NULL,
    hall_id uuid NOT NULL,
    row_label text NOT NULL,
    seat_number integer NOT NULL CHECK (seat_number > 0),
    position integer NOT NULL CHECK (position > 0),
    zone_number integer NOT NULL CHECK (zone_number BETWEEN 1 AND 9),
    active boolean NOT NULL DEFAULT true,
    PRIMARY KEY (install_id, id),
    UNIQUE (install_id, hall_id, id),
    FOREIGN KEY (install_id, hall_id) REFERENCES halls (install_id, id),
    FOREIGN KEY (install_id, hall_id, zone_number) REFERENCES zones (install_id, hall_id, zone_number)
);
CREATE UNIQUE INDEX seats_active_number ON seats (install_id, hall_id, row_label, seat_number) WHERE active;
CREATE UNIQUE INDEX seats_active_position ON seats (install_id, hall_id, row_label, position) WHERE active;

CREATE TABLE shows (
    install_id uuid NOT NULL,
    id uuid NOT NULL,
    title text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 60),
    PRIMARY KEY (install_id, id)
);

CREATE TABLE performances (
    install_id uuid NOT NULL,
    id uuid NOT NULL,
    show_id uuid NOT NULL,
    hall_id uuid NOT NULL,
    starts_at timestamptz NOT NULL,
    status text NOT NULL DEFAULT 'on_sale' CHECK (status IN ('on_sale', 'cancelled')),
    PRIMARY KEY (install_id, id),
    UNIQUE (install_id, id, hall_id),
    FOREIGN KEY (install_id, show_id) REFERENCES shows (install_id, id),
    FOREIGN KEY (install_id, hall_id) REFERENCES halls (install_id, id)
);
CREATE INDEX performances_for_sale ON performances (install_id, starts_at) WHERE status = 'on_sale';

CREATE TABLE prices (
    install_id uuid NOT NULL,
    performance_id uuid NOT NULL,
    hall_id uuid NOT NULL,
    zone_number integer NOT NULL,
    amount_cents bigint NOT NULL CHECK (amount_cents BETWEEN 100 AND 5000000),
    PRIMARY KEY (install_id, performance_id, zone_number),
    FOREIGN KEY (install_id, performance_id, hall_id) REFERENCES performances (install_id, id, hall_id),
    FOREIGN KEY (install_id, hall_id, zone_number) REFERENCES zones (install_id, hall_id, zone_number)
);

CREATE TABLE orders (
    install_id uuid NOT NULL,
    id uuid NOT NULL,
    performance_id uuid NOT NULL,
    hall_id uuid NOT NULL,
    channel text NOT NULL DEFAULT 'customer' CHECK (channel IN ('customer', 'team')),
    point_id uuid,
    member_id text,
    proposal_id text,
    total_cents bigint NOT NULL CHECK (total_cents BETWEEN 100 AND 5000000),
    status text NOT NULL DEFAULT 'held' CHECK (status IN ('held', 'paid', 'needs_seat', 'outside')),
    paid_amount_cents bigint CHECK (paid_amount_cents >= 0),
    payment_id uuid UNIQUE,
    paid_at timestamptz,
    folio text NOT NULL CHECK (folio ~ '^[ABCDEFGHJKMNPQRSTUVWXYZ23456789]{6}$'),
    order_token_hash bytea NOT NULL CHECK (octet_length(order_token_hash) = 32),
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (install_id, id),
    UNIQUE (install_id, folio),
    UNIQUE (install_id, order_token_hash),
    FOREIGN KEY (install_id, performance_id, hall_id) REFERENCES performances (install_id, id, hall_id),
    CHECK (
        (status = 'held' AND paid_amount_cents IS NULL AND payment_id IS NULL AND paid_at IS NULL)
        OR (status IN ('paid', 'needs_seat') AND paid_amount_cents IS NOT NULL AND payment_id IS NOT NULL AND paid_at IS NOT NULL)
        OR status = 'outside'
    )
);
CREATE UNIQUE INDEX orders_proposal ON orders (install_id, proposal_id) WHERE proposal_id IS NOT NULL;

CREATE TABLE tickets (
    install_id uuid NOT NULL,
    id uuid NOT NULL,
    order_id uuid NOT NULL,
    performance_id uuid NOT NULL,
    hall_id uuid NOT NULL,
    seat_id uuid,
    zone_number integer NOT NULL CHECK (zone_number BETWEEN 1 AND 9),
    price_cents bigint NOT NULL CHECK (price_cents BETWEEN 100 AND 5000000),
    discount_percent integer NOT NULL DEFAULT 0 CHECK (discount_percent BETWEEN 0 AND 100),
    code text NOT NULL CHECK (char_length(code) = 26),
    checked_in_at timestamptz,
    checked_in_by text,
    checked_in_point uuid,
    PRIMARY KEY (install_id, id),
    UNIQUE (install_id, code),
    FOREIGN KEY (install_id, order_id) REFERENCES orders (install_id, id),
    FOREIGN KEY (install_id, performance_id, hall_id) REFERENCES performances (install_id, id, hall_id),
    FOREIGN KEY (install_id, hall_id, seat_id) REFERENCES seats (install_id, hall_id, id)
);
CREATE INDEX tickets_performance ON tickets (install_id, performance_id, order_id);

CREATE TABLE seat_claims (
    install_id uuid NOT NULL,
    performance_id uuid NOT NULL,
    hall_id uuid NOT NULL,
    seat_id uuid NOT NULL,
    order_id uuid NOT NULL,
    until timestamptz,
    PRIMARY KEY (performance_id, seat_id),
    FOREIGN KEY (install_id, performance_id, hall_id) REFERENCES performances (install_id, id, hall_id),
    FOREIGN KEY (install_id, hall_id, seat_id) REFERENCES seats (install_id, hall_id, id),
    FOREIGN KEY (install_id, order_id) REFERENCES orders (install_id, id)
);
CREATE INDEX active_seat_claims ON seat_claims (install_id, performance_id, until);

CREATE TABLE points (
    install_id uuid NOT NULL,
    point_id uuid NOT NULL,
    name text NOT NULL,
    last_seen timestamptz NOT NULL,
    PRIMARY KEY (install_id, point_id)
);

-- +goose Down
DROP TABLE points;
DROP TABLE seat_claims;
DROP TABLE tickets;
DROP TABLE orders;
DROP TABLE prices;
DROP TABLE performances;
DROP TABLE shows;
DROP TABLE seats;
DROP TABLE zones;
DROP TABLE halls;
DROP TABLE settings;
