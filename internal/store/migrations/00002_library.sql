-- +goose Up
CREATE TABLE songs (
    id       TEXT PRIMARY KEY,
    title    TEXT NOT NULL,
    artist   TEXT NOT NULL,
    url      TEXT NOT NULL UNIQUE,
    added_on BIGINT NULL
);

CREATE TABLE user_songs (
    id            BIGSERIAL PRIMARY KEY,
    user_id       TEXT    NOT NULL,
    song_id       TEXT    NOT NULL REFERENCES songs (id),
    added_on      BIGINT  NOT NULL,
    last_modified BIGINT  NOT NULL DEFAULT 0,
    deleted       BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (user_id, song_id)
);

CREATE TABLE playlists (
    id            TEXT PRIMARY KEY,
    user_id       TEXT    NOT NULL,
    name          TEXT    NOT NULL,
    created_on    BIGINT  NOT NULL,
    last_modified BIGINT  NOT NULL DEFAULT 0,
    deleted       BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (user_id, name)
);

CREATE TABLE playlist_songs (
    id            BIGSERIAL PRIMARY KEY,
    playlist_id   TEXT    NOT NULL REFERENCES playlists (id),
    song_id       TEXT    NOT NULL REFERENCES songs (id),
    position      INT     NOT NULL,
    added_on      BIGINT  NOT NULL,
    last_modified BIGINT  NOT NULL DEFAULT 0,
    deleted       BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (playlist_id, song_id)
);

CREATE TABLE user_actions (
    id            BIGSERIAL PRIMARY KEY,
    user_id       TEXT   NOT NULL,
    device_id     TEXT   NOT NULL DEFAULT '',
    uuid          TEXT   NOT NULL UNIQUE,
    type          TEXT   NOT NULL,
    song_uuid     TEXT   NULL,
    playlist_uuid TEXT   NULL,
    payload       TEXT   NULL,
    created_at    BIGINT NOT NULL
);

CREATE INDEX user_actions_user_id_id_idx ON user_actions (user_id, id);

-- +goose Down
DROP TABLE user_actions;
DROP TABLE playlist_songs;
DROP TABLE playlists;
DROP TABLE user_songs;
DROP TABLE songs;
