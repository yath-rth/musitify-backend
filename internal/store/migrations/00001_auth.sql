-- +goose Up
CREATE TABLE users (
    id                  TEXT PRIMARY KEY,
    username            TEXT   NOT NULL,
    password_hash       TEXT   NOT NULL,
    created_at          BIGINT NOT NULL,
    password_changed_at BIGINT NOT NULL
);

CREATE UNIQUE INDEX users_username_lower_key ON users (lower(username));

-- One row per logged-in device. Deleting the row revokes the device.
CREATE TABLE devices (
    user_id      TEXT   NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    device_id    TEXT   NOT NULL,
    name         TEXT   NOT NULL,
    token_hash   BYTEA  NOT NULL UNIQUE,
    created_at   BIGINT NOT NULL,
    last_seen_at BIGINT NOT NULL,
    expires_at   BIGINT NOT NULL,
    PRIMARY KEY (user_id, device_id)
);

CREATE INDEX devices_expires_at_idx ON devices (expires_at);

-- +goose Down
DROP TABLE devices;
DROP TABLE users;
