-- +goose Up

-- Per-user mapping from a client-generated song id to the canonical (global)
-- song id. Songs are canonical by url; when a client's id differs from the
-- canonical one, later references from that user resolve through this table.
CREATE TABLE song_aliases (
    user_id   TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    client_id TEXT NOT NULL,
    song_id   TEXT NOT NULL REFERENCES songs (id),
    PRIMARY KEY (user_id, client_id)
);

-- Playlist names are unique only among a user's non-deleted playlists, so a
-- deleted name can be reused by a new playlist.
ALTER TABLE playlists DROP CONSTRAINT playlists_user_id_name_key;
CREATE UNIQUE INDEX playlists_user_id_name_active_key ON playlists (user_id, name) WHERE NOT deleted;

-- Action uuids are unique per user (retries are idempotent per account).
ALTER TABLE user_actions DROP CONSTRAINT user_actions_uuid_key;
ALTER TABLE user_actions ADD CONSTRAINT user_actions_user_id_uuid_key UNIQUE (user_id, uuid);

-- Deleting a playlist row removes its contents.
ALTER TABLE playlist_songs DROP CONSTRAINT playlist_songs_playlist_id_fkey;
ALTER TABLE playlist_songs ADD CONSTRAINT playlist_songs_playlist_id_fkey
    FOREIGN KEY (playlist_id) REFERENCES playlists (id) ON DELETE CASCADE;

-- Library rows belong to a user account. NOT VALID: legacy rows without a
-- matching user don't block the migration; new rows are checked.
ALTER TABLE user_songs ADD CONSTRAINT user_songs_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE NOT VALID;
ALTER TABLE playlists ADD CONSTRAINT playlists_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE NOT VALID;
ALTER TABLE user_actions ADD CONSTRAINT user_actions_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE NOT VALID;

-- +goose Down
ALTER TABLE user_actions DROP CONSTRAINT user_actions_user_id_fkey;
ALTER TABLE playlists DROP CONSTRAINT playlists_user_id_fkey;
ALTER TABLE user_songs DROP CONSTRAINT user_songs_user_id_fkey;

ALTER TABLE playlist_songs DROP CONSTRAINT playlist_songs_playlist_id_fkey;
ALTER TABLE playlist_songs ADD CONSTRAINT playlist_songs_playlist_id_fkey
    FOREIGN KEY (playlist_id) REFERENCES playlists (id);

ALTER TABLE user_actions DROP CONSTRAINT user_actions_user_id_uuid_key;
ALTER TABLE user_actions ADD CONSTRAINT user_actions_uuid_key UNIQUE (uuid);

DROP INDEX playlists_user_id_name_active_key;
ALTER TABLE playlists ADD CONSTRAINT playlists_user_id_name_key UNIQUE (user_id, name);

DROP TABLE song_aliases;
