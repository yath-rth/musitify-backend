package service

import (
	"context"
	"errors"
	"time"

	"musitify/internal/model"
	"musitify/internal/store"
)

// validateBootstrap rejects requests with missing ids/urls/names and
// strings that can't be stored (NUL, invalid UTF-8, over the length caps).
func validateBootstrap(req model.BootstrapRequest) error {
	type field struct {
		name, v string
		max     int
	}
	check := func(where string, i int, fields ...field) error {
		for _, f := range fields {
			if msg := checkText(f.v, f.max); msg != "" {
				return invalidf("%s[%d]: %s %s", where, i, f.name, msg)
			}
		}
		return nil
	}
	for i, d := range req.Songs {
		if d.ID == "" || d.URL == "" {
			return invalidf("songs[%d]: id and url are required", i)
		}
		if err := check("songs", i, field{"id", d.ID, MaxIDLen}, field{"url", d.URL, MaxURLLen},
			field{"title", d.Title, MaxTextLen}, field{"artist", d.Artist, MaxTextLen}); err != nil {
			return err
		}
	}
	for i, d := range req.Playlists {
		if d.ID == "" || d.Name == "" {
			return invalidf("playlists[%d]: id and name are required", i)
		}
		if err := check("playlists", i, field{"id", d.ID, MaxIDLen}, field{"name", d.Name, MaxTextLen}); err != nil {
			return err
		}
	}
	for i, d := range req.PlaylistSongs {
		if d.PlaylistID == "" || d.SongID == "" {
			return invalidf("playlist_songs[%d]: playlist_id and song_id are required", i)
		}
		if err := check("playlist_songs", i, field{"playlist_id", d.PlaylistID, MaxIDLen},
			field{"song_id", d.SongID, MaxIDLen}); err != nil {
			return err
		}
		if !checkPosition(d.Position) {
			return invalidf("playlist_songs[%d]: position out of range", i)
		}
	}
	return nil
}

// Bootstrap implements Service. It is idempotent: songs are matched by url,
// and rows that already exist for this user are left untouched.
func (s *svc) Bootstrap(ctx context.Context, userID string, req model.BootstrapRequest) error {
	if err := validateBootstrap(req); err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	return s.repo.WithTx(ctx, func(r store.Repository) error {
		if err := r.LockUser(ctx, userID); err != nil {
			return err
		}
		songIDs, err := bootstrapSongs(ctx, r, userID, req.Songs, now)
		if err != nil {
			return err
		}
		owned, err := bootstrapPlaylists(ctx, r, userID, req)
		if err != nil {
			return err
		}
		return bootstrapPlaylistSongs(ctx, r, userID, req.PlaylistSongs, songIDs, owned)
	})
}

// bootstrapSongs upserts the songs by url, records aliases for client ids
// that differ from the canonical ones, adds them to the user's library and
// returns client id -> canonical id.
func bootstrapSongs(ctx context.Context, r store.Repository, userID string, songs []model.SongDTO, now int64) (map[string]string, error) {
	canon := make(map[string]string, len(songs))
	if len(songs) == 0 {
		return canon, nil
	}
	var want []model.Song
	first := map[string]model.SongDTO{} // url -> first entry
	for _, d := range songs {
		if _, ok := first[d.URL]; ok {
			continue
		}
		first[d.URL] = d
		want = append(want, model.Song{ID: d.ID, Title: d.Title, Artist: d.Artist, URL: d.URL, AddedOn: &now})
	}
	byURL, err := ensureSongs(ctx, r, want)
	if err != nil {
		return nil, err
	}

	aliases := map[string]string{}
	for _, d := range songs {
		id := byURL[d.URL]
		if prev, ok := canon[d.ID]; ok && prev != id {
			return nil, invalidf("song id %s is used for more than one url", d.ID)
		}
		canon[d.ID] = id
		if d.ID != id {
			aliases[d.ID] = id
		}
	}
	if err := r.InsertSongAliases(ctx, userID, aliases); err != nil {
		return nil, err
	}

	rows := make([]model.UserSong, 0, len(want))
	for _, w := range want {
		var at int64
		if d := first[w.URL]; d.DownloadedAt != nil {
			at = *d.DownloadedAt
		}
		rows = append(rows, model.UserSong{UserID: userID, SongID: byURL[w.URL], AddedOn: at, LastModified: at})
	}
	return canon, r.InsertUserSongs(ctx, rows)
}

// bootstrapPlaylists inserts the request's playlists that the user doesn't
// have yet and returns the set of playlist ids the user owns among those
// referenced by the request.
func bootstrapPlaylists(ctx context.Context, r store.Repository, userID string, req model.BootstrapRequest) (map[string]bool, error) {
	ids := make([]string, 0, len(req.Playlists)+len(req.PlaylistSongs))
	for _, d := range req.Playlists {
		ids = append(ids, d.ID)
	}
	for _, d := range req.PlaylistSongs {
		ids = append(ids, d.PlaylistID)
	}
	owners, err := r.GetPlaylistOwners(ctx, ids)
	if err != nil {
		return nil, err
	}
	owned := map[string]bool{}
	for id, u := range owners {
		if u == userID {
			owned[id] = true
		}
	}
	if len(req.Playlists) == 0 {
		return owned, nil
	}

	existing, err := r.ListPlaylists(ctx, userID)
	if err != nil {
		return nil, err
	}
	activeName := map[string]string{} // name -> id
	for _, p := range existing {
		if !p.Deleted {
			activeName[p.Name] = p.ID
		}
	}
	var insert []model.Playlist
	for _, d := range req.Playlists {
		if owner, ok := owners[d.ID]; ok && owner != userID {
			return nil, conflictf("playlist %s belongs to another account", d.ID)
		}
		if owned[d.ID] {
			continue // already stored (retry) or repeated in the request
		}
		if id, ok := activeName[d.Name]; ok && id != d.ID {
			return nil, conflictf("a playlist named %q already exists", d.Name)
		}
		activeName[d.Name] = d.ID
		owned[d.ID] = true
		insert = append(insert, model.Playlist{
			ID: d.ID, UserID: userID, Name: d.Name, CreatedOn: d.CreatedOn, LastModified: d.CreatedOn,
		})
	}
	if err := r.InsertPlaylists(ctx, insert); err != nil {
		if errors.Is(err, store.ErrDuplicate) {
			return nil, conflictf("playlist id already in use")
		}
		return nil, err
	}
	return owned, nil
}

// bootstrapPlaylistSongs inserts playlist contents. Every row must reference
// a playlist of this user and a song in this user's library that is not
// unliked (same rule as SONG_ADDED_TO_PLAYLIST).
func bootstrapPlaylistSongs(ctx context.Context, r store.Repository, userID string, rows []model.PlaylistSongDTO, songIDs map[string]string, owned map[string]bool) error {
	if len(rows) == 0 {
		return nil
	}
	var unresolved []string
	for _, d := range rows {
		if !owned[d.PlaylistID] {
			return invalidf("playlist %s is not a playlist of this account", d.PlaylistID)
		}
		if _, ok := songIDs[d.SongID]; !ok {
			unresolved = append(unresolved, d.SongID)
		}
	}
	resolved, err := r.ResolveSongIDs(ctx, userID, unresolved)
	if err != nil {
		return err
	}
	library, err := r.ListUserSongs(ctx, userID)
	if err != nil {
		return err
	}
	inLibrary := make(map[string]bool, len(library))
	for _, us := range library {
		if !us.Deleted {
			inLibrary[us.SongID] = true
		}
	}

	type key struct{ pl, song string }
	seen := map[key]bool{}
	insert := make([]model.PlaylistSong, 0, len(rows))
	for _, d := range rows {
		songID, ok := songIDs[d.SongID]
		if !ok {
			songID = resolved[d.SongID]
		}
		if !inLibrary[songID] {
			return invalidf("song %s is not in this account's library", d.SongID)
		}
		k := key{d.PlaylistID, songID}
		if seen[k] {
			continue
		}
		seen[k] = true
		insert = append(insert, model.PlaylistSong{
			PlaylistID: d.PlaylistID, SongID: songID, Position: d.Position,
			AddedOn: d.AddedOn, LastModified: d.AddedOn,
		})
	}
	return r.InsertPlaylistSongs(ctx, insert)
}

// FetchLibrary implements Service. Soft-deleted likes, playlists and
// playlist rows (and the rows of deleted playlists) are left out. All reads
// run in one read-only snapshot so the lists are mutually consistent.
func (s *svc) FetchLibrary(ctx context.Context, userID string) (model.LibraryResponse, error) {
	var res model.LibraryResponse
	err := s.repo.WithReadTx(ctx, func(r store.Repository) error {
		var err error
		res, err = fetchLibrary(ctx, r, userID)
		return err
	})
	return res, err
}

func fetchLibrary(ctx context.Context, r store.Repository, userID string) (model.LibraryResponse, error) {
	res := model.LibraryResponse{
		LikedSongs:    []model.SongDTO{},
		Playlists:     []model.PlaylistDTO{},
		PlaylistSongs: []model.PlaylistSongDTO{},
	}

	userSongs, err := r.ListUserSongs(ctx, userID)
	if err != nil {
		return res, err
	}
	addedOn := make(map[string]int64, len(userSongs))
	var songIDs []string
	for _, us := range userSongs {
		if us.Deleted {
			continue
		}
		if _, ok := addedOn[us.SongID]; ok {
			continue // keep the first row per song
		}
		addedOn[us.SongID] = us.AddedOn
		songIDs = append(songIDs, us.SongID)
	}
	if len(songIDs) > 0 {
		songs, err := r.GetSongsByIDs(ctx, songIDs)
		if err != nil {
			return res, err
		}
		for _, sg := range songs {
			at := addedOn[sg.ID]
			res.LikedSongs = append(res.LikedSongs, model.SongDTO{
				ID: sg.ID, Title: sg.Title, Artist: sg.Artist, URL: sg.URL, DownloadedAt: &at,
			})
		}
	}

	playlists, err := r.ListPlaylists(ctx, userID)
	if err != nil {
		return res, err
	}
	playlistIDs := make([]string, 0, len(playlists))
	for _, p := range playlists {
		if p.Deleted {
			continue
		}
		res.Playlists = append(res.Playlists, model.PlaylistDTO{ID: p.ID, Name: p.Name, CreatedOn: p.CreatedOn})
		playlistIDs = append(playlistIDs, p.ID)
	}
	if len(playlistIDs) > 0 {
		pss, err := r.ListPlaylistSongs(ctx, playlistIDs)
		if err != nil {
			return res, err
		}
		for _, ps := range pss {
			if ps.Deleted {
				continue
			}
			res.PlaylistSongs = append(res.PlaylistSongs, model.PlaylistSongDTO{
				PlaylistID: ps.PlaylistID, SongID: ps.SongID, Position: ps.Position, AddedOn: ps.AddedOn,
			})
		}
	}
	return res, nil
}
