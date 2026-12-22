package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"musitify/internal/model"
)

// Library is the Postgres implementation of Repository (songs, likes,
// playlists and actions). It is either pool-bound or transaction-bound.
type Library struct {
	pool *pgxpool.Pool
	db   dbtx
}

var _ Repository = (*Library)(nil)

// Library returns a pool-bound library repository.
func (p *Postgres) Library() *Library {
	return &Library{pool: p.pool, db: p.pool}
}

// WithTx runs fn in a transaction. A tx-bound Library runs fn directly.
func (l *Library) WithTx(ctx context.Context, fn func(r Repository) error) error {
	if _, ok := l.db.(pgx.Tx); ok {
		return fn(l)
	}
	return pgx.BeginFunc(ctx, l.pool, func(tx pgx.Tx) error {
		return fn(&Library{pool: l.pool, db: tx})
	})
}

// WithReadTx runs fn in a REPEATABLE READ READ ONLY transaction (one
// consistent snapshot). A tx-bound Library runs fn directly.
func (l *Library) WithReadTx(ctx context.Context, fn func(r Repository) error) error {
	if _, ok := l.db.(pgx.Tx); ok {
		return fn(l)
	}
	opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgx.BeginTxFunc(ctx, l.pool, opts, func(tx pgx.Tx) error {
		return fn(&Library{pool: l.pool, db: tx})
	})
}

// Savepoint runs fn in a nested transaction (SAVEPOINT) when l is tx-bound,
// otherwise in a new transaction.
func (l *Library) Savepoint(ctx context.Context, fn func(r Repository) error) error {
	tx, ok := l.db.(pgx.Tx)
	if !ok {
		return l.WithTx(ctx, fn)
	}
	return pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
		return fn(&Library{pool: l.pool, db: sp})
	})
}

// LockUser takes a transaction-scoped advisory lock keyed on userID.
func (l *Library) LockUser(ctx context.Context, userID string) error {
	if _, ok := l.db.(pgx.Tx); !ok {
		return errors.New("store: LockUser called outside a transaction")
	}
	_, err := l.db.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, userID)
	return wrap("lock user", err)
}

// ---------------------------------------------------------------------------
// Songs
// ---------------------------------------------------------------------------

const songCols = `id, title, artist, url, added_on`

func scanSong(r pgx.Row, s *model.Song) error {
	return r.Scan(&s.ID, &s.Title, &s.Artist, &s.URL, &s.AddedOn)
}

// GetSongByID returns the song with the given id, or nil.
func (l *Library) GetSongByID(ctx context.Context, id string) (*model.Song, error) {
	return getOne(ctx, l.db, "get song by id", scanSong,
		`SELECT `+songCols+` FROM songs WHERE id = $1`, id)
}

// GetSongByURL returns the song with the given url, or nil.
func (l *Library) GetSongByURL(ctx context.Context, url string) (*model.Song, error) {
	return getOne(ctx, l.db, "get song by url", scanSong,
		`SELECT `+songCols+` FROM songs WHERE url = $1`, url)
}

// GetSongsByIDs returns the songs whose ids are in ids (missing ids are skipped).
func (l *Library) GetSongsByIDs(ctx context.Context, ids []string) ([]model.Song, error) {
	if len(ids) == 0 {
		return []model.Song{}, nil
	}
	return list(ctx, l.db, "get songs by ids", scanSong,
		`SELECT `+songCols+` FROM songs WHERE id = ANY($1) ORDER BY id`, ids)
}

// GetSongsByURLs returns the songs whose urls are in urls (missing urls are skipped).
func (l *Library) GetSongsByURLs(ctx context.Context, urls []string) ([]model.Song, error) {
	if len(urls) == 0 {
		return []model.Song{}, nil
	}
	return list(ctx, l.db, "get songs by urls", scanSong,
		`SELECT `+songCols+` FROM songs WHERE url = ANY($1) ORDER BY id`, urls)
}

// InsertSongsIfAbsent inserts songs, skipping id or url conflicts, and
// returns the inserted rows.
func (l *Library) InsertSongsIfAbsent(ctx context.Context, songs []model.Song) ([]model.Song, error) {
	if len(songs) == 0 {
		return []model.Song{}, nil
	}
	ids := make([]string, len(songs))
	titles := make([]string, len(songs))
	artists := make([]string, len(songs))
	urls := make([]string, len(songs))
	added := make([]*int64, len(songs))
	for i, s := range songs {
		ids[i], titles[i], artists[i], urls[i], added[i] = s.ID, s.Title, s.Artist, s.URL, s.AddedOn
	}
	return list(ctx, l.db, "insert songs", scanSong, `
		INSERT INTO songs (`+songCols+`)
		SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::bigint[])
		ON CONFLICT DO NOTHING
		RETURNING `+songCols, ids, titles, artists, urls, added)
}

// ---------------------------------------------------------------------------
// Song aliases
// ---------------------------------------------------------------------------

// ResolveSongIDs maps each id to itself when it is a song in the user's
// library (user_songs row), else to the user's alias target, else to itself.
func (l *Library) ResolveSongIDs(ctx context.Context, userID string, ids []string) (map[string]string, error) {
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		out[id] = id
	}
	if len(ids) == 0 {
		return out, nil
	}
	type alias struct{ client, song string }
	rows, err := list(ctx, l.db, "resolve song ids", func(r pgx.Row, a *alias) error {
		return r.Scan(&a.client, &a.song)
	}, `
		SELECT a.client_id, a.song_id FROM song_aliases a
		WHERE a.user_id = $1 AND a.client_id = ANY($2)
		  AND NOT EXISTS (SELECT 1 FROM user_songs us WHERE us.user_id = $1 AND us.song_id = a.client_id)`,
		userID, ids)
	if err != nil {
		return nil, err
	}
	for _, a := range rows {
		out[a.client] = a.song
	}
	return out, nil
}

// InsertSongAliases records aliases for userID; the latest mapping for a
// client id wins.
func (l *Library) InsertSongAliases(ctx context.Context, userID string, aliases map[string]string) error {
	if len(aliases) == 0 {
		return nil
	}
	clients := make([]string, 0, len(aliases))
	songs := make([]string, 0, len(aliases))
	for c, s := range aliases {
		clients, songs = append(clients, c), append(songs, s)
	}
	_, err := l.db.Exec(ctx, `
		INSERT INTO song_aliases (user_id, client_id, song_id)
		SELECT $1, c, s FROM unnest($2::text[], $3::text[]) AS t(c, s)
		ON CONFLICT (user_id, client_id) DO UPDATE SET song_id = EXCLUDED.song_id`, userID, clients, songs)
	return wrap("insert song aliases", err)
}

// InsertSong inserts s. Returns ErrDuplicate on id or url conflict.
func (l *Library) InsertSong(ctx context.Context, s model.Song) error {
	_, err := l.db.Exec(ctx,
		`INSERT INTO songs (`+songCols+`) VALUES ($1, $2, $3, $4, $5)`,
		s.ID, s.Title, s.Artist, s.URL, s.AddedOn)
	return wrap("insert song", err)
}

// ---------------------------------------------------------------------------
// User songs
// ---------------------------------------------------------------------------

const userSongCols = `id, user_id, song_id, added_on, last_modified, deleted`

func scanUserSong(r pgx.Row, us *model.UserSong) error {
	return r.Scan(&us.ID, &us.UserID, &us.SongID, &us.AddedOn, &us.LastModified, &us.Deleted)
}

// GetUserSong returns the user's row for songID, or nil.
func (l *Library) GetUserSong(ctx context.Context, userID, songID string) (*model.UserSong, error) {
	return getOne(ctx, l.db, "get user song", scanUserSong,
		`SELECT `+userSongCols+` FROM user_songs WHERE user_id = $1 AND song_id = $2`,
		userID, songID)
}

// ListUserSongs returns all of the user's rows (including deleted), ordered by id.
func (l *Library) ListUserSongs(ctx context.Context, userID string) ([]model.UserSong, error) {
	return list(ctx, l.db, "list user songs", scanUserSong,
		`SELECT `+userSongCols+` FROM user_songs WHERE user_id = $1 ORDER BY id`, userID)
}

// InsertUserSong inserts us (us.ID is ignored). Returns ErrDuplicate on conflict.
func (l *Library) InsertUserSong(ctx context.Context, us model.UserSong) error {
	_, err := l.db.Exec(ctx, `
		INSERT INTO user_songs (user_id, song_id, added_on, last_modified, deleted)
		VALUES ($1, $2, $3, $4, $5)`,
		us.UserID, us.SongID, us.AddedOn, us.LastModified, us.Deleted)
	return wrap("insert user song", err)
}

// InsertUserSongs inserts rows, skipping existing (user_id, song_id) pairs.
func (l *Library) InsertUserSongs(ctx context.Context, rows []model.UserSong) error {
	if len(rows) == 0 {
		return nil
	}
	users := make([]string, len(rows))
	songs := make([]string, len(rows))
	added := make([]int64, len(rows))
	lm := make([]int64, len(rows))
	del := make([]bool, len(rows))
	for i, r := range rows {
		users[i], songs[i], added[i], lm[i], del[i] = r.UserID, r.SongID, r.AddedOn, r.LastModified, r.Deleted
	}
	_, err := l.db.Exec(ctx, `
		INSERT INTO user_songs (user_id, song_id, added_on, last_modified, deleted)
		SELECT * FROM unnest($1::text[], $2::text[], $3::bigint[], $4::bigint[], $5::bool[])
		ON CONFLICT (user_id, song_id) DO NOTHING`, users, songs, added, lm, del)
	return wrap("insert user songs", err)
}

// UpdateUserSong updates last_modified and deleted for the row with us.ID.
func (l *Library) UpdateUserSong(ctx context.Context, us model.UserSong) error {
	_, err := l.db.Exec(ctx,
		`UPDATE user_songs SET last_modified = $2, deleted = $3 WHERE id = $1`,
		us.ID, us.LastModified, us.Deleted)
	return wrap("update user song", err)
}

// ---------------------------------------------------------------------------
// Playlists
// ---------------------------------------------------------------------------

const playlistCols = `id, user_id, name, created_on, last_modified, deleted`

func scanPlaylist(r pgx.Row, p *model.Playlist) error {
	return r.Scan(&p.ID, &p.UserID, &p.Name, &p.CreatedOn, &p.LastModified, &p.Deleted)
}

// GetPlaylistByID returns the user's playlist with the given id, or nil.
func (l *Library) GetPlaylistByID(ctx context.Context, userID, id string) (*model.Playlist, error) {
	return getOne(ctx, l.db, "get playlist by id", scanPlaylist,
		`SELECT `+playlistCols+` FROM playlists WHERE user_id = $1 AND id = $2`,
		userID, id)
}

// GetPlaylistByName returns the user's non-deleted playlist with the given
// name, or nil.
func (l *Library) GetPlaylistByName(ctx context.Context, userID, name string) (*model.Playlist, error) {
	return getOne(ctx, l.db, "get playlist by name", scanPlaylist,
		`SELECT `+playlistCols+` FROM playlists WHERE user_id = $1 AND name = $2 AND NOT deleted`,
		userID, name)
}

// GetPlaylistOwners returns id -> user_id for the playlists in ids that exist.
func (l *Library) GetPlaylistOwners(ctx context.Context, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	type owner struct{ id, user string }
	rows, err := list(ctx, l.db, "get playlist owners", func(r pgx.Row, o *owner) error {
		return r.Scan(&o.id, &o.user)
	}, `SELECT id, user_id FROM playlists WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for _, o := range rows {
		out[o.id] = o.user
	}
	return out, nil
}

// ListPlaylists returns all of the user's playlists (including deleted),
// ordered by created_on, then id.
func (l *Library) ListPlaylists(ctx context.Context, userID string) ([]model.Playlist, error) {
	return list(ctx, l.db, "list playlists", scanPlaylist,
		`SELECT `+playlistCols+` FROM playlists WHERE user_id = $1 ORDER BY created_on, id`, userID)
}

// InsertPlaylists inserts all rows. Returns ErrDuplicate on any conflict.
func (l *Library) InsertPlaylists(ctx context.Context, ps []model.Playlist) error {
	if len(ps) == 0 {
		return nil
	}
	ids := make([]string, len(ps))
	users := make([]string, len(ps))
	names := make([]string, len(ps))
	created := make([]int64, len(ps))
	lm := make([]int64, len(ps))
	del := make([]bool, len(ps))
	for i, p := range ps {
		ids[i], users[i], names[i], created[i], lm[i], del[i] = p.ID, p.UserID, p.Name, p.CreatedOn, p.LastModified, p.Deleted
	}
	_, err := l.db.Exec(ctx, `
		INSERT INTO playlists (`+playlistCols+`)
		SELECT * FROM unnest($1::text[], $2::text[], $3::text[], $4::bigint[], $5::bigint[], $6::bool[])`,
		ids, users, names, created, lm, del)
	return wrap("insert playlists", err)
}

// InsertPlaylist inserts p. Returns ErrDuplicate on id or active (user_id, name) conflict.
func (l *Library) InsertPlaylist(ctx context.Context, p model.Playlist) error {
	_, err := l.db.Exec(ctx,
		`INSERT INTO playlists (`+playlistCols+`) VALUES ($1, $2, $3, $4, $5, $6)`,
		p.ID, p.UserID, p.Name, p.CreatedOn, p.LastModified, p.Deleted)
	return wrap("insert playlist", err)
}

// UpdatePlaylist updates last_modified and deleted for the row with p.ID.
func (l *Library) UpdatePlaylist(ctx context.Context, p model.Playlist) error {
	_, err := l.db.Exec(ctx,
		`UPDATE playlists SET last_modified = $2, deleted = $3 WHERE id = $1`,
		p.ID, p.LastModified, p.Deleted)
	return wrap("update playlist", err)
}

// ---------------------------------------------------------------------------
// Playlist songs
// ---------------------------------------------------------------------------

const playlistSongCols = `id, playlist_id, song_id, position, added_on, last_modified, deleted`

func scanPlaylistSong(r pgx.Row, ps *model.PlaylistSong) error {
	return r.Scan(&ps.ID, &ps.PlaylistID, &ps.SongID, &ps.Position, &ps.AddedOn, &ps.LastModified, &ps.Deleted)
}

// GetPlaylistSong returns the row for songID in playlistID, or nil.
func (l *Library) GetPlaylistSong(ctx context.Context, playlistID, songID string) (*model.PlaylistSong, error) {
	return getOne(ctx, l.db, "get playlist song", scanPlaylistSong,
		`SELECT `+playlistSongCols+` FROM playlist_songs WHERE playlist_id = $1 AND song_id = $2`,
		playlistID, songID)
}

// ListPlaylistSongs returns all rows (including deleted) of the given
// playlists, ordered by playlist_id, position, id.
func (l *Library) ListPlaylistSongs(ctx context.Context, playlistIDs []string) ([]model.PlaylistSong, error) {
	if len(playlistIDs) == 0 {
		return []model.PlaylistSong{}, nil
	}
	return list(ctx, l.db, "list playlist songs", scanPlaylistSong,
		`SELECT `+playlistSongCols+` FROM playlist_songs
		 WHERE playlist_id = ANY($1) ORDER BY playlist_id, position, id`, playlistIDs)
}

// InsertPlaylistSong inserts ps (ps.ID is ignored). Returns ErrDuplicate on conflict.
func (l *Library) InsertPlaylistSong(ctx context.Context, ps model.PlaylistSong) error {
	_, err := l.db.Exec(ctx, `
		INSERT INTO playlist_songs (playlist_id, song_id, position, added_on, last_modified, deleted)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		ps.PlaylistID, ps.SongID, ps.Position, ps.AddedOn, ps.LastModified, ps.Deleted)
	return wrap("insert playlist song", err)
}

// InsertPlaylistSongs inserts rows, skipping existing (playlist_id, song_id) pairs.
func (l *Library) InsertPlaylistSongs(ctx context.Context, rows []model.PlaylistSong) error {
	if len(rows) == 0 {
		return nil
	}
	pls := make([]string, len(rows))
	songs := make([]string, len(rows))
	pos := make([]int32, len(rows))
	added := make([]int64, len(rows))
	lm := make([]int64, len(rows))
	del := make([]bool, len(rows))
	for i, r := range rows {
		pls[i], songs[i], pos[i], added[i], lm[i], del[i] = r.PlaylistID, r.SongID, int32(r.Position), r.AddedOn, r.LastModified, r.Deleted
	}
	_, err := l.db.Exec(ctx, `
		INSERT INTO playlist_songs (playlist_id, song_id, position, added_on, last_modified, deleted)
		SELECT * FROM unnest($1::text[], $2::text[], $3::int[], $4::bigint[], $5::bigint[], $6::bool[])
		ON CONFLICT (playlist_id, song_id) DO NOTHING`, pls, songs, pos, added, lm, del)
	return wrap("insert playlist songs", err)
}

// UpdatePlaylistSong updates position, last_modified and deleted for the row with ps.ID.
func (l *Library) UpdatePlaylistSong(ctx context.Context, ps model.PlaylistSong) error {
	_, err := l.db.Exec(ctx,
		`UPDATE playlist_songs SET position = $2, last_modified = $3, deleted = $4 WHERE id = $1`,
		ps.ID, ps.Position, ps.LastModified, ps.Deleted)
	return wrap("update playlist song", err)
}

// ---------------------------------------------------------------------------
// Actions
// ---------------------------------------------------------------------------

const actionCols = `id, user_id, device_id, uuid, type, song_uuid, playlist_uuid, payload, created_at`

func scanAction(r pgx.Row, a *model.UserAction) error {
	return r.Scan(&a.ID, &a.UserID, &a.DeviceID, &a.UUID, &a.Type,
		&a.SongUUID, &a.PlaylistUUID, &a.Payload, &a.CreatedAt)
}

// InsertActions inserts actions in order (one batch round trip), skipping
// any whose (user_id, uuid) already exists, and returns the newly inserted
// ones with ID set, in input order.
func (l *Library) InsertActions(ctx context.Context, actions []model.UserAction) ([]model.UserAction, error) {
	out := make([]model.UserAction, 0, len(actions))
	if len(actions) == 0 {
		return out, nil
	}
	b := &pgx.Batch{}
	for _, a := range actions {
		b.Queue(`
			INSERT INTO user_actions (user_id, device_id, uuid, type, song_uuid, playlist_uuid, payload, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (user_id, uuid) DO NOTHING
			RETURNING id`,
			a.UserID, a.DeviceID, a.UUID, string(a.Type), a.SongUUID, a.PlaylistUUID, a.Payload, a.CreatedAt)
	}
	br := l.db.SendBatch(ctx, b)
	for _, a := range actions {
		err := br.QueryRow().Scan(&a.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			continue // already stored
		}
		if err != nil {
			_ = br.Close()
			return nil, wrap("insert action", err)
		}
		out = append(out, a)
	}
	if err := br.Close(); err != nil {
		return nil, wrap("insert actions", err)
	}
	return out, nil
}

// ListActionsAfter returns the user's actions with id > afterID, ordered by
// created_at, then id.
func (l *Library) ListActionsAfter(ctx context.Context, userID string, afterID int64) ([]model.UserAction, error) {
	return list(ctx, l.db, "list actions", scanAction,
		`SELECT `+actionCols+` FROM user_actions
		 WHERE user_id = $1 AND id > $2 ORDER BY created_at, id`, userID, afterID)
}

// ListActionsPage returns at most limit of the user's actions with
// id > afterID, ordered by id.
func (l *Library) ListActionsPage(ctx context.Context, userID string, afterID int64, limit int) ([]model.UserAction, error) {
	return list(ctx, l.db, "list actions page", scanAction,
		`SELECT `+actionCols+` FROM user_actions
		 WHERE user_id = $1 AND id > $2 ORDER BY id LIMIT $3`, userID, afterID, limit)
}
