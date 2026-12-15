-- +goose Up
CREATE TABLE team_members (
    install_id uuid NOT NULL,
    member_id text NOT NULL,
    name text CHECK (name IS NULL OR char_length(name) BETWEEN 1 AND 40),
    first_seen timestamptz NOT NULL,
    last_seen timestamptz NOT NULL,
    PRIMARY KEY (install_id, member_id)
);

CREATE TABLE point_shows (
    install_id uuid NOT NULL,
    point_id uuid NOT NULL,
    show_id uuid NOT NULL,
    PRIMARY KEY (install_id, point_id),
    FOREIGN KEY (install_id, point_id) REFERENCES points (install_id, point_id),
    FOREIGN KEY (install_id, show_id) REFERENCES shows (install_id, id)
);

ALTER TABLE orders ADD COLUMN refund_requested boolean NOT NULL DEFAULT false;
ALTER TABLE orders ADD COLUMN refunded_at timestamptz;

-- +goose Down
ALTER TABLE orders DROP COLUMN refunded_at;
ALTER TABLE orders DROP COLUMN refund_requested;
DROP TABLE point_shows;
DROP TABLE team_members;
