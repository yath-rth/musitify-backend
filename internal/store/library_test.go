package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"musitify/internal/model"
)

// openLibraryTestDB connects to MUSITIFY_TEST_DATABASE_URL, migrates, and returns
// a pool-bound Library, or skips the test.
func openLibraryTestDB(t *testing.T) *Library {
	t.Helper()
	url := os.Getenv("MUSITIFY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("MUSITIFY_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(p.Close)
	if err := p.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return p.Library()
}

func libPtr[T any](v T) *T { return &v }

// createLibraryTestUser inserts a users row (library tables reference users).
func createLibraryTestUser(t *testing.T, l *Library, id string) {
	t.Helper()
	_, err := l.pool.Exec(context.Background(),
		`INSERT INTO users (id, username, password_hash, created_at, password_changed_at) VALUES ($1, $1, 'x', 0, 0)`, id)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
}

func TestLibrary(t *testing.T) {
	p := openLibraryTestDB(t)
	ctx := context.Background()
	// Unique suffix so repeated runs against the same DB don't collide.
	sfx := fmt.Sprintf("-%d", time.Now().UnixNano())
	user := "user" + sfx
	other := "other" + sfx
	createLibraryTestUser(t, p, user)
	createLibraryTestUser(t, p, other)

	t.Run("songs", func(t *testing.T) {
		s := model.Song{ID: "s1" + sfx, Title: "T", Artist: "A", URL: "u1" + sfx, AddedOn: libPtr(int64(5))}
		if err := p.InsertSong(ctx, s); err != nil {
			t.Fatal(err)
		}
		if err := p.InsertSong(ctx, model.Song{ID: "s2" + sfx, URL: s.URL}); !errors.Is(err, ErrDuplicate) {
			t.Fatalf("dup url: got %v", err)
		}
		if err := p.InsertSong(ctx, model.Song{ID: "s2" + sfx, Title: "T2", URL: "u2" + sfx}); err != nil {
			t.Fatal(err)
		}
		got, err := p.GetSongByID(ctx, s.ID)
		if err != nil || got == nil || got.URL != s.URL || got.AddedOn == nil || *got.AddedOn != 5 {
			t.Fatalf("by id: %+v %v", got, err)
		}
		got, err = p.GetSongByURL(ctx, "u2"+sfx)
		if err != nil || got == nil || got.AddedOn != nil {
			t.Fatalf("by url: %+v %v", got, err)
		}
		if got, err := p.GetSongByID(ctx, "missing"+sfx); got != nil || err != nil {
			t.Fatalf("missing: %+v %v", got, err)
		}
		list, err := p.GetSongsByIDs(ctx, []string{s.ID, "s2" + sfx, "nope"})
		if err != nil || len(list) != 2 {
			t.Fatalf("by ids: %v %v", list, err)
		}
		if list, err := p.GetSongsByIDs(ctx, nil); err != nil || list == nil || len(list) != 0 {
			t.Fatalf("by ids empty: %v %v", list, err)
		}
		list, err = p.GetSongsByURLs(ctx, []string{"u2" + sfx, "nope"})
		if err != nil || len(list) != 1 || list[0].ID != "s2"+sfx {
			t.Fatalf("by urls: %v %v", list, err)
		}

		ins, err := p.InsertSongsIfAbsent(ctx, []model.Song{
			{ID: "s1" + sfx, Title: "clash id", URL: "u9" + sfx},
			{ID: "s8" + sfx, Title: "clash url", URL: "u1" + sfx},
			{ID: "s3" + sfx, Title: "T3", Artist: "A3", URL: "u3" + sfx, AddedOn: libPtr(int64(7))},
			{ID: "s4" + sfx, Title: "T4", URL: "u4" + sfx},
		})
		if err != nil || len(ins) != 2 || ins[0].ID == ins[1].ID {
			t.Fatalf("insert if absent: %+v %v", ins, err)
		}
		got, err = p.GetSongByID(ctx, "s3"+sfx)
		if err != nil || got == nil || got.Artist != "A3" || got.AddedOn == nil || *got.AddedOn != 7 {
			t.Fatalf("inserted song: %+v %v", got, err)
		}
		if ins, err := p.InsertSongsIfAbsent(ctx, nil); err != nil || len(ins) != 0 {
			t.Fatalf("insert if absent empty: %v %v", ins, err)
		}
	})

	t.Run("aliases", func(t *testing.T) {
		if err := p.WithTx(ctx, func(r Repository) error {
			return r.InsertSongAliases(ctx, user, map[string]string{"c1" + sfx: "s1" + sfx, "c2" + sfx: "s2" + sfx})
		}); err != nil {
			t.Fatal(err)
		}
		// The latest mapping for a client id wins.
		if err := p.InsertSongAliases(ctx, user, map[string]string{"c1" + sfx: "s2" + sfx}); err != nil {
			t.Fatal(err)
		}
		m, err := p.ResolveSongIDs(ctx, user, []string{"c1" + sfx, "c2" + sfx, "s3" + sfx})
		if err != nil || m["c1"+sfx] != "s2"+sfx || m["c2"+sfx] != "s2"+sfx || m["s3"+sfx] != "s3"+sfx {
			t.Fatalf("resolve: %v %v", m, err)
		}
		m, err = p.ResolveSongIDs(ctx, other, []string{"c1" + sfx})
		if err != nil || m["c1"+sfx] != "c1"+sfx {
			t.Fatalf("aliases leak across users: %v %v", m, err)
		}

		// Collision: other's alias s1 -> s2 applies until s1 (a canonical
		// id) is in other's library; then the canonical id wins.
		if err := p.InsertSongAliases(ctx, other, map[string]string{"s1" + sfx: "s2" + sfx}); err != nil {
			t.Fatal(err)
		}
		if m, err := p.ResolveSongIDs(ctx, other, []string{"s1" + sfx}); err != nil || m["s1"+sfx] != "s2"+sfx {
			t.Fatalf("alias before like: %v %v", m, err)
		}
		if err := p.InsertUserSong(ctx, model.UserSong{UserID: other, SongID: "s1" + sfx, Deleted: true}); err != nil {
			t.Fatal(err)
		}
		if m, err := p.ResolveSongIDs(ctx, other, []string{"s1" + sfx, "s1" + sfx}); err != nil || m["s1"+sfx] != "s1"+sfx {
			t.Fatalf("canonical id in library must win: %v %v", m, err)
		}
	})

	t.Run("user_songs", func(t *testing.T) {
		if l, err := p.ListUserSongs(ctx, user); err != nil || l == nil || len(l) != 0 {
			t.Fatalf("empty list: %v %v", l, err)
		}
		us := model.UserSong{UserID: user, SongID: "s1" + sfx, AddedOn: 10, LastModified: 10}
		if err := p.InsertUserSong(ctx, us); err != nil {
			t.Fatal(err)
		}
		if err := p.InsertUserSong(ctx, us); !errors.Is(err, ErrDuplicate) {
			t.Fatalf("dup: got %v", err)
		}
		got, err := p.GetUserSong(ctx, user, us.SongID)
		if err != nil || got == nil || got.ID == 0 || got.Deleted {
			t.Fatalf("get: %+v %v", got, err)
		}
		got.LastModified, got.Deleted = 20, true
		if err := p.UpdateUserSong(ctx, *got); err != nil {
			t.Fatal(err)
		}
		l, err := p.ListUserSongs(ctx, user)
		if err != nil || len(l) != 1 || !l[0].Deleted || l[0].LastModified != 20 {
			t.Fatalf("list: %+v %v", l, err)
		}
		// Batch insert skips the existing (deleted) row.
		if err := p.InsertUserSongs(ctx, []model.UserSong{
			{UserID: user, SongID: "s1" + sfx, AddedOn: 99},
			{UserID: user, SongID: "s2" + sfx, AddedOn: 11, LastModified: 11},
		}); err != nil {
			t.Fatal(err)
		}
		l, err = p.ListUserSongs(ctx, user)
		if err != nil || len(l) != 2 || !l[0].Deleted || l[0].AddedOn != 10 || l[1].SongID != "s2"+sfx || l[1].AddedOn != 11 {
			t.Fatalf("list after batch: %+v %v", l, err)
		}
		if err := p.InsertUserSong(ctx, model.UserSong{UserID: "ghost" + sfx, SongID: "s1" + sfx}); err == nil {
			t.Fatal("user_songs row accepted for a missing user")
		}
	})

	t.Run("playlists", func(t *testing.T) {
		pl := model.Playlist{ID: "p1" + sfx, UserID: user, Name: "Mix", CreatedOn: 1}
		if err := p.InsertPlaylist(ctx, pl); err != nil {
			t.Fatal(err)
		}
		if err := p.InsertPlaylist(ctx, model.Playlist{ID: "p2" + sfx, UserID: user, Name: "Mix"}); !errors.Is(err, ErrDuplicate) {
			t.Fatalf("dup name: got %v", err)
		}
		got, err := p.GetPlaylistByName(ctx, user, "Mix")
		if err != nil || got == nil || got.ID != pl.ID {
			t.Fatalf("by name: %+v %v", got, err)
		}
		if got, err := p.GetPlaylistByID(ctx, "other"+sfx, pl.ID); got != nil || err != nil {
			t.Fatalf("other user: %+v %v", got, err)
		}
		pl.LastModified, pl.Deleted = 7, true
		if err := p.UpdatePlaylist(ctx, pl); err != nil {
			t.Fatal(err)
		}
		got, err = p.GetPlaylistByID(ctx, user, pl.ID)
		if err != nil || got == nil || !got.Deleted || got.LastModified != 7 {
			t.Fatalf("by id: %+v %v", got, err)
		}
		if l, err := p.ListPlaylists(ctx, user); err != nil || len(l) != 1 {
			t.Fatalf("list: %+v %v", l, err)
		}
		// Names are unique only among non-deleted playlists.
		if got, err := p.GetPlaylistByName(ctx, user, "Mix"); got != nil || err != nil {
			t.Fatalf("deleted by name: %+v %v", got, err)
		}
		if err := p.InsertPlaylist(ctx, model.Playlist{ID: "p2" + sfx, UserID: user, Name: "Mix", CreatedOn: 2}); err != nil {
			t.Fatalf("reuse deleted name: %v", err)
		}
		if err := p.InsertPlaylists(ctx, []model.Playlist{
			{ID: "p3" + sfx, UserID: user, Name: "A", CreatedOn: 3, LastModified: 3},
			{ID: "p4" + sfx, UserID: other, Name: "Mix", CreatedOn: 4},
		}); err != nil {
			t.Fatal(err)
		}
		if err := p.InsertPlaylists(ctx, []model.Playlist{{ID: "p5" + sfx, UserID: user, Name: "A"}}); !errors.Is(err, ErrDuplicate) {
			t.Fatalf("batch dup name: %v", err)
		}
		owners, err := p.GetPlaylistOwners(ctx, []string{pl.ID, "p4" + sfx, "nope"})
		if err != nil || len(owners) != 2 || owners[pl.ID] != user || owners["p4"+sfx] != other {
			t.Fatalf("owners: %v %v", owners, err)
		}
	})

	t.Run("playlist_songs", func(t *testing.T) {
		pid := "p1" + sfx
		ps := model.PlaylistSong{PlaylistID: pid, SongID: "s1" + sfx, Position: 0, AddedOn: 3}
		if err := p.InsertPlaylistSong(ctx, ps); err != nil {
			t.Fatal(err)
		}
		if err := p.InsertPlaylistSong(ctx, ps); !errors.Is(err, ErrDuplicate) {
			t.Fatalf("dup: got %v", err)
		}
		got, err := p.GetPlaylistSong(ctx, pid, ps.SongID)
		if err != nil || got == nil || got.ID == 0 {
			t.Fatalf("get: %+v %v", got, err)
		}
		got.Position, got.LastModified, got.Deleted = 4, 9, true
		if err := p.UpdatePlaylistSong(ctx, *got); err != nil {
			t.Fatal(err)
		}
		l, err := p.ListPlaylistSongs(ctx, []string{pid})
		if err != nil || len(l) != 1 || l[0].Position != 4 || !l[0].Deleted || l[0].LastModified != 9 {
			t.Fatalf("list: %+v %v", l, err)
		}
		if l, err := p.ListPlaylistSongs(ctx, []string{}); err != nil || l == nil || len(l) != 0 {
			t.Fatalf("list empty: %v %v", l, err)
		}
		if err := p.InsertPlaylistSongs(ctx, []model.PlaylistSong{
			{PlaylistID: pid, SongID: "s1" + sfx, Position: 99},
			{PlaylistID: pid, SongID: "s2" + sfx, Position: 1, AddedOn: 5, LastModified: 5},
		}); err != nil {
			t.Fatal(err)
		}
		l, err = p.ListPlaylistSongs(ctx, []string{pid})
		if err != nil || len(l) != 2 || l[0].Position != 1 || l[1].Position != 4 {
			t.Fatalf("list after batch: %+v %v", l, err)
		}
	})

	t.Run("savepoint", func(t *testing.T) {
		boom := errors.New("boom")
		err := p.WithTx(ctx, func(r Repository) error {
			if err := r.LockUser(ctx, user); err != nil {
				return err
			}
			if err := r.Savepoint(ctx, func(sp Repository) error {
				if err := sp.InsertSong(ctx, model.Song{ID: "sp1" + sfx, URL: "sp1" + sfx}); err != nil {
					return err
				}
				return boom
			}); !errors.Is(err, boom) {
				t.Errorf("savepoint err = %v", err)
			}
			// A DB error inside a savepoint doesn't abort the outer tx.
			if err := r.Savepoint(ctx, func(sp Repository) error {
				return sp.InsertSong(ctx, model.Song{ID: "s1" + sfx, URL: "x" + sfx})
			}); !errors.Is(err, ErrDuplicate) {
				t.Errorf("savepoint dup err = %v", err)
			}
			return r.Savepoint(ctx, func(sp Repository) error {
				return sp.InsertSong(ctx, model.Song{ID: "sp2" + sfx, URL: "sp2" + sfx})
			})
		})
		if err != nil {
			t.Fatal(err)
		}
		if s, _ := p.GetSongByID(ctx, "sp1"+sfx); s != nil {
			t.Error("rolled-back savepoint persisted")
		}
		if s, _ := p.GetSongByID(ctx, "sp2"+sfx); s == nil {
			t.Error("savepoint after failures not committed")
		}
		if err := p.LockUser(ctx, user); err == nil {
			t.Error("LockUser outside tx succeeded")
		}
	})

	t.Run("actions", func(t *testing.T) {
		in := []model.UserAction{
			{UserID: user, DeviceID: "d", UUID: "a1" + sfx, Type: model.SongLiked, SongUUID: libPtr("s1"), CreatedAt: 200},
			{UserID: user, DeviceID: "d", UUID: "a2" + sfx, Type: model.PlaylistCreated, Payload: libPtr(`{"x":1}`), CreatedAt: 100},
		}
		var out []model.UserAction
		err := p.WithTx(ctx, func(r Repository) error {
			var err error
			out, err = r.InsertActions(ctx, in)
			return err
		})
		if err != nil || len(out) != 2 || out[0].ID == 0 || out[1].ID <= out[0].ID {
			t.Fatalf("insert: %+v %v", out, err)
		}

		// Already-stored and in-batch duplicate uuids are skipped.
		out2, err := p.InsertActions(ctx, []model.UserAction{
			{UserID: user, UUID: "a3" + sfx, Type: model.SongUnliked, CreatedAt: 300},
			{UserID: user, UUID: "a1" + sfx, Type: model.SongUnliked, CreatedAt: 300},
			{UserID: user, UUID: "a3" + sfx, Type: model.SongUnliked, CreatedAt: 300},
		})
		if err != nil || len(out2) != 1 || out2[0].UUID != "a3"+sfx || out2[0].ID <= out[1].ID {
			t.Fatalf("dup: %+v %v", out2, err)
		}
		// uuids are unique per user only.
		if o, err := p.InsertActions(ctx, []model.UserAction{{UserID: other, UUID: "a1" + sfx, Type: model.SongUnliked, CreatedAt: 1}}); err != nil || len(o) != 1 {
			t.Fatalf("other user same uuid: %+v %v", o, err)
		}

		page, err := p.ListActionsPage(ctx, user, 0, 2)
		if err != nil || len(page) != 2 || page[0].UUID != "a1"+sfx || page[1].UUID != "a2"+sfx {
			t.Fatalf("page: %+v %v", page, err)
		}
		page, err = p.ListActionsPage(ctx, user, page[1].ID, 2)
		if err != nil || len(page) != 1 || page[0].UUID != "a3"+sfx {
			t.Fatalf("page 2: %+v %v", page, err)
		}

		l, err := p.ListActionsAfter(ctx, user, 0)
		if err != nil || len(l) != 3 {
			t.Fatalf("list: %+v %v", l, err)
		}
		if l[0].UUID != "a2"+sfx || l[0].Type != model.PlaylistCreated || l[0].Payload == nil || l[0].SongUUID != nil {
			t.Fatalf("order/fields: %+v", l[0])
		}
		if l, err := p.ListActionsAfter(ctx, user, out2[0].ID); err != nil || l == nil || len(l) != 0 {
			t.Fatalf("after last: %v %v", l, err)
		}
	})

	t.Run("read tx", func(t *testing.T) {
		if err := p.WithReadTx(ctx, func(r Repository) error {
			_, err := r.ListUserSongs(ctx, user)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		// Writes are rejected in a READ ONLY transaction.
		err := p.WithReadTx(ctx, func(r Repository) error {
			return r.InsertSong(ctx, model.Song{ID: "ro" + sfx, URL: "ro" + sfx})
		})
		if err == nil {
			t.Fatal("write succeeded in read-only tx")
		}
		if s, _ := p.GetSongByID(ctx, "ro"+sfx); s != nil {
			t.Fatal("read-only tx wrote a row")
		}
	})

	t.Run("delete user cascades", func(t *testing.T) {
		if _, err := p.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user); err != nil {
			t.Fatal(err)
		}
		var n int
		err := p.pool.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM user_songs WHERE user_id = $1)
			     + (SELECT count(*) FROM playlists WHERE user_id = $1)
			     + (SELECT count(*) FROM user_actions WHERE user_id = $1)
			     + (SELECT count(*) FROM song_aliases WHERE user_id = $1)
			     + (SELECT count(*) FROM playlist_songs WHERE playlist_id = $2)`, user, "p1"+sfx).Scan(&n)
		if err != nil || n != 0 {
			t.Fatalf("rows left: %d %v", n, err)
		}
	})
}
