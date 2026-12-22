// Package service holds the business logic: library sync and the actions engine.
package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"musitify/internal/model"
	"musitify/internal/store"
)

// ErrInvalid marks client errors in a request (handlers answer 400). The
// error text is built from fixed strings and client input only, so it is
// safe to send to the client.
var ErrInvalid = errors.New("invalid request")

// ErrConflict marks requests that conflict with stored data, e.g. a playlist
// id owned by another account (handlers answer 409). Its text is safe to
// send to the client.
var ErrConflict = errors.New("conflict")

// errSkip marks an action that cannot be applied for client/semantic reasons
// (missing or invalid fields, unknown target, name clash, ...). The action
// stays stored and the rest of the batch continues. Any other error from
// applying an action (database/infrastructure) aborts the whole push so the
// client retries it.
var errSkip = errors.New("action skipped")

func skipf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", errSkip, fmt.Sprintf(format, args...))
}

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func conflictf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrConflict, fmt.Sprintf(format, args...))
}

// Limits for POST /actions.
const (
	MaxActionsPerPush = 1000
	MaxActionUUIDLen  = 128
	MaxPayloadBytes   = 64 << 10
	MaxFetchLimit     = 1000
)

// Length limits (bytes) for client-supplied strings, in actions and bootstrap.
const (
	MaxIDLen   = 128  // song, playlist and action ids
	MaxURLLen  = 2048 // song url
	MaxTextLen = 512  // song title/artist, playlist name
)

// checkText reports why s is not storable: invalid UTF-8, a NUL byte
// (Postgres TEXT rejects it) or longer than max bytes. Empty means OK.
func checkText(s string, max int) string {
	switch {
	case len(s) > max:
		return fmt.Sprintf("is longer than %d bytes", max)
	case !utf8.ValidString(s):
		return "is not valid UTF-8"
	case strings.IndexByte(s, 0) >= 0:
		return "contains a NUL character"
	}
	return ""
}

// checkPosition reports whether p fits the INT position column.
func checkPosition(p int) bool {
	return p >= math.MinInt32 && p <= math.MaxInt32
}

// Service is the API the HTTP handlers depend on.
type Service interface {
	// Bootstrap saves a device's whole library for userID, all-or-nothing.
	// It is idempotent. Errors wrapping ErrInvalid / ErrConflict are client
	// errors; anything else is internal.
	Bootstrap(ctx context.Context, userID string, req model.BootstrapRequest) error
	// FetchLibrary returns the user's current (non-deleted) library with
	// canonical song ids. Lists are never nil.
	FetchLibrary(ctx context.Context, userID string) (model.LibraryResponse, error)
	// PushActions validates the batch (ErrInvalid), then in one transaction
	// stores the actions not seen before and applies them in createdAt
	// order. Actions that can't be applied for client reasons (errSkip)
	// are logged and skipped; any other (database) error rolls back the
	// whole push and is returned, so the client retries it.
	PushActions(ctx context.Context, userID string, req model.PushActionsRequest) error
	// FetchActions returns actions with localId > afterID. With limit == 0
	// all of them sorted by createdAt; with limit > 0 at most limit sorted
	// by localId, and HasMore set.
	FetchActions(ctx context.Context, userID string, afterID int64, limit int) (model.ActionsResponse, error)
}

// New returns the Service backed by repo.
func New(repo store.Repository) Service {
	return &svc{repo: repo}
}

type svc struct {
	repo store.Repository
}

// newUUID returns a random (version 4) UUID string.
func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
