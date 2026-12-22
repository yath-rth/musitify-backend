// Package model holds the DB entities and wire DTOs.
//
// Wire DTO JSON names intentionally mix snake_case and camelCase to match the
// README contract. Do not "fix" them.
package model

import "fmt"

// ---------------------------------------------------------------------------
// Action types
// ---------------------------------------------------------------------------

type ActionType string

const (
	SongLiked               ActionType = "SONG_LIKED"
	SongUnliked             ActionType = "SONG_UNLIKED"
	PlaylistCreated         ActionType = "PLAYLIST_CREATED"
	PlaylistDeleted         ActionType = "PLAYLIST_DELETED"
	SongAddedToPlaylist     ActionType = "SONG_ADDED_TO_PLAYLIST"
	SongRemovedFromPlaylist ActionType = "SONG_REMOVED_FROM_PLAYLIST"
	PlaylistSongReordered   ActionType = "PLAYLIST_SONG_REORDERED"
)

// Valid reports whether t is a known action type.
func (t ActionType) Valid() bool {
	switch t {
	case SongLiked, SongUnliked, PlaylistCreated, PlaylistDeleted,
		SongAddedToPlaylist, SongRemovedFromPlaylist, PlaylistSongReordered:
		return true
	}
	return false
}

// UnmarshalText rejects unknown action types (mirrors the Java enum binding).
func (t *ActionType) UnmarshalText(b []byte) error {
	v := ActionType(b)
	if !v.Valid() {
		return fmt.Errorf("unknown action type %q", string(b))
	}
	*t = v
	return nil
}

// ---------------------------------------------------------------------------
// DB entities
// ---------------------------------------------------------------------------

// Song is a row in songs. Songs are global and canonical by URL (unique).
// A user's client-side id for a song may differ from ID; see song_aliases.
type Song struct {
	ID      string
	Title   string
	Artist  string
	URL     string
	AddedOn *int64 // server time the song row was created (ms)
}

// UserSong is a row in user_songs: a song in a user's liked songs.
type UserSong struct {
	ID           int64 // serial, assigned by DB
	UserID       string
	SongID       string
	AddedOn      int64 // the client's downloaded_at (ms)
	LastModified int64 // createdAt of last applied action (ms), for LWW
	Deleted      bool
}

// Playlist is a row in playlists. (UserID, Name) is unique among
// non-deleted playlists.
type Playlist struct {
	ID           string
	UserID       string
	Name         string
	CreatedOn    int64
	LastModified int64
	Deleted      bool
}

// PlaylistSong is a row in playlist_songs. (PlaylistID, SongID) is unique.
type PlaylistSong struct {
	ID           int64 // serial, assigned by DB
	PlaylistID   string
	SongID       string
	Position     int
	AddedOn      int64
	LastModified int64
	Deleted      bool
}

// UserAction is a row in user_actions. ID is the server-assigned sequence
// (exposed as localId). (UserID, UUID) is unique.
type UserAction struct {
	ID           int64
	UserID       string
	DeviceID     string
	UUID         string
	Type         ActionType
	SongUUID     *string
	PlaylistUUID *string
	Payload      *string
	CreatedAt    int64
}

// ---------------------------------------------------------------------------
// Wire DTOs
// ---------------------------------------------------------------------------

type SongDTO struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Artist       string `json:"artist"`
	URL          string `json:"url"`
	DownloadedAt *int64 `json:"downloaded_at"`
}

type PlaylistDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedOn int64  `json:"created_on"`
}

type PlaylistSongDTO struct {
	PlaylistID string `json:"playlist_id"`
	SongID     string `json:"song_id"`
	Position   int    `json:"position"`
	AddedOn    int64  `json:"added_on"`
}

type UserActionDTO struct {
	LocalID      int64      `json:"localId"`
	ActionUUID   string     `json:"actionUuid"`
	Type         ActionType `json:"type"`
	SongUUID     *string    `json:"songUuid"`
	PlaylistUUID *string    `json:"playlistUuid"`
	Payload      *string    `json:"payload"`
	CreatedAt    int64      `json:"createdAt"`
}

// BootstrapRequest is the body of POST /sync/bootstrap.
type BootstrapRequest struct {
	DeviceID      string            `json:"device_id"`
	Songs         []SongDTO         `json:"songs"`
	Playlists     []PlaylistDTO     `json:"playlists"`
	PlaylistSongs []PlaylistSongDTO `json:"playlist_songs"`
}

// LibraryResponse is the body of GET /sync. Lists must never be nil (encode as []).
type LibraryResponse struct {
	LikedSongs    []SongDTO         `json:"likedSongs"`
	Playlists     []PlaylistDTO     `json:"playlists"`
	PlaylistSongs []PlaylistSongDTO `json:"playlist_songs"`
}

// PushActionsRequest is the body of POST /actions.
type PushActionsRequest struct {
	DeviceID string          `json:"deviceId"`
	Actions  []UserActionDTO `json:"actions"`
}

// ActionsResponse is the body of GET /actions. Actions must never be nil.
// HasMore is set only when the request had a limit (omitted otherwise).
type ActionsResponse struct {
	Actions []UserActionDTO `json:"actions"`
	HasMore *bool           `json:"hasMore,omitempty"`
}
