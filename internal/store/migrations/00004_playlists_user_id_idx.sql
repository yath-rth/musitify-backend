-- +goose Up

-- ListPlaylists / bootstrap read all of a user's playlists (including
-- deleted ones); the partial unique index on (user_id, name) only covers
-- non-deleted rows.
CREATE INDEX playlists_user_id_idx ON playlists (user_id);

-- NOTE on 00003 (which must not be edited): its Down migration is lossy and
-- can fail on real data. It restores the global UNIQUE (uuid) on
-- user_actions, which fails once two accounts have used the same action
-- uuid, and the UNIQUE (user_id, name) on playlists, which fails once a user
-- has a deleted playlist sharing its name with another playlist. It also
-- drops song_aliases, losing every alias. Deduplicate those rows manually
-- before rolling back past 00003.

-- +goose Down
DROP INDEX playlists_user_id_idx;
