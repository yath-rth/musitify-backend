package service

import (
	"context"
	"errors"
	"sort"

	"musitify/internal/model"
	"musitify/internal/store"
)

// fakeRepo is an in-memory store.Repository. WithTx and Savepoint roll back
// by restoring a snapshot. Unique constraints mirror the Postgres schema.
type fakeRepo struct {
	songs         []model.Song
	aliases       map[[2]string]string // (user, client id) -> song id
	userSongs     []model.UserSong
	playlists     []model.Playlist
	playlistSongs []model.PlaylistSong
	actions       []model.UserAction
	nextID        int64
	inTx          bool
	locks         []string
	// failUpdatePlaylist, when set, makes UpdatePlaylist apply its write and
	// then return this error (savepoint and error-classification tests).
	failUpdatePlaylist error
	readTxs            int
	songInsertOrder    []string // urls, in InsertSongsIfAbsent call order
}

var _ store.Repository = (*fakeRepo)(nil)

func newFake() *fakeRepo { return &fakeRepo{aliases: map[[2]string]string{}} }

func (f *fakeRepo) id() int64 { f.nextID++; return f.nextID }

type fakeState struct {
	songs         []model.Song
	aliases       map[[2]string]string
	userSongs     []model.UserSong
	playlists     []model.Playlist
	playlistSongs []model.PlaylistSong
	actions       []model.UserAction
}

func (f *fakeRepo) snapshot() fakeState {
	al := make(map[[2]string]string, len(f.aliases))
	for k, v := range f.aliases {
		al[k] = v
	}
	return fakeState{
		songs:         append([]model.Song(nil), f.songs...),
		aliases:       al,
		userSongs:     append([]model.UserSong(nil), f.userSongs...),
		playlists:     append([]model.Playlist(nil), f.playlists...),
		playlistSongs: append([]model.PlaylistSong(nil), f.playlistSongs...),
		actions:       append([]model.UserAction(nil), f.actions...),
	}
}

func (f *fakeRepo) restore(s fakeState) {
	f.songs, f.aliases, f.userSongs, f.playlists, f.playlistSongs, f.actions =
		s.songs, s.aliases, s.userSongs, s.playlists, s.playlistSongs, s.actions
}

func (f *fakeRepo) WithTx(ctx context.Context, fn func(r store.Repository) error) error {
	if f.inTx {
		return fn(f)
	}
	f.inTx = true
	defer func() { f.inTx = false }()
	return f.Savepoint(ctx, fn)
}

func (f *fakeRepo) WithReadTx(_ context.Context, fn func(r store.Repository) error) error {
	f.readTxs++
	return fn(f)
}

func (f *fakeRepo) Savepoint(_ context.Context, fn func(r store.Repository) error) error {
	snap := f.snapshot()
	if err := fn(f); err != nil {
		f.restore(snap)
		return err
	}
	return nil
}

func (f *fakeRepo) LockUser(_ context.Context, userID string) error {
	if !f.inTx {
		return errors.New("LockUser outside tx")
	}
	f.locks = append(f.locks, userID)
	return nil
}

func (f *fakeRepo) GetSongsByURLs(_ context.Context, urls []string) ([]model.Song, error) {
	want := map[string]bool{}
	for _, u := range urls {
		want[u] = true
	}
	out := []model.Song{}
	for _, s := range f.songs {
		if want[s.URL] {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeRepo) InsertSongsIfAbsent(_ context.Context, songs []model.Song) ([]model.Song, error) {
	out := []model.Song{}
outer:
	for _, s := range songs {
		f.songInsertOrder = append(f.songInsertOrder, s.URL)
		for _, e := range f.songs {
			if e.ID == s.ID || e.URL == s.URL {
				continue outer
			}
		}
		f.songs = append(f.songs, s)
		out = append(out, s)
	}
	return out, nil
}

func (f *fakeRepo) ResolveSongIDs(_ context.Context, userID string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	for _, id := range ids {
		out[id] = id
		if us, _ := f.GetUserSong(context.Background(), userID, id); us != nil {
			continue // canonical id in the user's library wins
		}
		if s, ok := f.aliases[[2]string{userID, id}]; ok {
			out[id] = s
		}
	}
	return out, nil
}

func (f *fakeRepo) InsertSongAliases(_ context.Context, userID string, aliases map[string]string) error {
	for c, s := range aliases {
		f.aliases[[2]string{userID, c}] = s // latest wins
	}
	return nil
}

func (f *fakeRepo) InsertUserSongs(ctx context.Context, rows []model.UserSong) error {
	for _, us := range rows {
		if e, _ := f.GetUserSong(ctx, us.UserID, us.SongID); e == nil {
			_ = f.InsertUserSong(ctx, us)
		}
	}
	return nil
}

func (f *fakeRepo) GetPlaylistOwners(_ context.Context, ids []string) (map[string]string, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	out := map[string]string{}
	for _, p := range f.playlists {
		if want[p.ID] {
			out[p.ID] = p.UserID
		}
	}
	return out, nil
}

func (f *fakeRepo) InsertPlaylists(ctx context.Context, ps []model.Playlist) error {
	for _, p := range ps {
		if err := f.InsertPlaylist(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func (f *fakeRepo) InsertPlaylistSongs(ctx context.Context, rows []model.PlaylistSong) error {
	for _, ps := range rows {
		if e, _ := f.GetPlaylistSong(ctx, ps.PlaylistID, ps.SongID); e == nil {
			_ = f.InsertPlaylistSong(ctx, ps)
		}
	}
	return nil
}

func (f *fakeRepo) ListActionsPage(_ context.Context, userID string, afterID int64, limit int) ([]model.UserAction, error) {
	out := []model.UserAction{}
	for _, a := range f.actions { // f.actions is in id order
		if a.UserID == userID && a.ID > afterID && len(out) < limit {
			out = append(out, a)
		}
	}
	return out, nil
}

func (f *fakeRepo) GetSongByID(_ context.Context, id string) (*model.Song, error) {
	for _, s := range f.songs {
		if s.ID == id {
			return &s, nil
		}
	}
	return nil, nil
}

func (f *fakeRepo) GetSongByURL(_ context.Context, url string) (*model.Song, error) {
	for _, s := range f.songs {
		if s.URL == url {
			return &s, nil
		}
	}
	return nil, nil
}

func (f *fakeRepo) GetSongsByIDs(_ context.Context, ids []string) ([]model.Song, error) {
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	out := []model.Song{}
	for _, s := range f.songs {
		if want[s.ID] {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeRepo) InsertSong(_ context.Context, s model.Song) error {
	for _, e := range f.songs {
		if e.ID == s.ID || e.URL == s.URL {
			return store.ErrDuplicate
		}
	}
	f.songs = append(f.songs, s)
	return nil
}

func (f *fakeRepo) GetUserSong(_ context.Context, userID, songID string) (*model.UserSong, error) {
	for _, us := range f.userSongs {
		if us.UserID == userID && us.SongID == songID {
			return &us, nil
		}
	}
	return nil, nil
}

func (f *fakeRepo) ListUserSongs(_ context.Context, userID string) ([]model.UserSong, error) {
	out := []model.UserSong{}
	for _, us := range f.userSongs {
		if us.UserID == userID {
			out = append(out, us)
		}
	}
	return out, nil
}

func (f *fakeRepo) InsertUserSong(_ context.Context, us model.UserSong) error {
	for _, e := range f.userSongs {
		if e.UserID == us.UserID && e.SongID == us.SongID {
			return store.ErrDuplicate
		}
	}
	us.ID = f.id()
	f.userSongs = append(f.userSongs, us)
	return nil
}

func (f *fakeRepo) UpdateUserSong(_ context.Context, us model.UserSong) error {
	for i := range f.userSongs {
		if f.userSongs[i].ID == us.ID {
			f.userSongs[i].LastModified, f.userSongs[i].Deleted = us.LastModified, us.Deleted
		}
	}
	return nil
}

func (f *fakeRepo) GetPlaylistByID(_ context.Context, userID, id string) (*model.Playlist, error) {
	for _, p := range f.playlists {
		if p.UserID == userID && p.ID == id {
			return &p, nil
		}
	}
	return nil, nil
}

func (f *fakeRepo) GetPlaylistByName(_ context.Context, userID, name string) (*model.Playlist, error) {
	for _, p := range f.playlists {
		if p.UserID == userID && p.Name == name && !p.Deleted {
			return &p, nil
		}
	}
	return nil, nil
}

func (f *fakeRepo) ListPlaylists(_ context.Context, userID string) ([]model.Playlist, error) {
	out := []model.Playlist{}
	for _, p := range f.playlists {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f *fakeRepo) InsertPlaylist(_ context.Context, p model.Playlist) error {
	for _, e := range f.playlists {
		if e.ID == p.ID || (e.UserID == p.UserID && e.Name == p.Name && !e.Deleted && !p.Deleted) {
			return store.ErrDuplicate
		}
	}
	f.playlists = append(f.playlists, p)
	return nil
}

func (f *fakeRepo) UpdatePlaylist(_ context.Context, p model.Playlist) error {
	for i := range f.playlists {
		if f.playlists[i].ID == p.ID {
			f.playlists[i].LastModified, f.playlists[i].Deleted = p.LastModified, p.Deleted
		}
	}
	return f.failUpdatePlaylist // written first, so a failure must be rolled back
}

func (f *fakeRepo) GetPlaylistSong(_ context.Context, playlistID, songID string) (*model.PlaylistSong, error) {
	for _, ps := range f.playlistSongs {
		if ps.PlaylistID == playlistID && ps.SongID == songID {
			return &ps, nil
		}
	}
	return nil, nil
}

func (f *fakeRepo) ListPlaylistSongs(_ context.Context, playlistIDs []string) ([]model.PlaylistSong, error) {
	want := map[string]bool{}
	for _, id := range playlistIDs {
		want[id] = true
	}
	out := []model.PlaylistSong{}
	for _, ps := range f.playlistSongs {
		if want[ps.PlaylistID] {
			out = append(out, ps)
		}
	}
	return out, nil
}

func (f *fakeRepo) InsertPlaylistSong(_ context.Context, ps model.PlaylistSong) error {
	for _, e := range f.playlistSongs {
		if e.PlaylistID == ps.PlaylistID && e.SongID == ps.SongID {
			return store.ErrDuplicate
		}
	}
	ps.ID = f.id()
	f.playlistSongs = append(f.playlistSongs, ps)
	return nil
}

func (f *fakeRepo) UpdatePlaylistSong(_ context.Context, ps model.PlaylistSong) error {
	for i := range f.playlistSongs {
		if f.playlistSongs[i].ID == ps.ID {
			e := &f.playlistSongs[i]
			e.Position, e.LastModified, e.Deleted = ps.Position, ps.LastModified, ps.Deleted
		}
	}
	return nil
}

// InsertActions skips (user, uuid) pairs already stored or earlier in the batch.
func (f *fakeRepo) InsertActions(_ context.Context, actions []model.UserAction) ([]model.UserAction, error) {
	seen := map[[2]string]bool{}
	for _, a := range f.actions {
		seen[[2]string{a.UserID, a.UUID}] = true
	}
	out := []model.UserAction{}
	for _, a := range actions {
		k := [2]string{a.UserID, a.UUID}
		if seen[k] {
			continue
		}
		seen[k] = true
		a.ID = f.id()
		out = append(out, a)
	}
	f.actions = append(f.actions, out...)
	return out, nil
}

func (f *fakeRepo) ListActionsAfter(_ context.Context, userID string, afterID int64) ([]model.UserAction, error) {
	out := []model.UserAction{}
	for _, a := range f.actions {
		if a.UserID == userID && a.ID > afterID {
			out = append(out, a)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}
