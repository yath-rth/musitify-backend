// Package store is the Postgres data-access layer.
//
// Repository is the contract the service layer depends on. The Postgres
// implementation lives in library.go; tests may provide in-memory fakes.
package store

import (
	"context"
	"errors"

	"musitify/internal/model"
)

// ErrDuplicate is returned when a unique constraint is violated
// (e.g. duplicate song url, duplicate playlist id).
var ErrDuplicate = errors.New("duplicate key")

// Repository is the data-access contract.
//
// Get* methods return (nil, nil) when the row does not exist.
// List* methods return an empty (non-nil) slice when there are no rows.
// Batch Insert* methods accept an empty slice and do nothing.
type Repository interface {
	// WithTx runs fn inside a transaction. If fn returns an error the
	// transaction is rolled back, otherwise committed. The Repository passed
	// to fn is bound to the transaction. Calling WithTx on a tx-bound
	// Repository just runs fn with the same repository (no nesting).
	WithTx(ctx context.Context, fn func(r Repository) error) error
	// WithReadTx runs fn inside a REPEATABLE READ READ ONLY transaction, so
	// every read in fn sees one consistent snapshot. On a tx-bound
	// Repository it just runs fn with the same repository.
	WithReadTx(ctx context.Context, fn func(r Repository) error) error
	// Savepoint runs fn inside a nested transaction (SAVEPOINT). If fn
	// returns an error, only fn's changes are rolled back and the error is
	// returned; the outer transaction stays usable. On a pool-bound
	// Repository it behaves like WithTx.
	Savepoint(ctx context.Context, fn func(r Repository) error) error
	// LockUser takes a transaction-scoped exclusive lock for userID
	// (pg_advisory_xact_lock). Serializes library writes and action id
	// assignment per user. Must be called inside WithTx.
	LockUser(ctx context.Context, userID string) error

	// Songs (global, canonical by url)
	GetSongByID(ctx context.Context, id string) (*model.Song, error)
	GetSongByURL(ctx context.Context, url string) (*model.Song, error)
	GetSongsByIDs(ctx context.Context, ids []string) ([]model.Song, error)
	GetSongsByURLs(ctx context.Context, urls []string) ([]model.Song, error)
	// InsertSong inserts s. Returns ErrDuplicate on id or url conflict.
	InsertSong(ctx context.Context, s model.Song) error
	// InsertSongsIfAbsent inserts songs, silently skipping any whose id or
	// url already exists, and returns the rows actually inserted.
	InsertSongsIfAbsent(ctx context.Context, songs []model.Song) ([]model.Song, error)

	// Song aliases (per-user client id -> canonical song id)
	// ResolveSongIDs maps each client song id for userID to a canonical id:
	//  1. the id itself if the user has a user_songs row for it (a canonical
	//     id in the user's library, e.g. adopted from GET /sync);
	//  2. otherwise the user's alias target for it;
	//  3. otherwise the id itself. Existence is not checked.
	ResolveSongIDs(ctx context.Context, userID string, ids []string) (map[string]string, error)
	// InsertSongAliases records clientID -> songID aliases for userID. An
	// existing alias for the same client id is replaced (latest wins).
	InsertSongAliases(ctx context.Context, userID string, aliases map[string]string) error

	// Liked songs (user_songs)
	GetUserSong(ctx context.Context, userID, songID string) (*model.UserSong, error)
	ListUserSongs(ctx context.Context, userID string) ([]model.UserSong, error)
	InsertUserSong(ctx context.Context, us model.UserSong) error
	// InsertUserSongs inserts rows (IDs ignored), skipping existing
	// (user_id, song_id) pairs.
	InsertUserSongs(ctx context.Context, rows []model.UserSong) error
	// UpdateUserSong updates last_modified and deleted for the row with us.ID.
	UpdateUserSong(ctx context.Context, us model.UserSong) error

	// Playlists
	GetPlaylistByID(ctx context.Context, userID, id string) (*model.Playlist, error)
	// GetPlaylistByName returns the user's non-deleted playlist with name.
	GetPlaylistByName(ctx context.Context, userID, name string) (*model.Playlist, error)
	// GetPlaylistOwners returns playlist id -> owning user id for the ids
	// that exist (any user, including deleted playlists).
	GetPlaylistOwners(ctx context.Context, ids []string) (map[string]string, error)
	ListPlaylists(ctx context.Context, userID string) ([]model.Playlist, error)
	// InsertPlaylist inserts p. Returns ErrDuplicate on id or active-name conflict.
	InsertPlaylist(ctx context.Context, p model.Playlist) error
	// InsertPlaylists inserts all rows. Returns ErrDuplicate on any conflict.
	InsertPlaylists(ctx context.Context, ps []model.Playlist) error
	// UpdatePlaylist updates last_modified and deleted for the row with p.ID.
	UpdatePlaylist(ctx context.Context, p model.Playlist) error

	// Playlist contents (playlist_songs)
	GetPlaylistSong(ctx context.Context, playlistID, songID string) (*model.PlaylistSong, error)
	ListPlaylistSongs(ctx context.Context, playlistIDs []string) ([]model.PlaylistSong, error)
	InsertPlaylistSong(ctx context.Context, ps model.PlaylistSong) error
	// InsertPlaylistSongs inserts rows (IDs ignored), skipping existing
	// (playlist_id, song_id) pairs.
	InsertPlaylistSongs(ctx context.Context, rows []model.PlaylistSong) error
	// UpdatePlaylistSong updates position, last_modified and deleted for the row with ps.ID.
	UpdatePlaylistSong(ctx context.Context, ps model.PlaylistSong) error

	// Actions
	// InsertActions inserts actions in order, skipping any whose
	// (user_id, uuid) already exists (also within the batch), and returns
	// only the newly inserted ones with ID set, in input order.
	InsertActions(ctx context.Context, actions []model.UserAction) ([]model.UserAction, error)
	// ListActionsAfter returns the user's actions with id > afterID,
	// ordered by created_at, then id.
	ListActionsAfter(ctx context.Context, userID string, afterID int64) ([]model.UserAction, error)
	// ListActionsPage returns at most limit of the user's actions with
	// id > afterID, ordered by id.
	ListActionsPage(ctx context.Context, userID string, afterID int64, limit int) ([]model.UserAction, error)
}
