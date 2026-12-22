package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"musitify/internal/model"
)

const user = "user-1"

var uuidSeq atomic.Int64

func ptr[T any](v T) *T { return &v }

func act(typ model.ActionType, song, playlist, payload string, createdAt int64) model.UserActionDTO {
	d := model.UserActionDTO{ActionUUID: fmt.Sprintf("a-%d", uuidSeq.Add(1)), Type: typ, CreatedAt: createdAt}
	if song != "" {
		d.SongUUID = ptr(song)
	}
	if playlist != "" {
		d.PlaylistUUID = ptr(playlist)
	}
	if payload != "" {
		d.Payload = ptr(payload)
	}
	return d
}

func like(song, url string, at int64) model.UserActionDTO {
	return act(model.SongLiked, song, "",
		fmt.Sprintf(`{"url":%q,"title":"T","artist":"A","downloaded_at":%d}`, url, at), at)
}

func createPlaylist(id, name string, at int64) model.UserActionDTO {
	return act(model.PlaylistCreated, "", id, fmt.Sprintf(`{"name":%q,"created_at":%d}`, name, at), at)
}

func addToPlaylist(song, pl string, pos int, at int64) model.UserActionDTO {
	return act(model.SongAddedToPlaylist, song, pl, fmt.Sprintf(`{"position":%d}`, pos), at)
}

func push(t *testing.T, f *fakeRepo, actions ...model.UserActionDTO) {
	t.Helper()
	if err := New(f).PushActions(context.Background(), user, model.PushActionsRequest{DeviceID: "dev", Actions: actions}); err != nil {
		t.Fatalf("PushActions: %v", err)
	}
}

func userSong(t *testing.T, f *fakeRepo, songID string) model.UserSong {
	t.Helper()
	us, _ := f.GetUserSong(context.Background(), user, songID)
	if us == nil {
		t.Fatalf("user_song %s not found", songID)
	}
	return *us
}

func TestSongLikedAndUnliked(t *testing.T) {
	tests := []struct {
		name        string
		actions     []model.UserActionDTO
		wantDeleted bool
		wantLM      int64
	}{
		{"like inserts", []model.UserActionDTO{like("s1", "u1", 100)}, false, 100},
		{"newer unlike applied", []model.UserActionDTO{like("s1", "u1", 100), act(model.SongUnliked, "s1", "", "", 200)}, true, 200},
		{"stale unlike ignored", []model.UserActionDTO{like("s1", "u1", 100), act(model.SongUnliked, "s1", "", "", 50)}, false, 100},
		{"equal unlike ignored", []model.UserActionDTO{like("s1", "u1", 100), act(model.SongUnliked, "s1", "", "", 100)}, false, 100},
		{"re-like restores", []model.UserActionDTO{like("s1", "u1", 100), act(model.SongUnliked, "s1", "", "", 200), like("s1", "u1", 300)}, false, 300},
		{"stale re-like ignored", []model.UserActionDTO{like("s1", "u1", 100), act(model.SongUnliked, "s1", "", "", 200), like("s1", "u1", 150)}, true, 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake()
			push(t, f, tt.actions...)
			us := userSong(t, f, "s1")
			if us.Deleted != tt.wantDeleted || us.LastModified != tt.wantLM {
				t.Errorf("got deleted=%v lm=%d, want %v %d", us.Deleted, us.LastModified, tt.wantDeleted, tt.wantLM)
			}
			if len(f.userSongs) != 1 || len(f.songs) != 1 {
				t.Errorf("want 1 song/user_song, got %d/%d", len(f.songs), len(f.userSongs))
			}
		})
	}
}

func TestSongLikedExistingURLReusesID(t *testing.T) {
	f := newFake()
	push(t, f, like("s1", "u1", 100), like("other", "u1", 200))
	if len(f.songs) != 1 || f.songs[0].ID != "s1" {
		t.Fatalf("songs = %+v", f.songs)
	}
	if us := userSong(t, f, "s1"); us.AddedOn != 100 {
		t.Errorf("AddedOn = %d", us.AddedOn)
	}
}

func TestSkippedActions(t *testing.T) {
	tests := []struct {
		name   string
		setup  []model.UserActionDTO
		action model.UserActionDTO
	}{
		{"like missing payload field", nil, act(model.SongLiked, "s1", "", `{"url":"u","title":"t","artist":"a"}`, 1)},
		{"like missing payload", nil, act(model.SongLiked, "s1", "", "", 1)},
		{"like missing songUuid", nil, act(model.SongLiked, "", "", `{"url":"u","title":"t","artist":"a","downloaded_at":1}`, 1)},
		{"like empty url", nil, act(model.SongLiked, "s1", "", `{"url":"","title":"t","artist":"a","downloaded_at":1}`, 1)},
		{"create empty name", nil, act(model.PlaylistCreated, "", "p1", `{"name":"","created_at":1}`, 1)},
		{"add to deleted playlist", []model.UserActionDTO{like("s1", "u1", 1), createPlaylist("p1", "Gym", 1), act(model.PlaylistDeleted, "", "p1", "", 2)}, addToPlaylist("s1", "p1", 0, 3)},
		{"add unliked song", []model.UserActionDTO{like("s1", "u1", 1), act(model.SongUnliked, "s1", "", "", 2), createPlaylist("p1", "Gym", 1)}, addToPlaylist("s1", "p1", 0, 3)},
		{"add song not in library", []model.UserActionDTO{like("s1", "u1", 1), createPlaylist("p1", "Gym", 1)}, addToPlaylist("s2", "p1", 0, 3)},
		{"reorder missing row", []model.UserActionDTO{like("s1", "u1", 1), createPlaylist("p1", "Gym", 1)}, act(model.PlaylistSongReordered, "s1", "p1", `{"position":1}`, 2)},
		{"like bad json", nil, act(model.SongLiked, "s1", "", `{`, 1)},
		{"unlike unknown song", nil, act(model.SongUnliked, "nope", "", "", 1)},
		{"create missing name", nil, act(model.PlaylistCreated, "", "p1", `{"created_at":1}`, 1)},
		{"delete missing playlist", nil, act(model.PlaylistDeleted, "", "p1", "", 1)},
		{"add to missing playlist", []model.UserActionDTO{like("s1", "u1", 1)}, addToPlaylist("s1", "p1", 0, 2)},
		{"add missing song", []model.UserActionDTO{createPlaylist("p1", "Gym", 1)}, addToPlaylist("s1", "p1", 0, 2)},
		{"add missing position", []model.UserActionDTO{like("s1", "u1", 1), createPlaylist("p1", "Gym", 1)}, act(model.SongAddedToPlaylist, "s1", "p1", `{}`, 2)},
		{"remove missing row", []model.UserActionDTO{like("s1", "u1", 1), createPlaylist("p1", "Gym", 1)}, act(model.SongRemovedFromPlaylist, "s1", "p1", "", 2)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake()
			push(t, f, tt.setup...)
			before := *f
			push(t, f, tt.action)
			if len(f.songs) != len(before.songs) || len(f.userSongs) != len(before.userSongs) ||
				len(f.playlists) != len(before.playlists) || len(f.playlistSongs) != len(before.playlistSongs) {
				t.Errorf("library changed by skipped action")
			}
			if len(f.actions) != len(before.actions)+1 {
				t.Errorf("action not stored")
			}
		})
	}
}

func TestPlaylistCreatedAndDeleted(t *testing.T) {
	f := newFake()
	push(t, f, createPlaylist("p1", "Gym", 100), createPlaylist("p2", "Gym", 110))
	if len(f.playlists) != 1 || f.playlists[0].ID != "p1" || f.playlists[0].CreatedOn != 100 {
		t.Fatalf("duplicate name not ignored: %+v", f.playlists)
	}

	push(t, f, act(model.PlaylistDeleted, "", "p1", "", 50)) // stale
	if f.playlists[0].Deleted {
		t.Fatal("stale delete applied")
	}
	push(t, f, act(model.PlaylistDeleted, "", "p1", "", 200))
	if p := f.playlists[0]; !p.Deleted || p.LastModified != 200 {
		t.Fatalf("delete not applied: %+v", p)
	}
	push(t, f, createPlaylist("p1", "Gym", 150)) // stale re-create of the same id
	if !f.playlists[0].Deleted {
		t.Fatal("stale re-create restored playlist")
	}

	// A new playlist may reuse the name of a deleted one.
	push(t, f, createPlaylist("p3", "Gym", 300))
	if len(f.playlists) != 2 || f.playlists[1].ID != "p3" || f.playlists[1].Deleted || !f.playlists[0].Deleted {
		t.Fatalf("recreate with same name: %+v", f.playlists)
	}

	// Undeleting p1 now would clash with the active "Gym": skipped.
	push(t, f, createPlaylist("p1", "Gym", 400))
	if !f.playlists[0].Deleted {
		t.Fatal("undelete created a duplicate active name")
	}

	// Re-creating an existing id is a no-op; a newer re-create restores it.
	push(t, f, act(model.PlaylistDeleted, "", "p3", "", 500), createPlaylist("p1", "Gym", 600))
	if p := f.playlists[0]; p.Deleted || p.LastModified != 600 {
		t.Fatalf("re-create did not restore: %+v", p)
	}
	push(t, f, createPlaylist("p1", "Other", 700)) // redundant: only LastModified advances
	if p := f.playlists[0]; p.Name != "Gym" || p.Deleted || p.LastModified != 700 {
		t.Fatalf("re-create of active id changed it: %+v", p)
	}
}

func TestPlaylistCreatedOtherUsersID(t *testing.T) {
	f := newFake()
	push(t, f, createPlaylist("p1", "Gym", 100))
	err := New(f).PushActions(context.Background(), "user-2", model.PushActionsRequest{
		Actions: []model.UserActionDTO{createPlaylist("p1", "Mine", 200)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.playlists) != 1 || f.playlists[0].UserID != user || f.playlists[0].Name != "Gym" {
		t.Fatalf("playlists = %+v", f.playlists)
	}
}

func TestPlaylistSongs(t *testing.T) {
	f := newFake()
	push(t, f, like("s1", "u1", 1), createPlaylist("p1", "Gym", 1), addToPlaylist("s1", "p1", 3, 100))
	if len(f.playlistSongs) != 1 {
		t.Fatalf("not added: %+v", f.playlistSongs)
	}
	if ps := f.playlistSongs[0]; ps.Position != 3 || ps.AddedOn != 100 || ps.LastModified != 100 {
		t.Fatalf("bad row: %+v", ps)
	}

	push(t, f, addToPlaylist("s1", "p1", 7, 150)) // already present: ignored
	if f.playlistSongs[0].Position != 3 || len(f.playlistSongs) != 1 {
		t.Fatal("duplicate add not ignored")
	}

	push(t, f, act(model.SongRemovedFromPlaylist, "s1", "p1", "", 90)) // stale
	if f.playlistSongs[0].Deleted {
		t.Fatal("stale remove applied")
	}
	push(t, f, act(model.SongRemovedFromPlaylist, "s1", "p1", "", 200))
	if ps := f.playlistSongs[0]; !ps.Deleted || ps.LastModified != 200 {
		t.Fatalf("remove not applied: %+v", ps)
	}

	push(t, f, addToPlaylist("s1", "p1", 5, 300))
	if ps := f.playlistSongs[0]; ps.Deleted || ps.Position != 5 || ps.LastModified != 300 {
		t.Fatalf("re-add did not restore: %+v", ps)
	}
}

func TestReordered(t *testing.T) {
	f := newFake()
	push(t, f, like("s1", "u1", 1), createPlaylist("p1", "Gym", 1), addToPlaylist("s1", "p1", 0, 100))
	push(t, f, act(model.PlaylistSongReordered, "s1", "p1", `{"position":4}`, 200))
	if ps := f.playlistSongs[0]; ps.Position != 4 || ps.LastModified != 200 {
		t.Fatalf("reorder not applied: %+v", ps)
	}
	push(t, f, act(model.PlaylistSongReordered, "s1", "p1", `{"position":9}`, 150)) // stale
	if ps := f.playlistSongs[0]; ps.Position != 4 {
		t.Fatalf("stale reorder applied: %+v", ps)
	}
	push(t, f, act(model.PlaylistSongReordered, "s1", "p1", `{}`, 300)) // missing position
	if ps := f.playlistSongs[0]; ps.Position != 4 {
		t.Fatalf("invalid reorder applied: %+v", ps)
	}
}

func TestAliasResolution(t *testing.T) {
	f := newFake()
	ctx := context.Background()
	// user-2 owns the canonical song for url u1.
	if err := New(f).PushActions(ctx, "user-2", model.PushActionsRequest{Actions: []model.UserActionDTO{like("canon", "u1", 1)}}); err != nil {
		t.Fatal(err)
	}
	// This user likes the same url under its own id, then uses that id.
	push(t, f, like("mine", "u1", 10), createPlaylist("p1", "Gym", 10), addToPlaylist("mine", "p1", 0, 20))
	if len(f.songs) != 1 || f.songs[0].ID != "canon" {
		t.Fatalf("songs = %+v", f.songs)
	}
	if got := f.aliases[[2]string{user, "mine"}]; got != "canon" {
		t.Fatalf("alias = %q", got)
	}
	if len(f.playlistSongs) != 1 || f.playlistSongs[0].SongID != "canon" {
		t.Fatalf("playlist songs = %+v", f.playlistSongs)
	}
	push(t, f, act(model.SongRemovedFromPlaylist, "mine", "p1", "", 30), act(model.SongUnliked, "mine", "", "", 30))
	if !f.playlistSongs[0].Deleted || !userSong(t, f, "canon").Deleted {
		t.Fatal("alias not resolved on remove/unlike")
	}
	lib, _ := New(f).FetchLibrary(ctx, "user-2")
	if len(lib.LikedSongs) != 1 || lib.LikedSongs[0].ID != "canon" {
		t.Fatalf("other user's library changed: %+v", lib)
	}
}

func TestSongIDClashGetsFreshID(t *testing.T) {
	f := newFake()
	ctx := context.Background()
	// Another user's song already uses id s1 for url u1.
	if err := New(f).PushActions(ctx, "user-2", model.PushActionsRequest{Actions: []model.UserActionDTO{like("s1", "u1", 1)}}); err != nil {
		t.Fatal(err)
	}
	push(t, f, like("s1", "u2", 2), createPlaylist("p1", "Gym", 2), addToPlaylist("s1", "p1", 0, 3))
	if len(f.songs) != 2 || f.songs[1].ID == "s1" || f.songs[1].URL != "u2" {
		t.Fatalf("songs = %+v", f.songs)
	}
	fresh := f.songs[1].ID
	if got := f.aliases[[2]string{user, "s1"}]; got != fresh {
		t.Fatalf("alias = %q, want %q", got, fresh)
	}
	if len(f.playlistSongs) != 1 || f.playlistSongs[0].SongID != fresh {
		t.Fatalf("playlist songs = %+v", f.playlistSongs)
	}
	if _, ok := f.aliases[[2]string{"user-2", "s1"}]; ok {
		t.Fatal("alias recorded for the canonical owner")
	}
}

func TestPushActionsIdempotent(t *testing.T) {
	f := newFake()
	a := like("s1", "u1", 1)
	push(t, f, a, createPlaylist("p1", "Gym", 2), a) // duplicate inside the batch
	if len(f.actions) != 2 {
		t.Fatalf("actions = %d", len(f.actions))
	}
	unlike := act(model.SongUnliked, "s1", "", "", 3)
	push(t, f, unlike)
	relike := like("s1", "u1", 4)
	// Retrying the old batch must not re-apply anything.
	push(t, f, a, unlike, relike)
	if len(f.actions) != 4 {
		t.Fatalf("actions after retry = %d", len(f.actions))
	}
	if us := userSong(t, f, "s1"); us.Deleted || us.LastModified != 4 {
		t.Fatalf("user song = %+v", us)
	}
	// Action ids are per user: another user may reuse the uuid.
	if err := New(f).PushActions(context.Background(), "user-2", model.PushActionsRequest{Actions: []model.UserActionDTO{a}}); err != nil {
		t.Fatal(err)
	}
	if len(f.actions) != 5 {
		t.Fatalf("other user's action not stored")
	}
}

func TestPushActionsAppliesInCreatedAtOrder(t *testing.T) {
	f := newFake()
	// Sent out of order: the add (t=3) must run after the like and create.
	push(t, f, addToPlaylist("s1", "p1", 0, 3), createPlaylist("p1", "Gym", 2), like("s1", "u1", 1))
	if len(f.playlistSongs) != 1 {
		t.Fatalf("playlist songs = %+v", f.playlistSongs)
	}
	if len(f.locks) != 1 || f.locks[0] != user {
		t.Fatalf("locks = %v", f.locks)
	}
}

func TestPushActionsSavepointIsolation(t *testing.T) {
	f := newFake()
	push(t, f, createPlaylist("p1", "Gym", 1))
	// UpdatePlaylist writes, then fails with a skip error: the write must be
	// rolled back to the savepoint, and the rest of the batch still applies.
	f.failUpdatePlaylist = skipf("boom")
	push(t, f, act(model.PlaylistDeleted, "", "p1", "", 2), like("s1", "u1", 3))
	if p := f.playlists[0]; p.Deleted || p.LastModified != 1 {
		t.Fatalf("failed action not rolled back: %+v", p)
	}
	if len(f.userSongs) != 1 || len(f.actions) != 3 {
		t.Fatalf("batch aborted: %d user songs, %d actions", len(f.userSongs), len(f.actions))
	}
}

func TestPushActionsInfraErrorFailsBatch(t *testing.T) {
	f := newFake()
	push(t, f, createPlaylist("p1", "Gym", 1))
	before := f.snapshot()
	dbErr := errors.New("connection reset")
	f.failUpdatePlaylist = dbErr
	err := New(f).PushActions(context.Background(), user, model.PushActionsRequest{Actions: []model.UserActionDTO{
		like("s1", "u1", 1), act(model.PlaylistDeleted, "", "p1", "", 2), like("s2", "u2", 3),
	}})
	if !errors.Is(err, dbErr) || errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v, want the db error", err)
	}
	if len(f.actions) != len(before.actions) || len(f.userSongs) != 0 || len(f.songs) != 0 || f.playlists[0].Deleted {
		t.Fatalf("failed push persisted: %d actions, %d user songs, %d songs, %+v",
			len(f.actions), len(f.userSongs), len(f.songs), f.playlists[0])
	}
	// The retry succeeds once the database is back.
	f.failUpdatePlaylist = nil
	push(t, f, act(model.PlaylistDeleted, "", "p1", "", 2))
	if !f.playlists[0].Deleted {
		t.Fatal("retry not applied")
	}
}

// TestRedundantActionsAdvanceLastModified: a no-op action whose intent
// matches the current state (like of a liked song, ...) must still advance
// LastModified, so an older opposite action arriving later loses.
func TestRedundantActionsAdvanceLastModified(t *testing.T) {
	unlike := func(at int64) model.UserActionDTO { return act(model.SongUnliked, "s1", "", "", at) }
	del := func(at int64) model.UserActionDTO { return act(model.PlaylistDeleted, "", "p1", "", at) }
	remove := func(at int64) model.UserActionDTO { return act(model.SongRemovedFromPlaylist, "s1", "p1", "", at) }
	add := func(at int64) model.UserActionDTO { return addToPlaylist("s1", "p1", 0, at) }
	base := []model.UserActionDTO{like("s1", "u1", 1), createPlaylist("p1", "Gym", 1)}

	tests := []struct {
		name    string
		pushes  []model.UserActionDTO // each pushed separately, in this order
		deleted func(f *fakeRepo) bool
		want    bool
		wantLM  int64
	}{
		{"like, like, late unlike", []model.UserActionDTO{like("s1", "u1", 5), unlike(3)},
			func(f *fakeRepo) bool { return f.userSongs[0].Deleted }, false, 5},
		{"unlike, unlike, late like", []model.UserActionDTO{unlike(2), unlike(5), like("s1", "u1", 3)},
			func(f *fakeRepo) bool { return f.userSongs[0].Deleted }, true, 5},
		{"create, create, late delete", []model.UserActionDTO{createPlaylist("p1", "Gym", 5), del(3)},
			func(f *fakeRepo) bool { return f.playlists[0].Deleted }, false, 5},
		{"delete, delete, late create", []model.UserActionDTO{del(2), del(5), createPlaylist("p1", "Gym", 3)},
			func(f *fakeRepo) bool { return f.playlists[0].Deleted }, true, 5},
		{"add, add, late remove", []model.UserActionDTO{add(2), add(5), remove(3)},
			func(f *fakeRepo) bool { return f.playlistSongs[0].Deleted }, false, 5},
		{"remove, remove, late add", []model.UserActionDTO{add(2), remove(3), remove(6), add(4)},
			func(f *fakeRepo) bool { return f.playlistSongs[0].Deleted }, true, 6},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake()
			push(t, f, base...)
			for _, a := range tt.pushes {
				push(t, f, a)
			}
			if got := tt.deleted(f); got != tt.want {
				t.Fatalf("deleted = %v, want %v", got, tt.want)
			}
			var lm int64
			switch {
			case strings.Contains(tt.name, "like"):
				lm = f.userSongs[0].LastModified
			case strings.Contains(tt.name, "add") || strings.Contains(tt.name, "remove"):
				lm = f.playlistSongs[0].LastModified
			default:
				lm = f.playlists[0].LastModified
			}
			if lm != tt.wantLM {
				t.Fatalf("LastModified = %d, want %d", lm, tt.wantLM)
			}
		})
	}
}

func TestPushActionsStringValidation(t *testing.T) {
	nul, bad := "a\x00b", "a\xffb"
	long := strings.Repeat("x", MaxIDLen+1)
	tests := []struct {
		name string
		a    model.UserActionDTO
	}{
		{"nul actionUuid", model.UserActionDTO{ActionUUID: nul, Type: model.SongUnliked, CreatedAt: 1}},
		{"invalid utf8 actionUuid", model.UserActionDTO{ActionUUID: bad, Type: model.SongUnliked, CreatedAt: 1}},
		{"nul songUuid", model.UserActionDTO{ActionUUID: "a", Type: model.SongUnliked, CreatedAt: 1, SongUUID: &nul}},
		{"long songUuid", model.UserActionDTO{ActionUUID: "a", Type: model.SongUnliked, CreatedAt: 1, SongUUID: &long}},
		{"invalid utf8 playlistUuid", model.UserActionDTO{ActionUUID: "a", Type: model.PlaylistDeleted, CreatedAt: 1, PlaylistUUID: &bad}},
		{"long playlistUuid", model.UserActionDTO{ActionUUID: "a", Type: model.PlaylistDeleted, CreatedAt: 1, PlaylistUUID: &long}},
		{"nul payload", model.UserActionDTO{ActionUUID: "a", Type: model.SongUnliked, CreatedAt: 1, Payload: &nul}},
		{"invalid utf8 payload", model.UserActionDTO{ActionUUID: "a", Type: model.SongUnliked, CreatedAt: 1, Payload: &bad}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake()
			err := New(f).PushActions(context.Background(), user, model.PushActionsRequest{
				Actions: []model.UserActionDTO{like("s1", "u1", 1), tt.a},
			})
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
			if len(f.actions) != 0 || len(f.songs) != 0 {
				t.Fatal("rejected batch stored something")
			}
		})
	}
	// At the limit is fine.
	okID := strings.Repeat("x", MaxIDLen)
	push(t, newFake(), act(model.SongUnliked, okID, "", "", 1))
}

// Bad payload contents are a skipped action, not a failed batch.
func TestPayloadValidationSkipsAction(t *testing.T) {
	longURL := strings.Repeat("u", MaxURLLen+1)
	longText := strings.Repeat("t", MaxTextLen+1)
	tests := []struct {
		name   string
		action model.UserActionDTO
	}{
		{"nul title", act(model.SongLiked, "s9", "", `{"url":"u9","title":"a\u0000b","artist":"A","downloaded_at":1}`, 5)},
		{"nul url", act(model.SongLiked, "s9", "", `{"url":"u\u00009","title":"T","artist":"A","downloaded_at":1}`, 5)},
		{"long url", act(model.SongLiked, "s9", "", fmt.Sprintf(`{"url":%q,"title":"T","artist":"A","downloaded_at":1}`, longURL), 5)},
		{"long artist", act(model.SongLiked, "s9", "", fmt.Sprintf(`{"url":"u9","title":"T","artist":%q,"downloaded_at":1}`, longText), 5)},
		{"nul name", act(model.PlaylistCreated, "", "p9", `{"name":"G\u0000","created_at":1}`, 5)},
		{"long name", act(model.PlaylistCreated, "", "p9", fmt.Sprintf(`{"name":%q,"created_at":1}`, longText), 5)},
		{"position overflow", addToPlaylist("s1", "p1", 1<<40, 5)},
		{"reorder overflow", act(model.PlaylistSongReordered, "s1", "p1", fmt.Sprintf(`{"position":%d}`, -(1<<40)), 5)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake()
			push(t, f, like("s1", "u1", 1), createPlaylist("p1", "Gym", 1))
			if tt.action.Type == model.PlaylistSongReordered {
				push(t, f, addToPlaylist("s1", "p1", 0, 2))
			}
			before := f.snapshot()
			push(t, f, tt.action, like("s2", "u2", 6))
			if len(f.actions) != len(before.actions)+2 {
				t.Fatalf("actions not stored")
			}
			if len(f.songs) != len(before.songs)+1 || len(f.playlists) != len(before.playlists) ||
				len(f.playlistSongs) != len(before.playlistSongs) {
				t.Fatalf("bad action applied or batch aborted: %+v", f.songs)
			}
			for _, ps := range f.playlistSongs {
				if ps.Position != 0 {
					t.Fatalf("position changed: %+v", ps)
				}
			}
		})
	}
}

func TestEnsureSongsInsertsInURLOrder(t *testing.T) {
	f := newFake()
	err := New(f).Bootstrap(context.Background(), user, model.BootstrapRequest{Songs: []model.SongDTO{
		{ID: "c", URL: "u3"}, {ID: "a", URL: "u1"}, {ID: "b", URL: "u2"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(f.songInsertOrder); got != "[u1 u2 u3]" {
		t.Fatalf("insert order = %s", got)
	}
}

func TestAliasCollisionCanonicalWins(t *testing.T) {
	f := newFake()
	ctx := context.Background()
	// user-2 owns canonical id "canon" for url u1.
	if err := New(f).PushActions(ctx, "user-2", model.PushActionsRequest{Actions: []model.UserActionDTO{like("canon", "u1", 1)}}); err != nil {
		t.Fatal(err)
	}
	// This user likes u2 under client id "canon" (clash: fresh id + alias).
	push(t, f, like("canon", "u2", 2))
	u2, _ := f.GetSongByURL(ctx, "u2")
	if f.aliases[[2]string{user, "canon"}] != u2.ID {
		t.Fatalf("aliases = %+v", f.aliases)
	}
	// Then likes u1 under another id; GET /sync now reports "canon" for u1,
	// and a device that adopted it sends "canon" meaning u1.
	push(t, f, like("k", "u1", 3))
	push(t, f, act(model.SongUnliked, "canon", "", "", 4))
	if !userSong(t, f, "canon").Deleted {
		t.Fatal("canonical id in library did not win over the alias")
	}
	if userSong(t, f, u2.ID).Deleted {
		t.Fatal("alias target unliked")
	}

	// The latest alias for a client id wins.
	push(t, f, like("z", "u2", 5)) // z -> u2's id
	push(t, f, like("z", "u1", 6)) // z -> canon
	if got := f.aliases[[2]string{user, "z"}]; got != "canon" {
		t.Fatalf("alias z = %q, want canon", got)
	}
}

func TestPushActionsValidation(t *testing.T) {
	long := strings.Repeat("x", MaxActionUUIDLen+1)
	big := strings.Repeat("x", MaxPayloadBytes+1)
	many := make([]model.UserActionDTO, MaxActionsPerPush+1)
	for i := range many {
		many[i] = act(model.SongUnliked, "s", "", "", 1)
	}
	tests := []struct {
		name    string
		actions []model.UserActionDTO
	}{
		{"too many", many},
		{"empty uuid", []model.UserActionDTO{{Type: model.SongUnliked, CreatedAt: 1}}},
		{"long uuid", []model.UserActionDTO{{ActionUUID: long, Type: model.SongUnliked, CreatedAt: 1}}},
		{"missing type", []model.UserActionDTO{{ActionUUID: "a", CreatedAt: 1}}},
		{"zero createdAt", []model.UserActionDTO{{ActionUUID: "a", Type: model.SongUnliked}}},
		{"negative createdAt", []model.UserActionDTO{{ActionUUID: "a", Type: model.SongUnliked, CreatedAt: -5}}},
		{"big payload", []model.UserActionDTO{{ActionUUID: "a", Type: model.SongUnliked, CreatedAt: 1, Payload: &big}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake()
			err := New(f).PushActions(context.Background(), user, model.PushActionsRequest{Actions: tt.actions})
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
			if len(f.actions) != 0 {
				t.Fatal("actions stored")
			}
		})
	}
	ok := make([]model.UserActionDTO, MaxActionsPerPush)
	for i := range ok {
		ok[i] = act(model.SongUnliked, "s", "", "", 1)
	}
	if err := New(newFake()).PushActions(context.Background(), user, model.PushActionsRequest{Actions: ok}); err != nil {
		t.Fatalf("max batch rejected: %v", err)
	}
}

func TestPushActionsEmpty(t *testing.T) {
	f := newFake()
	if err := New(f).PushActions(context.Background(), user, model.PushActionsRequest{}); err != nil {
		t.Fatal(err)
	}
	if len(f.actions) != 0 {
		t.Fatal("stored actions")
	}
}

func TestFetchActions(t *testing.T) {
	f := newFake()
	push(t, f, act(model.PlaylistDeleted, "", "x", "", 300),
		act(model.PlaylistDeleted, "", "x", "", 100),
		act(model.PlaylistDeleted, "", "x", "", 200))
	s := New(f)

	res, err := s.FetchActions(context.Background(), user, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, a := range res.Actions {
		got = append(got, a.CreatedAt)
		if a.LocalID == 0 || a.ActionUUID == "" {
			t.Errorf("missing ids: %+v", a)
		}
	}
	if fmt.Sprint(got) != "[100 200 300]" {
		t.Errorf("order = %v", got)
	}

	if res.HasMore != nil {
		t.Error("hasMore set without limit")
	}

	res, _ = s.FetchActions(context.Background(), user, f.actions[1].ID, 0)
	if len(res.Actions) != 1 || res.Actions[0].CreatedAt != 200 {
		t.Errorf("after filter: %+v", res.Actions)
	}

	res, _ = s.FetchActions(context.Background(), "nobody", 0, 0)
	if res.Actions == nil {
		t.Error("nil actions")
	}
}

func TestFetchActionsLimit(t *testing.T) {
	f := newFake()
	push(t, f, act(model.PlaylistDeleted, "", "x", "", 300),
		act(model.PlaylistDeleted, "", "x", "", 100),
		act(model.PlaylistDeleted, "", "x", "", 200))
	s := New(f)
	ctx := context.Background()

	res, err := s.FetchActions(ctx, user, 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Actions) != 2 || res.HasMore == nil || !*res.HasMore ||
		res.Actions[0].LocalID >= res.Actions[1].LocalID || res.Actions[0].CreatedAt != 300 {
		t.Fatalf("page 1 = %+v hasMore=%v", res.Actions, res.HasMore)
	}
	res, _ = s.FetchActions(ctx, user, res.Actions[1].LocalID, 2)
	if len(res.Actions) != 1 || res.HasMore == nil || *res.HasMore {
		t.Fatalf("page 2 = %+v", res)
	}
	res, _ = s.FetchActions(ctx, user, 0, 3)
	if len(res.Actions) != 3 || *res.HasMore {
		t.Fatalf("exact page = %+v", res)
	}
}

func TestBootstrapAndFetchLibrary(t *testing.T) {
	f := newFake()
	s := New(f)
	ctx := context.Background()

	empty, err := s.FetchLibrary(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if empty.LikedSongs == nil || empty.Playlists == nil || empty.PlaylistSongs == nil {
		t.Fatalf("nil lists: %+v", empty)
	}

	err = s.Bootstrap(ctx, user, model.BootstrapRequest{
		DeviceID: "dev",
		Songs: []model.SongDTO{
			{ID: "s1", Title: "T1", Artist: "A", URL: "u1", DownloadedAt: ptr(int64(10))},
			{ID: "s2", Title: "T2", Artist: "A", URL: "u2"},
		},
		Playlists:     []model.PlaylistDTO{{ID: "p1", Name: "Gym", CreatedOn: 20}},
		PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p1", SongID: "s1", Position: 0, AddedOn: 30}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if us := userSong(t, f, "s2"); us.AddedOn != 0 || us.LastModified != 0 {
		t.Errorf("null downloaded_at: %+v", us)
	}
	if f.songs[0].AddedOn == nil || *f.songs[0].AddedOn == 0 {
		t.Error("song AddedOn not set")
	}
	if f.playlists[0].LastModified != 20 || f.playlistSongs[0].LastModified != 30 {
		t.Error("LastModified not initialised")
	}

	lib, err := s.FetchLibrary(ctx, user)
	if err != nil {
		t.Fatal(err)
	}
	if len(lib.LikedSongs) != 2 || len(lib.Playlists) != 1 || len(lib.PlaylistSongs) != 1 {
		t.Fatalf("library = %+v", lib)
	}
	if got := *lib.LikedSongs[0].DownloadedAt; got != 10 {
		t.Errorf("downloaded_at = %d", got)
	}

	// Bootstrap is idempotent: a retry changes nothing.
	before := f.snapshot()
	if err := s.Bootstrap(ctx, user, model.BootstrapRequest{
		Songs:         []model.SongDTO{{ID: "s1", Title: "T1", Artist: "A", URL: "u1"}},
		Playlists:     []model.PlaylistDTO{{ID: "p1", Name: "Gym", CreatedOn: 20}},
		PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p1", SongID: "s1", Position: 0, AddedOn: 30}},
	}); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if len(f.songs) != len(before.songs) || len(f.userSongs) != len(before.userSongs) ||
		len(f.playlists) != len(before.playlists) || len(f.playlistSongs) != len(before.playlistSongs) {
		t.Fatal("retry changed the library")
	}

	// Another user cannot put songs into this user's playlist.
	err = s.Bootstrap(ctx, "intruder", model.BootstrapRequest{
		PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p1", SongID: "s2", Position: 1, AddedOn: 40}},
	})
	if !errors.Is(err, ErrInvalid) || len(f.playlistSongs) != 1 {
		t.Errorf("cross-user bootstrap: err = %v, playlist songs = %d", err, len(f.playlistSongs))
	}
	// ...nor claim its playlist id.
	err = s.Bootstrap(ctx, "intruder", model.BootstrapRequest{
		Playlists: []model.PlaylistDTO{{ID: "p1", Name: "Mine"}},
	})
	if !errors.Is(err, ErrConflict) {
		t.Errorf("foreign playlist id: err = %v", err)
	}
}

func TestBootstrapSharedSongs(t *testing.T) {
	f := newFake()
	s := New(f)
	ctx := context.Background()
	if err := s.Bootstrap(ctx, "user-2", model.BootstrapRequest{
		Songs: []model.SongDTO{{ID: "x1", Title: "T", Artist: "A", URL: "u1"}, {ID: "s9", Title: "T", Artist: "A", URL: "u9"}},
	}); err != nil {
		t.Fatal(err)
	}
	// Same url under another id, and a client id ("s9") that clashes with
	// another url's canonical id.
	err := s.Bootstrap(ctx, user, model.BootstrapRequest{
		Songs: []model.SongDTO{
			{ID: "s1", Title: "T", Artist: "A", URL: "u1", DownloadedAt: ptr(int64(5))},
			{ID: "s9", Title: "T", Artist: "A", URL: "u2"},
		},
		Playlists:     []model.PlaylistDTO{{ID: "p1", Name: "Gym", CreatedOn: 1}},
		PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p1", SongID: "s1"}, {PlaylistID: "p1", SongID: "s9", Position: 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.songs) != 3 {
		t.Fatalf("songs = %+v", f.songs)
	}
	u2, _ := f.GetSongByURL(ctx, "u2")
	if u2 == nil || u2.ID == "s9" {
		t.Fatalf("clashing id reused: %+v", u2)
	}
	if f.aliases[[2]string{user, "s1"}] != "x1" || f.aliases[[2]string{user, "s9"}] != u2.ID {
		t.Fatalf("aliases = %+v", f.aliases)
	}
	lib, _ := s.FetchLibrary(ctx, user)
	if len(lib.LikedSongs) != 2 || len(lib.PlaylistSongs) != 2 {
		t.Fatalf("library = %+v", lib)
	}
	got := map[string]bool{}
	for _, ps := range lib.PlaylistSongs {
		got[ps.SongID] = true
	}
	if !got["x1"] || !got[u2.ID] {
		t.Fatalf("playlist songs not canonical: %+v", lib.PlaylistSongs)
	}
	// Later actions using the client id resolve through the alias.
	push(t, f, act(model.SongUnliked, "s9", "", "", 100))
	if !userSong(t, f, u2.ID).Deleted {
		t.Fatal("alias not used by unlike")
	}
}

func TestBootstrapErrors(t *testing.T) {
	ctx := context.Background()
	long := func(n int) string { return strings.Repeat("x", n+1) }
	tests := []struct {
		name string
		req  model.BootstrapRequest
		want error
	}{
		{"nul title", model.BootstrapRequest{Songs: []model.SongDTO{{ID: "s5", URL: "u5", Title: "a\x00"}}}, ErrInvalid},
		{"invalid utf8 artist", model.BootstrapRequest{Songs: []model.SongDTO{{ID: "s5", URL: "u5", Artist: "\xff"}}}, ErrInvalid},
		{"long song id", model.BootstrapRequest{Songs: []model.SongDTO{{ID: long(MaxIDLen), URL: "u5"}}}, ErrInvalid},
		{"long url", model.BootstrapRequest{Songs: []model.SongDTO{{ID: "s5", URL: long(MaxURLLen)}}}, ErrInvalid},
		{"long title", model.BootstrapRequest{Songs: []model.SongDTO{{ID: "s5", URL: "u5", Title: long(MaxTextLen)}}}, ErrInvalid},
		{"nul playlist id", model.BootstrapRequest{Playlists: []model.PlaylistDTO{{ID: "p\x00", Name: "N"}}}, ErrInvalid},
		{"long playlist name", model.BootstrapRequest{Playlists: []model.PlaylistDTO{{ID: "p5", Name: long(MaxTextLen)}}}, ErrInvalid},
		{"long playlist_songs song id", model.BootstrapRequest{PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p1", SongID: long(MaxIDLen)}}}, ErrInvalid},
		{"nul playlist_songs playlist id", model.BootstrapRequest{PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p\x00", SongID: "s1"}}}, ErrInvalid},
		{"position overflow", model.BootstrapRequest{PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p1", SongID: "s1", Position: 1 << 40}}}, ErrInvalid},
		{"song without url", model.BootstrapRequest{Songs: []model.SongDTO{{ID: "s1"}}}, ErrInvalid},
		{"playlist without name", model.BootstrapRequest{Playlists: []model.PlaylistDTO{{ID: "p1"}}}, ErrInvalid},
		{"unknown playlist", model.BootstrapRequest{PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p9", SongID: "s1"}}}, ErrInvalid},
		{"song not in library", model.BootstrapRequest{
			Playlists:     []model.PlaylistDTO{{ID: "p2", Name: "New"}},
			PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p2", SongID: "nope"}},
		}, ErrInvalid},
		{"duplicate active name", model.BootstrapRequest{Playlists: []model.PlaylistDTO{{ID: "p2", Name: "Gym"}}}, ErrConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFake()
			push(t, f, like("s1", "u1", 1), createPlaylist("p1", "Gym", 1))
			before := f.snapshot()
			err := New(f).Bootstrap(ctx, user, tt.req)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if len(f.playlists) != len(before.playlists) || len(f.songs) != len(before.songs) {
				t.Fatal("failed bootstrap not rolled back")
			}
		})
	}
}
func TestBootstrapPlaylistSongUnlikedSong(t *testing.T) {
	f := newFake()
	push(t, f, like("s1", "u1", 1), act(model.SongUnliked, "s1", "", "", 2), createPlaylist("p1", "Gym", 1))
	err := New(f).Bootstrap(context.Background(), user, model.BootstrapRequest{
		PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p1", SongID: "s1"}},
	})
	if !errors.Is(err, ErrInvalid) || len(f.playlistSongs) != 0 {
		t.Fatalf("err = %v, playlist songs = %+v", err, f.playlistSongs)
	}
}

func TestFetchLibraryUsesReadTx(t *testing.T) {
	f := newFake()
	if _, err := New(f).FetchLibrary(context.Background(), user); err != nil {
		t.Fatal(err)
	}
	if f.readTxs != 1 {
		t.Fatalf("read txs = %d", f.readTxs)
	}
}

func TestFetchLibraryFiltersSoftDeleted(t *testing.T) {
	f := newFake()
	push(t, f,
		like("s1", "u1", 1), like("s2", "u2", 1), act(model.SongUnliked, "s1", "", "", 2),
		createPlaylist("p1", "Keep", 1), createPlaylist("p2", "Gone", 1),
		addToPlaylist("s2", "p1", 0, 3), addToPlaylist("s2", "p2", 0, 3),
		act(model.PlaylistDeleted, "", "p2", "", 4))
	like3 := like("s3", "u3", 5)
	push(t, f, like3, addToPlaylist("s3", "p1", 1, 6), act(model.SongRemovedFromPlaylist, "s3", "p1", "", 7))

	lib, err := New(f).FetchLibrary(context.Background(), user)
	if err != nil {
		t.Fatal(err)
	}
	if len(lib.LikedSongs) != 2 || lib.LikedSongs[0].ID != "s2" || lib.LikedSongs[1].ID != "s3" {
		t.Errorf("liked songs: %+v", lib.LikedSongs)
	}
	if len(lib.Playlists) != 1 || lib.Playlists[0].ID != "p1" {
		t.Errorf("playlists: %+v", lib.Playlists)
	}
	if len(lib.PlaylistSongs) != 1 || lib.PlaylistSongs[0].PlaylistID != "p1" || lib.PlaylistSongs[0].SongID != "s2" {
		t.Errorf("playlist songs: %+v", lib.PlaylistSongs)
	}
}
