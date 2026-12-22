package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"musitify/internal/model"
	"musitify/internal/store"
)

// pgEnv runs the service against a real Postgres (MUSITIFY_TEST_DATABASE_URL).
type pgEnv struct {
	t   *testing.T
	db  *store.Postgres
	svc Service
	sfx string
}

func openPG(t *testing.T) *pgEnv {
	t.Helper()
	url := os.Getenv("MUSITIFY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("MUSITIFY_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(db.Close)
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return &pgEnv{t: t, db: db, svc: New(db.Library()), sfx: fmt.Sprintf("-%d", time.Now().UnixNano())}
}

// id returns name made unique for this test run.
func (e *pgEnv) id(name string) string { return name + e.sfx }

func (e *pgEnv) user(name string) string {
	e.t.Helper()
	id := e.id(name)
	err := e.db.CreateUser(context.Background(),
		model.User{ID: id, Username: id, PasswordHash: "x"},
		model.Device{UserID: id, DeviceID: "d", Name: "d", TokenHash: []byte("tok" + id)})
	if err != nil {
		e.t.Fatalf("create user: %v", err)
	}
	return id
}

func (e *pgEnv) push(userID string, actions ...model.UserActionDTO) {
	e.t.Helper()
	if err := e.svc.PushActions(context.Background(), userID, model.PushActionsRequest{DeviceID: "d", Actions: actions}); err != nil {
		e.t.Fatalf("push: %v", err)
	}
}

func (e *pgEnv) library(userID string) model.LibraryResponse {
	e.t.Helper()
	lib, err := e.svc.FetchLibrary(context.Background(), userID)
	if err != nil {
		e.t.Fatalf("fetch library: %v", err)
	}
	return lib
}

func TestPGBootstrapSharedURLAndRetry(t *testing.T) {
	e := openPG(t)
	ctx := context.Background()
	alice, bob := e.user("alice"), e.user("bob")
	u1, u2 := e.id("https://x/1"), e.id("https://x/2")

	if err := e.svc.Bootstrap(ctx, alice, model.BootstrapRequest{
		Songs: []model.SongDTO{{ID: e.id("a-s1"), Title: "T", Artist: "A", URL: u1}},
	}); err != nil {
		t.Fatal(err)
	}
	// Bob has the same url under his own id and a clashing id for another url.
	bobReq := model.BootstrapRequest{
		Songs: []model.SongDTO{
			{ID: e.id("b-s1"), Title: "T", Artist: "A", URL: u1, DownloadedAt: ptr(int64(7))},
			{ID: e.id("a-s1"), Title: "T2", Artist: "A", URL: u2},
		},
		Playlists: []model.PlaylistDTO{{ID: e.id("b-p1"), Name: "Gym", CreatedOn: 1}},
		PlaylistSongs: []model.PlaylistSongDTO{
			{PlaylistID: e.id("b-p1"), SongID: e.id("b-s1"), Position: 0, AddedOn: 2},
			{PlaylistID: e.id("b-p1"), SongID: e.id("a-s1"), Position: 1, AddedOn: 2},
		},
	}
	for i := 0; i < 2; i++ { // second run is a retry
		if err := e.svc.Bootstrap(ctx, bob, bobReq); err != nil {
			t.Fatalf("bootstrap %d: %v", i, err)
		}
	}
	lib := e.library(bob)
	if len(lib.LikedSongs) != 2 || len(lib.Playlists) != 1 || len(lib.PlaylistSongs) != 2 {
		t.Fatalf("bob library = %+v", lib)
	}
	ids := map[string]string{}
	for _, s := range lib.LikedSongs {
		ids[s.URL] = s.ID
	}
	if ids[u1] != e.id("a-s1") || ids[u2] == e.id("a-s1") || ids[u2] == "" {
		t.Fatalf("canonical ids = %v", ids)
	}
	for _, ps := range lib.PlaylistSongs {
		if ps.SongID != ids[u1] && ps.SongID != ids[u2] {
			t.Fatalf("non-canonical playlist song %+v", ps)
		}
	}
	if a := e.library(alice); len(a.LikedSongs) != 1 || a.LikedSongs[0].ID != e.id("a-s1") || a.LikedSongs[0].URL != u1 {
		t.Fatalf("alice library = %+v", a)
	}

	// Later actions by bob with his client ids resolve to canonical ids.
	// "a-s1" is both bob's alias (for u2) and the canonical id of u1, which
	// is in bob's library: the canonical id wins (devices adopt the ids
	// from GET /sync), so the unlike targets u1.
	e.push(bob,
		act(model.SongRemovedFromPlaylist, e.id("b-s1"), e.id("b-p1"), "", 10),
		act(model.SongUnliked, e.id("a-s1"), "", "", 10))
	lib = e.library(bob)
	if len(lib.LikedSongs) != 1 || lib.LikedSongs[0].ID != ids[u2] {
		t.Fatalf("unlike via canonical id: %+v", lib.LikedSongs)
	}
	if len(lib.PlaylistSongs) != 1 || lib.PlaylistSongs[0].SongID != ids[u2] {
		t.Fatalf("remove via alias: %+v", lib.PlaylistSongs)
	}
	if a := e.library(alice); len(a.LikedSongs) != 1 {
		t.Fatal("bob's unlike touched alice")
	}

	// Client errors are reported, and roll everything back.
	err := e.svc.Bootstrap(ctx, alice, model.BootstrapRequest{
		Songs:     []model.SongDTO{{ID: e.id("a-new"), Title: "N", URL: e.id("https://x/new")}},
		Playlists: []model.PlaylistDTO{{ID: e.id("b-p1"), Name: "Steal"}},
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("foreign playlist: %v", err)
	}
	err = e.svc.Bootstrap(ctx, alice, model.BootstrapRequest{
		PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: e.id("b-p1"), SongID: e.id("a-s1")}},
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("foreign playlist song: %v", err)
	}
	if a := e.library(alice); len(a.LikedSongs) != 1 {
		t.Fatalf("failed bootstrap persisted songs: %+v", a.LikedSongs)
	}
}

func TestPGActions(t *testing.T) {
	e := openPG(t)
	ctx := context.Background()
	u := e.user("carol")
	s1, s2, p1, p2 := e.id("s1"), e.id("s2"), e.id("p1"), e.id("p2")

	likeS1 := like(s1, e.id("https://c/1"), 1)
	batch := []model.UserActionDTO{
		likeS1,
		like(s2, e.id("https://c/2"), 1),
		createPlaylist(p1, "Gym", 2),
		addToPlaylist(s1, p1, 0, 3),
		addToPlaylist(s2, p1, 1, 3),
	}
	e.push(u, batch...)
	unlike := act(model.SongUnliked, s1, "", "", 4)
	e.push(u, unlike)
	// Retrying the first batch must not re-apply the like.
	e.push(u, batch...)
	lib := e.library(u)
	if len(lib.LikedSongs) != 1 || lib.LikedSongs[0].ID != s2 {
		t.Fatalf("retry re-applied: %+v", lib.LikedSongs)
	}
	all, _ := e.svc.FetchActions(ctx, u, 0, 0)
	if len(all.Actions) != 6 {
		t.Fatalf("actions = %d", len(all.Actions))
	}

	// Delete and recreate a playlist with the same name.
	e.push(u, act(model.PlaylistDeleted, "", p1, "", 5), createPlaylist(p2, "Gym", 6), addToPlaylist(s2, p2, 0, 7))
	lib = e.library(u)
	if len(lib.Playlists) != 1 || lib.Playlists[0].ID != p2 {
		t.Fatalf("playlists = %+v", lib.Playlists)
	}
	if len(lib.PlaylistSongs) != 1 || lib.PlaylistSongs[0].PlaylistID != p2 {
		t.Fatalf("rows of deleted playlist returned: %+v", lib.PlaylistSongs)
	}

	// A payload Postgres can't store (NUL byte in the title) is a skipped
	// action, not a failed batch: the rest of the batch still applies.
	bad := act(model.SongLiked, e.id("s3"), "", fmt.Sprintf(`{"url":%q,"title":"a\u0000b","artist":"A","downloaded_at":1}`, e.id("https://c/3")), 8)
	e.push(u, bad, act(model.PlaylistSongReordered, s2, p2, `{"position":5}`, 9))
	lib = e.library(u)
	if len(lib.LikedSongs) != 1 || lib.PlaylistSongs[0].Position != 5 {
		t.Fatalf("after failing action: %+v", lib)
	}

	// Paging by localId.
	var seen []int64
	var cursor int64
	for {
		page, err := e.svc.FetchActions(ctx, u, cursor, 4)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range page.Actions {
			if a.LocalID <= cursor {
				t.Fatalf("page not ordered by localId: %+v", page.Actions)
			}
			cursor = a.LocalID
			seen = append(seen, a.LocalID)
		}
		if page.HasMore == nil {
			t.Fatal("hasMore missing")
		}
		if !*page.HasMore {
			break
		}
	}
	all, _ = e.svc.FetchActions(ctx, u, 0, 0)
	if len(seen) != len(all.Actions) || len(seen) != 11 {
		t.Fatalf("paged %d actions, total %d", len(seen), len(all.Actions))
	}
}

func TestPGConcurrentPushes(t *testing.T) {
	e := openPG(t)
	ctx := context.Background()
	u := e.user("dave")
	url := e.id("https://d/1")

	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- e.svc.PushActions(ctx, u, model.PushActionsRequest{Actions: []model.UserActionDTO{
				like(e.id(fmt.Sprintf("c%d", i)), url, int64(i+1)),
				createPlaylist(e.id(fmt.Sprintf("p%d", i)), "Same", int64(i+1)),
			}})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	lib := e.library(u)
	if len(lib.LikedSongs) != 1 || len(lib.Playlists) != 1 {
		t.Fatalf("library = %+v", lib)
	}
	all, _ := e.svc.FetchActions(ctx, u, 0, 0)
	if len(all.Actions) != 16 {
		t.Fatalf("actions = %d", len(all.Actions))
	}
}

// TestPGRedundantActionsLWW: redundant actions advance last_modified, so an
// older opposite action pushed later loses.
func TestPGRedundantActionsLWW(t *testing.T) {
	e := openPG(t)
	u := e.user("frank")
	s1, p1, url := e.id("s1"), e.id("p1"), e.id("https://f/1")

	e.push(u, like(s1, url, 1), createPlaylist(p1, "Gym", 1))
	e.push(u, like(s1, url, 5))
	e.push(u, act(model.SongUnliked, s1, "", "", 3))
	if lib := e.library(u); len(lib.LikedSongs) != 1 {
		t.Fatalf("late unlike beat a newer like: %+v", lib.LikedSongs)
	}

	e.push(u, addToPlaylist(s1, p1, 0, 6))
	e.push(u, addToPlaylist(s1, p1, 0, 9))
	e.push(u, act(model.SongRemovedFromPlaylist, s1, p1, "", 7))
	if lib := e.library(u); len(lib.PlaylistSongs) != 1 {
		t.Fatalf("late remove beat a newer add: %+v", lib.PlaylistSongs)
	}

	e.push(u, act(model.PlaylistDeleted, "", p1, "", 10))
	e.push(u, act(model.PlaylistDeleted, "", p1, "", 12))
	e.push(u, createPlaylist(p1, "Gym", 11))
	if lib := e.library(u); len(lib.Playlists) != 0 {
		t.Fatalf("late create beat a newer delete: %+v", lib.Playlists)
	}
}

// TestPGActionsCursorNoGaps: with concurrent pushers for one user, a reader
// paging GET /actions by lastFetchedActionId sees every action exactly once
// and never misses one (no id becomes visible below its cursor).
func TestPGActionsCursorNoGaps(t *testing.T) {
	e := openPG(t)
	ctx := context.Background()
	u := e.user("erin")
	const pushers, pushesEach, perPush = 4, 15, 3

	var wg sync.WaitGroup
	errs := make(chan error, pushers)
	for p := 0; p < pushers; p++ {
		wg.Add(1)
		go func(p int) {
			defer wg.Done()
			for i := 0; i < pushesEach; i++ {
				batch := make([]model.UserActionDTO, perPush)
				for j := range batch {
					// Shared urls across pushers to create write contention.
					batch[j] = like(e.id(fmt.Sprintf("s%d-%d-%d", p, i, j)),
						e.id(fmt.Sprintf("https://e/%d", (i+j)%5)), int64(1+i*perPush+j))
				}
				if err := e.svc.PushActions(ctx, u, model.PushActionsRequest{Actions: batch}); err != nil {
					errs <- err
					return
				}
			}
		}(p)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()

	seen := map[int64]int{}
	var cursor int64
	poll := func() {
		for {
			page, err := e.svc.FetchActions(ctx, u, cursor, 5)
			if err != nil {
				t.Fatalf("fetch: %v", err)
			}
			for _, a := range page.Actions {
				if a.LocalID <= cursor {
					t.Fatalf("id %d returned at or below cursor %d", a.LocalID, cursor)
				}
				seen[a.LocalID]++
				cursor = a.LocalID
			}
			if !*page.HasMore {
				return
			}
		}
	}
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
			poll()
		}
	}
	close(errs)
	for err := range errs {
		t.Fatalf("push: %v", err)
	}
	poll() // drain after every push committed

	all, err := e.svc.FetchActions(ctx, u, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := pushers * pushesEach * perPush; len(all.Actions) != want || len(seen) != want {
		t.Fatalf("stored %d, reader saw %d distinct, want %d", len(all.Actions), len(seen), want)
	}
	for _, a := range all.Actions {
		if n := seen[a.LocalID]; n != 1 {
			t.Fatalf("action %d seen %d times (gap below the cursor if 0)", a.LocalID, n)
		}
	}
}
