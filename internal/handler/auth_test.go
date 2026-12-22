package handler

import (
	"bytes"
	"context"
	"encoding/json"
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
	"musitify/internal/store/storetest"
)

// app is the full router with a real auth.Service over an in-memory repo.
type app struct {
	t   *testing.T
	mux *http.ServeMux
	svc *fakeService
}

func newApp(t *testing.T, opts Options) *app {
	quietLog(t)
	a := &app{t: t, mux: http.NewServeMux(), svc: &fakeService{
		lib: model.LibraryResponse{LikedSongs: []model.SongDTO{}, Playlists: []model.PlaylistDTO{}, PlaylistSongs: []model.PlaylistSongDTO{}},
	}}
	authSvc := auth.New(storetest.NewAuthRepo(), auth.Options{AllowSignup: true})
	Register(a.mux, a.svc, authSvc, opts)
	return a
}

func (a *app) req(method, target, token, body string, hdr ...string) *httptest.ResponseRecorder {
	a.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, r)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, req)
	return rec
}

func (a *app) signup(user, device string) model.AuthResponse {
	a.t.Helper()
	rec := a.req("POST", "/auth/signup", "", `{"username":"`+user+`","password":"password1","device_id":"`+device+`","device_name":"My `+device+`"}`)
	if rec.Code != http.StatusCreated {
		a.t.Fatalf("signup: %d %s", rec.Code, rec.Body)
	}
	return decode[model.AuthResponse](a.t, rec)
}

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return v
}

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d (body %q)", rec.Code, status, rec.Body.String())
	}
}

func TestAuthFlow(t *testing.T) {
	a := newApp(t, Options{})
	phone := a.signup("alice", "phone")
	if phone.Token == "" || phone.TokenType != "Bearer" || phone.DeviceID != "phone" {
		t.Fatalf("signup response: %+v", phone)
	}

	// JSON field names of the auth contract.
	rec := a.req("POST", "/auth/login", "", `{"username":"alice","password":"password1","device_id":"laptop"}`)
	wantStatus(t, rec, 200)
	for _, f := range []string{`"token"`, `"token_type"`, `"expires_at"`, `"user_id"`, `"username"`, `"device_id"`} {
		if !strings.Contains(rec.Body.String(), f) {
			t.Errorf("login body missing %s: %s", f, rec.Body)
		}
	}
	laptop := decode[model.AuthResponse](t, rec)

	me := decode[model.MeResponse](t, a.req("GET", "/auth/me", laptop.Token, ""))
	if me.UserID != phone.UserID || me.Username != "alice" || me.DeviceID != "laptop" {
		t.Fatalf("me: %+v", me)
	}

	devs := decode[model.DevicesResponse](t, a.req("GET", "/auth/devices", phone.Token, ""))
	if len(devs.Devices) != 2 {
		t.Fatalf("devices: %+v", devs)
	}

	// Revoke the laptop from the phone.
	wantStatus(t, a.req("DELETE", "/auth/devices/laptop", phone.Token, ""), 204)
	wantStatus(t, a.req("GET", "/auth/me", laptop.Token, ""), 401)
	wantStatus(t, a.req("DELETE", "/auth/devices/laptop", phone.Token, ""), 404)

	// Change password, then log out.
	wantStatus(t, a.req("POST", "/auth/password", phone.Token, `{"current_password":"password1","new_password":"password2"}`), 204)
	wantStatus(t, a.req("POST", "/auth/logout", phone.Token, ""), 204)
	wantStatus(t, a.req("GET", "/auth/me", phone.Token, ""), 401)
}

func TestSyncUsesTokenIdentity(t *testing.T) {
	a := newApp(t, Options{})
	alice := a.signup("alice", "phone")

	rec := a.req("POST", "/actions", alice.Token, `{"deviceId":"spoofed","actions":[]}`)
	wantStatus(t, rec, 200)
	if a.svc.userID != alice.UserID || a.svc.pushed.DeviceID != "phone" {
		t.Fatalf("service got user %q device %q", a.svc.userID, a.svc.pushed.DeviceID)
	}

	bob := a.signup("bob", "phone")
	wantStatus(t, a.req("GET", "/sync", bob.Token, ""), 200)
	if a.svc.userID != bob.UserID {
		t.Fatalf("service got user %q, want bob", a.svc.userID)
	}
}

func TestUnauthenticated(t *testing.T) {
	a := newApp(t, Options{})
	a.signup("alice", "phone")
	routes := [][2]string{
		{"GET", "/sync"}, {"POST", "/sync/bootstrap"}, {"GET", "/actions?lastFetchedActionId=0"}, {"POST", "/actions"},
		{"GET", "/auth/me"}, {"POST", "/auth/logout"}, {"GET", "/auth/devices"},
		{"DELETE", "/auth/devices/phone"}, {"POST", "/auth/password"},
	}
	for _, tok := range []string{"", "mus_not-a-real-token"} {
		for _, r := range routes {
			a.svc.called = false
			rec := a.req(r[0], r[1], tok, `{}`)
			if rec.Code != 401 || rec.Header().Get("WWW-Authenticate") == "" || a.svc.called {
				t.Errorf("%s %s token=%q: %d called=%v", r[0], r[1], tok, rec.Code, a.svc.called)
			}
		}
	}
	// Wrong scheme.
	wantStatus(t, a.req("GET", "/sync", "", "", "Authorization", "Basic abc"), 401)
}

func TestAuthErrors(t *testing.T) {
	a := newApp(t, Options{})
	a.signup("alice", "phone")

	wantStatus(t, a.req("POST", "/auth/signup", "", `{"username":"ALICE","password":"password1","device_id":"d"}`), 409)
	wantStatus(t, a.req("POST", "/auth/signup", "", `{"username":"x","password":"password1","device_id":"d"}`), 400)
	wantStatus(t, a.req("POST", "/auth/signup", "", `{bad json`), 400)
	wantStatus(t, a.req("POST", "/auth/signup", "", `{"username":"`+strings.Repeat("a", maxAuthBody)+`"}`), 413)
	rec := a.req("POST", "/auth/login", "", `{"username":"alice","password":"wrong-pass","device_id":"d"}`)
	wantStatus(t, rec, 401)
	if got := decode[errorBody](t, rec); got.Error == "" {
		t.Error("missing error message")
	}
}

func TestLoginRateLimitHTTP(t *testing.T) {
	a := newApp(t, Options{TrustProxy: true})
	a.signup("alice", "phone")
	bad := `{"username":"alice","password":"wrong-pass","device_id":"d"}`
	var rec *httptest.ResponseRecorder
	for i := 0; i < 11; i++ {
		rec = a.req("POST", "/auth/login", "", bad, "X-Forwarded-For", "9.9.9.9")
	}
	wantStatus(t, rec, 429)
	if rec.Header().Get("Retry-After") == "" {
		t.Error("missing Retry-After")
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "10.0.0.1:5555"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 1.2.3.4")
	if got := (&handlers{}).clientIP(r); got != "10.0.0.1" {
		t.Errorf("untrusted: %s", got)
	}
	if got := (&handlers{opts: Options{TrustProxy: true}}).clientIP(r); got != "1.2.3.4" {
		t.Errorf("trusted: %s", got)
	}
}

func TestWriteErrContextCancelled(t *testing.T) {
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(prev) })

	for _, err := range []error{context.Canceled, fmt.Errorf("verify: %w", context.DeadlineExceeded)} {
		rec := httptest.NewRecorder()
		writeErr(rec, err)
		wantStatus(t, rec, http.StatusServiceUnavailable)
		if got := decode[errorBody](t, rec); got.Error != "request cancelled" {
			t.Errorf("body: %q", got.Error)
		}
	}
	if logs.Len() != 0 {
		t.Errorf("cancellation was logged: %s", logs.String())
	}
	// Unknown errors are still logged as internal.
	rec := httptest.NewRecorder()
	writeErr(rec, errors.New("boom"))
	wantStatus(t, rec, http.StatusInternalServerError)
	if !strings.Contains(logs.String(), "boom") {
		t.Error("internal error not logged")
	}
}

func TestLoginCancelledHTTP(t *testing.T) {
	a := newApp(t, Options{})
	a.signup("alice", "phone")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest("POST", "/auth/login", strings.NewReader(`{"username":"alice","password":"password1","device_id":"d"}`)).WithContext(ctx)
	rec := httptest.NewRecorder()
	a.mux.ServeHTTP(rec, req)
	wantStatus(t, rec, http.StatusServiceUnavailable)
}
