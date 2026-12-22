package service

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"musitify/internal/model"
	"musitify/internal/store"
)

// Payload shapes. Pointer fields make missing required fields detectable.
type (
	songLikedPayload struct {
		URL          *string `json:"url"`
		Title        *string `json:"title"`
		Artist       *string `json:"artist"`
		DownloadedAt *int64  `json:"downloaded_at"`
	}
	playlistCreatedPayload struct {
		Name      *string `json:"name"`
		CreatedAt *int64  `json:"created_at"`
	}
	// positionPayload is the payload of SONG_ADDED_TO_PLAYLIST and
	// PLAYLIST_SONG_REORDERED.
	positionPayload struct {
		Position *int `json:"position"`
	}
)

// decodePayload unmarshals the action's payload into v.
func decodePayload(a model.UserAction, v any) error {
	if a.Payload == nil {
		return skipf("missing payload")
	}
	if err := json.Unmarshal([]byte(*a.Payload), v); err != nil {
		return skipf("invalid payload: %v", err)
	}
	return nil
}

// require returns a skip error naming the first nil (or empty string) field.
func require(fields ...any) error {
	for i := 0; i < len(fields); i += 2 {
		name, v := fields[i].(string), fields[i+1]
		var missing bool
		switch p := v.(type) {
		case *string:
			missing = p == nil || *p == ""
		case *int64:
			missing = p == nil
		case *int:
			missing = p == nil
		}
		if missing {
			return skipf("missing required field %s", name)
		}
	}
	return nil
}

// checkFields returns a skip error for the first payload string that can't
// be stored (NUL, invalid UTF-8, too long). Arguments are (name, value, max)
// triples.
func checkFields(fields ...any) error {
	for i := 0; i < len(fields); i += 3 {
		name, v, max := fields[i].(string), fields[i+1].(string), fields[i+2].(int)
		if msg := checkText(v, max); msg != "" {
			return skipf("%s %s", name, msg)
		}
	}
	return nil
}

// checkPositionField returns a skip error when p doesn't fit the column.
func checkPositionField(p int) error {
	if !checkPosition(p) {
		return skipf("position out of range")
	}
	return nil
}

// ensureSongs makes sure a song exists for every url in want (urls must be
// unique; ID is the client's preferred id) and returns url -> canonical id.
// A missing song is created with the client's id, or with a fresh UUID when
// that id is already used by a song with another url. Inserts are done in
// url order so concurrent transactions take the unique-index locks in the
// same order (fewer deadlocks).
func ensureSongs(ctx context.Context, r store.Repository, want []model.Song) (map[string]string, error) {
	out := make(map[string]string, len(want))
	pending := append([]model.Song(nil), want...)
	sort.Slice(pending, func(i, j int) bool { return pending[i].URL < pending[j].URL })
	for attempt := 0; len(pending) > 0; attempt++ {
		if attempt == 3 {
			return nil, errors.New("could not create songs after retries") // not a skip: retry later
		}
		urls := make([]string, len(pending))
		for i, s := range pending {
			urls[i] = s.URL
		}
		existing, err := r.GetSongsByURLs(ctx, urls)
		if err != nil {
			return nil, err
		}
		for _, s := range existing {
			out[s.URL] = s.ID
		}
		var missing []model.Song
		for _, s := range pending {
			if _, ok := out[s.URL]; !ok {
				missing = append(missing, s)
			}
		}
		if len(missing) == 0 {
			break
		}

		taken := map[string]bool{}
		if attempt == 0 {
			ids := make([]string, len(missing))
			for i, s := range missing {
				ids[i] = s.ID
			}
			found, err := r.GetSongsByIDs(ctx, ids)
			if err != nil {
				return nil, err
			}
			for _, s := range found {
				taken[s.ID] = true // used by a song with another url
			}
		}
		used := map[string]bool{}
		for i := range missing {
			id := missing[i].ID
			if attempt > 0 || id == "" || taken[id] || used[id] {
				missing[i].ID = newUUID()
			}
			used[missing[i].ID] = true
		}
		inserted, err := r.InsertSongsIfAbsent(ctx, missing)
		if err != nil {
			return nil, err
		}
		for _, s := range inserted {
			out[s.URL] = s.ID
		}
		// Rows skipped by a concurrent insert are re-read (same url) or
		// retried with a fresh id (id clash) on the next iteration.
		pending = pending[:0]
		for _, s := range missing {
			if _, ok := out[s.URL]; !ok {
				pending = append(pending, s)
			}
		}
	}
	return out, nil
}

// resolveSong maps a client song id to the canonical id for userID.
func resolveSong(ctx context.Context, r store.Repository, userID, id string) (string, error) {
	m, err := r.ResolveSongIDs(ctx, userID, []string{id})
	if err != nil {
		return "", err
	}
	return m[id], nil
}

// applyAction applies a single stored action to the user's library using
// last-write-wins on a.CreatedAt. Errors wrapping errSkip mean the action
// can't be applied (client/semantic problem); other errors are database
// errors. The caller runs it in a savepoint so partial writes are rolled back.
//
// LWW invariant: every action that is not stale advances the target row's
// LastModified to its CreatedAt, even when the state already matches (e.g.
// liking a liked song). Otherwise an older opposite action arriving later
// would win over the newer redundant one.
func applyAction(ctx context.Context, r store.Repository, userID string, a model.UserAction) error {
	switch a.Type {
	case model.SongLiked:
		return applySongLiked(ctx, r, userID, a)
	case model.SongUnliked:
		return applySongUnliked(ctx, r, userID, a)
	case model.PlaylistCreated:
		return applyPlaylistCreated(ctx, r, userID, a)
	case model.PlaylistDeleted:
		return applyPlaylistDeleted(ctx, r, userID, a)
	case model.SongAddedToPlaylist:
		return applySongAdded(ctx, r, userID, a)
	case model.SongRemovedFromPlaylist:
		return applySongRemoved(ctx, r, userID, a)
	case model.PlaylistSongReordered:
		return applySongReordered(ctx, r, userID, a)
	}
	return skipf("unknown action type %q", a.Type)
}

func applySongLiked(ctx context.Context, r store.Repository, userID string, a model.UserAction) error {
	var p songLikedPayload
	if err := decodePayload(a, &p); err != nil {
		return err
	}
	if err := require("songUuid", a.SongUUID, "url", p.URL, "title", p.Title,
		"artist", p.Artist, "downloaded_at", p.DownloadedAt); err != nil {
		return err
	}
	if err := checkFields("url", *p.URL, MaxURLLen, "title", *p.Title, MaxTextLen,
		"artist", *p.Artist, MaxTextLen); err != nil {
		return err
	}

	now := time.Now().UnixMilli()
	ids, err := ensureSongs(ctx, r, []model.Song{{
		ID: *a.SongUUID, Title: *p.Title, Artist: *p.Artist, URL: *p.URL, AddedOn: &now,
	}})
	if err != nil {
		return err
	}
	songID := ids[*p.URL]
	if songID != *a.SongUUID {
		if err := r.InsertSongAliases(ctx, userID, map[string]string{*a.SongUUID: songID}); err != nil {
			return err
		}
	}

	us, err := r.GetUserSong(ctx, userID, songID)
	if err != nil {
		return err
	}
	if us == nil {
		return r.InsertUserSong(ctx, model.UserSong{
			UserID: userID, SongID: songID, AddedOn: *p.DownloadedAt, LastModified: a.CreatedAt,
		})
	}
	if us.Deleted {
		if us.LastModified > a.CreatedAt {
			return nil // unliked by a newer action
		}
		us.Deleted, us.LastModified = false, a.CreatedAt
		return r.UpdateUserSong(ctx, *us)
	}
	// Already liked: record the newer write.
	if a.CreatedAt > us.LastModified {
		us.LastModified = a.CreatedAt
		return r.UpdateUserSong(ctx, *us)
	}
	return nil
}

func applySongUnliked(ctx context.Context, r store.Repository, userID string, a model.UserAction) error {
	if err := require("songUuid", a.SongUUID); err != nil {
		return err
	}
	songID, err := resolveSong(ctx, r, userID, *a.SongUUID)
	if err != nil {
		return err
	}
	us, err := r.GetUserSong(ctx, userID, songID)
	if err != nil {
		return err
	}
	if us == nil {
		return skipf("song not in library")
	}
	// Also when already unliked: advances LastModified (see applyAction).
	if us.LastModified >= a.CreatedAt {
		return nil
	}
	us.Deleted, us.LastModified = true, a.CreatedAt
	return r.UpdateUserSong(ctx, *us)
}

func applyPlaylistCreated(ctx context.Context, r store.Repository, userID string, a model.UserAction) error {
	var p playlistCreatedPayload
	if err := decodePayload(a, &p); err != nil {
		return err
	}
	if err := require("playlistUuid", a.PlaylistUUID, "name", p.Name, "created_at", p.CreatedAt); err != nil {
		return err
	}
	if err := checkFields("name", *p.Name, MaxTextLen); err != nil {
		return err
	}
	byName, err := r.GetPlaylistByName(ctx, userID, *p.Name)
	if err != nil {
		return err
	}
	pl, err := r.GetPlaylistByID(ctx, userID, *a.PlaylistUUID)
	if err != nil {
		return err
	}
	if pl != nil {
		if !pl.Deleted {
			// Already exists: record the newer write (name is unchanged).
			if a.CreatedAt > pl.LastModified {
				pl.LastModified = a.CreatedAt
				return r.UpdatePlaylist(ctx, *pl)
			}
			return nil
		}
		if pl.LastModified > a.CreatedAt {
			return nil // deleted by a newer action
		}
		if byName != nil {
			return skipf("duplicate playlist name")
		}
		pl.Deleted, pl.LastModified = false, a.CreatedAt
		return r.UpdatePlaylist(ctx, *pl)
	}
	owners, err := r.GetPlaylistOwners(ctx, []string{*a.PlaylistUUID})
	if err != nil {
		return err
	}
	if _, ok := owners[*a.PlaylistUUID]; ok {
		return skipf("playlist id belongs to another account")
	}
	if byName != nil {
		return skipf("duplicate playlist name")
	}
	return r.InsertPlaylist(ctx, model.Playlist{
		ID: *a.PlaylistUUID, UserID: userID, Name: *p.Name,
		CreatedOn: *p.CreatedAt, LastModified: a.CreatedAt,
	})
}

func applyPlaylistDeleted(ctx context.Context, r store.Repository, userID string, a model.UserAction) error {
	if err := require("playlistUuid", a.PlaylistUUID); err != nil {
		return err
	}
	pl, err := r.GetPlaylistByID(ctx, userID, *a.PlaylistUUID)
	if err != nil {
		return err
	}
	if pl == nil {
		return skipf("playlist does not exist")
	}
	// Also when already deleted: advances LastModified (see applyAction).
	if pl.LastModified >= a.CreatedAt {
		return nil
	}
	pl.Deleted, pl.LastModified = true, a.CreatedAt
	return r.UpdatePlaylist(ctx, *pl)
}

// playlistSongTarget resolves and checks the playlist and song of a
// playlist-content action: the playlist must be the user's (and, when
// active is set, not deleted).
func playlistSongTarget(ctx context.Context, r store.Repository, userID string, a model.UserAction, active bool) (*model.Playlist, string, error) {
	pl, err := r.GetPlaylistByID(ctx, userID, *a.PlaylistUUID)
	if err != nil {
		return nil, "", err
	}
	if pl == nil {
		return nil, "", skipf("playlist does not exist")
	}
	if active && pl.Deleted {
		return nil, "", skipf("playlist is deleted")
	}
	songID, err := resolveSong(ctx, r, userID, *a.SongUUID)
	if err != nil {
		return nil, "", err
	}
	return pl, songID, nil
}

func applySongAdded(ctx context.Context, r store.Repository, userID string, a model.UserAction) error {
	if err := require("songUuid", a.SongUUID, "playlistUuid", a.PlaylistUUID); err != nil {
		return err
	}
	var p positionPayload
	if err := decodePayload(a, &p); err != nil {
		return err
	}
	if err := require("position", p.Position); err != nil {
		return err
	}
	if err := checkPositionField(*p.Position); err != nil {
		return err
	}
	pl, songID, err := playlistSongTarget(ctx, r, userID, a, true)
	if err != nil {
		return err
	}
	us, err := r.GetUserSong(ctx, userID, songID)
	if err != nil {
		return err
	}
	if us == nil || us.Deleted {
		return skipf("song not in library")
	}
	ps, err := r.GetPlaylistSong(ctx, pl.ID, songID)
	if err != nil {
		return err
	}
	if ps != nil {
		if ps.Deleted {
			if ps.LastModified > a.CreatedAt {
				return nil // removed by a newer action
			}
			ps.Deleted, ps.LastModified, ps.Position = false, a.CreatedAt, *p.Position
			return r.UpdatePlaylistSong(ctx, *ps)
		}
		// Already in the playlist: position is kept, but the newer write
		// is recorded so an older remove can't win.
		if a.CreatedAt > ps.LastModified {
			ps.LastModified = a.CreatedAt
			return r.UpdatePlaylistSong(ctx, *ps)
		}
		return nil
	}
	return r.InsertPlaylistSong(ctx, model.PlaylistSong{
		PlaylistID: pl.ID, SongID: songID, Position: *p.Position,
		AddedOn: a.CreatedAt, LastModified: a.CreatedAt,
	})
}

func applySongRemoved(ctx context.Context, r store.Repository, userID string, a model.UserAction) error {
	if err := require("songUuid", a.SongUUID, "playlistUuid", a.PlaylistUUID); err != nil {
		return err
	}
	pl, songID, err := playlistSongTarget(ctx, r, userID, a, false)
	if err != nil {
		return err
	}
	ps, err := r.GetPlaylistSong(ctx, pl.ID, songID)
	if err != nil {
		return err
	}
	if ps == nil {
		return skipf("song not in playlist")
	}
	// Also when already removed: advances LastModified (see applyAction).
	if ps.LastModified >= a.CreatedAt {
		return nil
	}
	ps.Deleted, ps.LastModified = true, a.CreatedAt
	return r.UpdatePlaylistSong(ctx, *ps)
}

func applySongReordered(ctx context.Context, r store.Repository, userID string, a model.UserAction) error {
	if err := require("songUuid", a.SongUUID, "playlistUuid", a.PlaylistUUID); err != nil {
		return err
	}
	var p positionPayload
	if err := decodePayload(a, &p); err != nil {
		return err
	}
	if err := require("position", p.Position); err != nil {
		return err
	}
	if err := checkPositionField(*p.Position); err != nil {
		return err
	}
	pl, songID, err := playlistSongTarget(ctx, r, userID, a, true)
	if err != nil {
		return err
	}
	ps, err := r.GetPlaylistSong(ctx, pl.ID, songID)
	if err != nil {
		return err
	}
	if ps == nil || ps.Deleted {
		return skipf("song not in playlist")
	}
	if ps.LastModified > a.CreatedAt {
		return nil // a newer change wins
	}
	ps.Position, ps.LastModified = *p.Position, a.CreatedAt
	return r.UpdatePlaylistSong(ctx, *ps)
}
