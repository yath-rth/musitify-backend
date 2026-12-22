package handler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"musitify/internal/auth"
	"musitify/internal/model"
	"musitify/internal/service"
)

type fakeService struct {
	err       error
	lib       model.LibraryResponse
	actions   model.ActionsResponse
	userID    string
	called    bool
	bootstrap model.BootstrapRequest
	pushed    model.PushActionsRequest
	afterID   int64
	limit     int
}

func (f *fakeService) Bootstrap(_ context.Context, userID string, req model.BootstrapRequest) error {
	f.called, f.userID, f.bootstrap = true, userID, req
	return f.err
}

func (f *fakeService) FetchLibrary(_ context.Context, userID string) (model.LibraryResponse, error) {
	f.called, f.userID = true, userID
	return f.lib, f.err
}

func (f *fakeService) PushActions(_ context.Context, userID string, req model.PushActionsRequest) error {
	f.called, f.userID, f.pushed = true, userID, req
	return f.err
}

func (f *fakeService) FetchActions(_ context.Context, userID string, afterID int64, limit int) (model.ActionsResponse, error) {
	f.called, f.userID, f.afterID, f.limit = true, userID, afterID, limit
	return f.actions, f.err
}

const (
	textCT = "text/plain; charset=utf-8"
	jsonCT = "application/json"
)

// quietLog discards log output for the duration of the test.
func quietLog(t *testing.T) {
	prev := log.Writer()
	log.SetOutput(io.Discard)
	t.Cleanup(func() { log.SetOutput(prev) })
}

// fakeProtect authenticates every request as user "u1" on device "d1".
func fakeProtect(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := auth.Identity{UserID: "u1", DeviceID: "d1"}
		next(w, r.WithContext(auth.WithIdentity(r.Context(), id)))
	})
}

func serve(t *testing.T, protect func(http.HandlerFunc) http.Handler, svc service.Service, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	quietLog(t)
	mux := http.NewServeMux()
	registerLibrary(mux, protect, svc)
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	rec := httptest.NewRecorder()
	Logging(mux).ServeHTTP(rec, httptest.NewRequest(method, target, r))
	return rec
}

func do(t *testing.T, svc service.Service, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	return serve(t, fakeProtect, svc, method, target, body)
}

// check asserts status, content type and (unless body is "") the exact body.
func check(t *testing.T, rec *httptest.ResponseRecorder, status int, ctype, body string) {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d (body %q)", rec.Code, status, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != ctype {
		t.Errorf("Content-Type = %q, want %q", got, ctype)
	}
	if body != "" && rec.Body.String() != body {
		t.Errorf("body = %q, want %q", rec.Body.String(), body)
	}
}

func ptr[T any](v T) *T { return &v }

func TestBootstrap(t *testing.T) {
	f := &fakeService{}
	rec := do(t, f, "POST", "/sync/bootstrap", `{"device_id":"spoofed","songs":[{"id":"s1","title":"T","artist":"A","url":"u","downloaded_at":5}],"playlists":[{"id":"p1","name":"Gym","created_on":7}],"playlist_songs":[{"playlist_id":"p1","song_id":"s1","position":2,"added_on":9}]}`)
	check(t, rec, 200, textCT, "Sync BootStrap Success")
	if f.userID != "u1" || f.bootstrap.DeviceID != "d1" ||
		*f.bootstrap.Songs[0].DownloadedAt != 5 || f.bootstrap.Playlists[0].CreatedOn != 7 ||
		f.bootstrap.PlaylistSongs[0].Position != 2 || f.bootstrap.PlaylistSongs[0].AddedOn != 9 {
		t.Errorf("decoded request = %+v (user %q)", f.bootstrap, f.userID)
	}

	check(t, do(t, &fakeService{}, "POST", "/sync/bootstrap", `{bad`), 400, textCT, "")
	check(t, do(t, &fakeService{}, "POST", "/sync/bootstrap", ""), 400, textCT, "")
	rec = do(t, &fakeService{err: errors.New(`ERROR: duplicate key value violates unique constraint "songs_url_key"`)}, "POST", "/sync/bootstrap", `{}`)
	check(t, rec, 500, textCT, "Error while saving library")

	inv := fmt.Errorf("%w: songs[0]: id and url are required", service.ErrInvalid)
	check(t, do(t, &fakeService{err: inv}, "POST", "/sync/bootstrap", `{}`), 400, textCT, inv.Error())
	conf := fmt.Errorf("%w: playlist p1 belongs to another account", service.ErrConflict)
	check(t, do(t, &fakeService{err: conf}, "POST", "/sync/bootstrap", `{}`), 409, textCT, conf.Error())
}

func TestBodyTooLarge(t *testing.T) {
	big := `{"device_id":"` + strings.Repeat("x", maxLibraryBody) + `"}`
	for _, path := range []string{"/sync/bootstrap", "/actions"} {
		f := &fakeService{}
		check(t, do(t, f, "POST", path, big), 413, textCT, "request body too large")
		if f.called {
			t.Errorf("%s: service called on oversized body", path)
		}
	}
}

func TestFetchLibrary(t *testing.T) {
	f := &fakeService{lib: model.LibraryResponse{
		LikedSongs:    []model.SongDTO{{ID: "s1", Title: "T", Artist: "A", URL: "u", DownloadedAt: ptr(int64(5))}},
		Playlists:     []model.PlaylistDTO{{ID: "p1", Name: "Gym", CreatedOn: 7}},
		PlaylistSongs: []model.PlaylistSongDTO{{PlaylistID: "p1", SongID: "s1", Position: 0, AddedOn: 9}},
	}}
	check(t, do(t, f, "GET", "/sync", ""), 200, jsonCT,
		`{"likedSongs":[{"id":"s1","title":"T","artist":"A","url":"u","downloaded_at":5}],`+
			`"playlists":[{"id":"p1","name":"Gym","created_on":7}],`+
			`"playlist_songs":[{"playlist_id":"p1","song_id":"s1","position":0,"added_on":9}]}`)
	if f.userID != "u1" {
		t.Errorf("user = %q, want u1", f.userID)
	}

	empty := &fakeService{lib: model.LibraryResponse{
		LikedSongs: []model.SongDTO{}, Playlists: []model.PlaylistDTO{}, PlaylistSongs: []model.PlaylistSongDTO{},
	}}
	check(t, do(t, empty, "GET", "/sync", ""), 200, jsonCT, `{"likedSongs":[],"playlists":[],"playlist_songs":[]}`)

	check(t, do(t, &fakeService{err: errors.New("db down")}, "GET", "/sync", ""),
		500, textCT, "Error while fetching library")
}

func TestPushActions(t *testing.T) {
	f := &fakeService{}
	rec := do(t, f, "POST", "/actions", `{"deviceId":"spoofed","actions":[{"localId":99,"actionUuid":"a1","type":"PLAYLIST_CREATED","songUuid":null,"playlistUuid":"p1","payload":"{\"name\":\"Gym\"}","createdAt":5}]}`)
	check(t, rec, 200, textCT, "Saved successfully")
	a := f.pushed.Actions[0]
	if f.userID != "u1" || f.pushed.DeviceID != "d1" || a.ActionUUID != "a1" || a.Type != model.PlaylistCreated ||
		a.SongUUID != nil || *a.PlaylistUUID != "p1" || *a.Payload != `{"name":"Gym"}` || a.CreatedAt != 5 {
		t.Errorf("decoded request = %+v (user %q)", f.pushed, f.userID)
	}

	check(t, do(t, &fakeService{}, "POST", "/actions", `not json`), 400, textCT, "")
	bad := &fakeService{}
	check(t, do(t, bad, "POST", "/actions", `{"deviceId":"d","actions":[{"type":"NOPE"}]}`), 400, textCT, "")
	if bad.called {
		t.Error("service called with unknown action type")
	}

	err := fmt.Errorf("%w: actions[0]: createdAt must be positive", service.ErrInvalid)
	check(t, do(t, &fakeService{err: err}, "POST", "/actions", `{"deviceId":"d","actions":[]}`),
		400, textCT, err.Error())

	rec = do(t, &fakeService{err: errors.New("boom")}, "POST", "/actions", `{"deviceId":"d","actions":[]}`)
	check(t, rec, 500, textCT, "")
	if strings.Contains(rec.Body.String(), "boom") {
		t.Errorf("internal error leaked: %q", rec.Body.String())
	}
}

// TestPoisonStringsRejected runs the real service's validation (it rejects
// before touching the repository): NUL bytes and over-long fields are a 400.
func TestPoisonStringsRejected(t *testing.T) {
	svc := service.New(nil)
	long := strings.Repeat("x", service.MaxURLLen+1)
	for _, tc := range []struct{ path, body string }{
		{"/actions", `{"actions":[{"actionUuid":"a\u0000","type":"SONG_UNLIKED","songUuid":"s","createdAt":1}]}`},
		{"/actions", `{"actions":[{"actionUuid":"a","type":"SONG_UNLIKED","songUuid":"s\u0000","createdAt":1}]}`},
		{"/actions", `{"actions":[{"actionUuid":"a","type":"PLAYLIST_DELETED","playlistUuid":"` + long + `","createdAt":1}]}`},
		{"/sync/bootstrap", `{"songs":[{"id":"s1","title":"T\u0000","artist":"A","url":"u"}]}`},
		{"/sync/bootstrap", `{"songs":[{"id":"s1","title":"T","artist":"A","url":"` + long + `"}]}`},
		{"/sync/bootstrap", `{"playlists":[{"id":"p\u0000","name":"Gym"}]}`},
	} {
		rec := do(t, svc, "POST", tc.path, tc.body)
		check(t, rec, 400, textCT, "")
		if strings.Contains(rec.Body.String(), "\x00") {
			t.Errorf("%s: NUL echoed in body", tc.path)
		}
	}
}

func TestFetchActions(t *testing.T) {
	f := &fakeService{actions: model.ActionsResponse{Actions: []model.UserActionDTO{{
		LocalID: 42, ActionUUID: "a1", Type: model.SongLiked, SongUUID: ptr("s1"), Payload: ptr(`{"url":"u"}`), CreatedAt: 5,
	}}}}
	check(t, do(t, f, "GET", "/actions?lastFetchedActionId=7", ""), 200, jsonCT,
		`{"actions":[{"localId":42,"actionUuid":"a1","type":"SONG_LIKED","songUuid":"s1","playlistUuid":null,"payload":"{\"url\":\"u\"}","createdAt":5}]}`)
	if f.afterID != 7 || f.userID != "u1" {
		t.Errorf("afterID = %d, user = %q", f.afterID, f.userID)
	}

	if f.limit != 0 {
		t.Errorf("limit = %d, want 0", f.limit)
	}

	empty := &fakeService{actions: model.ActionsResponse{Actions: []model.UserActionDTO{}}}
	check(t, do(t, empty, "GET", "/actions?lastFetchedActionId=0", ""), 200, jsonCT, `{"actions":[]}`)

	paged := &fakeService{actions: model.ActionsResponse{Actions: []model.UserActionDTO{}, HasMore: ptr(true)}}
	check(t, do(t, paged, "GET", "/actions?lastFetchedActionId=3&limit=1000", ""), 200, jsonCT, `{"actions":[],"hasMore":true}`)
	if paged.limit != 1000 || paged.afterID != 3 {
		t.Errorf("limit = %d, afterID = %d", paged.limit, paged.afterID)
	}
	paged = &fakeService{actions: model.ActionsResponse{Actions: []model.UserActionDTO{}, HasMore: ptr(false)}}
	check(t, do(t, paged, "GET", "/actions?lastFetchedActionId=3&limit=1", ""), 200, jsonCT, `{"actions":[],"hasMore":false}`)

	for _, q := range []string{"", "?lastFetchedActionId=", "?lastFetchedActionId=abc", "?lastFetchedActionId=1.5", "?lastFetchedActionId=-1",
		"?lastFetchedActionId=0&limit=", "?lastFetchedActionId=0&limit=0", "?lastFetchedActionId=0&limit=1001", "?lastFetchedActionId=0&limit=x", "?lastFetchedActionId=0&limit=-1"} {
		f := &fakeService{}
		check(t, do(t, f, "GET", "/actions"+q, ""), 400, textCT, "")
		if f.called {
			t.Errorf("%q: service called", q)
		}
	}

	check(t, do(t, &fakeService{err: errors.New("boom")}, "GET", "/actions?lastFetchedActionId=1", ""),
		500, textCT, "Error while fetching actions")
}

func TestMethodNotAllowed(t *testing.T) {
	if rec := do(t, &fakeService{}, "DELETE", "/sync", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, want 405", rec.Code)
	}
}

func TestLibraryRoutesProtected(t *testing.T) {
	deny := func(http.HandlerFunc) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
		})
	}
	routes := []struct{ method, target, body string }{
		{"POST", "/sync/bootstrap", `{}`},
		{"GET", "/sync", ""},
		{"POST", "/actions", `{"actions":[]}`},
		{"GET", "/actions?lastFetchedActionId=0", ""},
	}
	for _, rt := range routes {
		f := &fakeService{}
		rec := serve(t, deny, f, rt.method, rt.target, rt.body)
		if rec.Code != http.StatusUnauthorized || f.called {
			t.Errorf("%s %s: status = %d, called = %v", rt.method, rt.target, rec.Code, f.called)
		}
	}
}

func TestLoggingRecordsStatus(t *testing.T) {
	var buf strings.Builder
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })

	h := Logging(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(418) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/x", nil))
	if !strings.Contains(buf.String(), "GET /x 418") {
		t.Errorf("log = %q", buf.String())
	}

	buf.Reset()
	h = Logging(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("hi")) }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/y", nil))
	if !strings.Contains(buf.String(), "POST /y 200") {
		t.Errorf("log = %q", buf.String())
	}
}
