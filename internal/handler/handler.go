// Package handler holds the HTTP handlers (auth, sync and actions endpoints).
package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"

	"musitify/internal/auth"
	"musitify/internal/service"
)

// Options configures request handling.
type Options struct {
	// TrustProxy makes the client IP (used for rate limiting) come from the
	// last X-Forwarded-For entry. Enable only when the server is reachable
	// exclusively through a reverse proxy that sets that header.
	TrustProxy bool
}

type handlers struct {
	auth *auth.Service
	opts Options
}

// Register wires all routes onto mux.
func Register(mux *http.ServeMux, svc service.Service, authSvc *auth.Service, opts Options) {
	h := &handlers{auth: authSvc, opts: opts}
	protect := h.requireAuth

	// Public
	mux.HandleFunc("POST /auth/signup", h.signup)
	mux.HandleFunc("POST /auth/login", h.login)

	// Account management
	mux.Handle("GET /auth/me", protect(h.me))
	mux.Handle("POST /auth/logout", protect(h.logout))
	mux.Handle("GET /auth/devices", protect(h.listDevices))
	mux.Handle("DELETE /auth/devices/{deviceId}", protect(h.revokeDevice))
	mux.Handle("POST /auth/password", protect(h.changePassword))

	// Library sync (library.go); the token identifies user and device.
	registerLibrary(mux, protect, svc)
}

// requireAuth rejects requests without a valid bearer token and puts the
// caller's auth.Identity in the request context.
func (h *handlers) requireAuth(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r)
		if !ok {
			writeUnauthorized(w)
			return
		}
		id, err := h.auth.Authenticate(r.Context(), token)
		if errors.Is(err, auth.ErrUnauthenticated) {
			writeUnauthorized(w)
			return
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		next(w, r.WithContext(auth.WithIdentity(r.Context(), id)))
	})
}

func bearerToken(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

// identity returns the caller set by requireAuth. Only call it from
// protected handlers.
func identity(r *http.Request) auth.Identity {
	id, ok := auth.FromContext(r.Context())
	if !ok {
		panic("handler: identity used on an unauthenticated route")
	}
	return id
}

func (h *handlers) clientIP(r *http.Request) string {
	if h.opts.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---------------------------------------------------------------------------
// JSON helpers (auth endpoints use JSON errors: {"error": "..."})
// ---------------------------------------------------------------------------

type errorBody struct {
	Error string `json:"error"`
}

// maxAuthBody bounds auth request bodies.
const maxAuthBody = 16 << 10

// decodeJSON decodes a JSON body, answering 400/413 as JSON on failure.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBody)
	err := json.NewDecoder(r.Body).Decode(dst)
	var tooBig *http.MaxBytesError
	switch {
	case err == nil:
		return true
	case errors.As(err, &tooBig):
		writeJSON(w, http.StatusRequestEntityTooLarge, errorBody{"request body too large"})
	default:
		writeJSON(w, http.StatusBadRequest, errorBody{"invalid JSON body"})
	}
	return false
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		log.Printf("handler: encode response: %v", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

func writeUnauthorized(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Bearer realm="musitify"`)
	writeJSON(w, http.StatusUnauthorized, errorBody{auth.ErrUnauthenticated.Error()})
}

// writeErr maps auth service errors to HTTP statuses. Unknown errors become
// 500 and are logged without leaking details to the client. A cancelled or
// timed-out request context (e.g. the client went away while waiting for a
// password-hashing slot) is not a server fault: it gets a quiet 503.
func writeErr(w http.ResponseWriter, err error) {
	var verr *auth.ValidationError
	var rlerr *auth.RateLimitError
	switch {
	case errors.As(err, &verr):
		writeJSON(w, http.StatusBadRequest, errorBody{verr.Msg})
	case errors.As(err, &rlerr):
		w.Header().Set("Retry-After", strconv.Itoa(int(rlerr.RetryAfter.Seconds())+1))
		writeJSON(w, http.StatusTooManyRequests, errorBody{rlerr.Error()})
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeJSON(w, http.StatusUnauthorized, errorBody{err.Error()})
	case errors.Is(err, auth.ErrUnauthenticated):
		writeUnauthorized(w)
	case errors.Is(err, auth.ErrUsernameTaken):
		writeJSON(w, http.StatusConflict, errorBody{err.Error()})
	case errors.Is(err, auth.ErrSignupDisabled):
		writeJSON(w, http.StatusForbidden, errorBody{err.Error()})
	case errors.Is(err, auth.ErrDeviceNotFound):
		writeJSON(w, http.StatusNotFound, errorBody{err.Error()})
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeJSON(w, http.StatusServiceUnavailable, errorBody{"request cancelled"})
	default:
		log.Printf("handler: internal error: %v", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{"internal server error"})
	}
}
