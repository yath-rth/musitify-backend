// Package auth handles accounts, per-device sessions and login rate limiting.
//
// Each logged-in device holds one opaque bearer token. Only the SHA-256 of the
// token is stored. Sessions expire after SessionTTL of inactivity (sliding).
package auth

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"musitify/internal/model"
	"musitify/internal/store"
)

var (
	ErrInvalidCredentials = errors.New("invalid username or password")
	ErrUnauthenticated    = errors.New("missing, invalid or expired token")
	ErrUsernameTaken      = errors.New("username already taken")
	ErrSignupDisabled     = errors.New("signup is disabled")
	ErrDeviceNotFound     = errors.New("device not found")
)

// ValidationError is returned for bad request input.
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// RateLimitError is returned when too many attempts were made.
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string { return "too many attempts, try again later" }

// Identity is the authenticated caller, derived from the bearer token only.
type Identity struct {
	UserID   string
	DeviceID string
}

type Options struct {
	AllowSignup bool
	SessionTTL  time.Duration    // default 90 days
	Now         func() time.Time // default time.Now; overridable in tests
}

const (
	// touchInterval throttles last_seen/expiry writes to one per device per interval.
	touchInterval = time.Hour

	// Failed-attempt limits, all per failureWindow. The per-(user, IP) limit
	// is the one a normal brute-force attempt hits; it can't be used to lock
	// the real user out from their own IP. The much higher per-user limit is
	// a backstop against distributed guessing from many IPs.
	ipMaxFailures     = 20
	userIPMaxFailures = 10
	userMaxFailures   = 100
	failureWindow     = 15 * time.Minute
)

type Service struct {
	repo store.AuthRepository
	opts Options

	// Keys: ipKey(clientIP) for ipLimiter; "u:"+lower(username) (login) or
	// "uid:"+userID (change password) for userLimiter, and the same joined
	// with "|"+ipKey(clientIP) for userIPLimiter. See the key helpers below.
	ipLimiter     *Limiter // failed password checks + every signup, per client IP
	userIPLimiter *Limiter // failed password checks, per (username or user ID, client IP)
	userLimiter   *Limiter // failed password checks, per username or user ID (backstop)
}

func New(repo store.AuthRepository, opts Options) *Service {
	if opts.SessionTTL == 0 {
		opts.SessionTTL = 90 * 24 * time.Hour
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	s := &Service{
		repo:          repo,
		opts:          opts,
		ipLimiter:     NewLimiter(ipMaxFailures, failureWindow),
		userIPLimiter: NewLimiter(userIPMaxFailures, failureWindow),
		userLimiter:   NewLimiter(userMaxFailures, failureWindow),
	}
	s.ipLimiter.now = opts.Now
	s.userIPLimiter.now = opts.Now
	s.userLimiter.now = opts.Now
	return s
}

// ---------------------------------------------------------------------------
// Signup / login
// ---------------------------------------------------------------------------

func (s *Service) Signup(ctx context.Context, req model.CredentialsRequest, clientIP string) (model.AuthResponse, error) {
	if !s.opts.AllowSignup {
		return model.AuthResponse{}, ErrSignupDisabled
	}
	// Every signup counts against the per-IP limit, successful or not.
	if _, err := s.reserve(limitKey{s.ipLimiter, ipKey(clientIP)}); err != nil {
		return model.AuthResponse{}, err
	}

	if err := validateUsername(req.Username); err != nil {
		return model.AuthResponse{}, err
	}
	if err := validatePassword(req.Password); err != nil {
		return model.AuthResponse{}, err
	}
	name, err := validateDevice(req.DeviceID, req.DeviceName)
	if err != nil {
		return model.AuthResponse{}, err
	}

	hash, err := HashPassword(ctx, req.Password)
	if err != nil {
		return model.AuthResponse{}, err
	}
	userID, err := newUUID()
	if err != nil {
		return model.AuthResponse{}, err
	}
	now := s.nowMillis()
	user := model.User{
		ID: userID, Username: req.Username, PasswordHash: hash,
		CreatedAt: now, PasswordChangedAt: now,
	}
	token, device, err := s.newDevice(userID, req.DeviceID, name)
	if err != nil {
		return model.AuthResponse{}, err
	}
	if err := s.repo.CreateUser(ctx, user, device); err != nil {
		if errors.Is(err, store.ErrDuplicate) {
			return model.AuthResponse{}, ErrUsernameTaken
		}
		return model.AuthResponse{}, err
	}
	return authResponse(token, user, device), nil
}

// Login checks the credentials and issues a token for the device.
//
// A failed attempt is counted against the limits (atomically, before the
// password is verified, so parallel requests can't all slip past the check);
// on success the reservation is refunded and the per-(user, IP) counter reset.
func (s *Service) Login(ctx context.Context, req model.CredentialsRequest, clientIP string) (model.AuthResponse, error) {
	if req.Username == "" || req.Password == "" {
		return model.AuthResponse{}, &ValidationError{"username and password are required"}
	}
	name, err := validateDevice(req.DeviceID, req.DeviceName)
	if err != nil {
		return model.AuthResponse{}, err
	}
	ip := ipKey(clientIP)
	if validateUsername(req.Username) != nil {
		// Signup never creates such a username, so it can't exist: answer like a
		// wrong password without hashing (no enumeration leak, since the format
		// rules are public). It counts as a failure for the IP only, so junk
		// usernames neither touch nor grow the per-user tables.
		if _, err := s.reserve(limitKey{s.ipLimiter, ip}); err != nil {
			return model.AuthResponse{}, err
		}
		return model.AuthResponse{}, ErrInvalidCredentials
	}
	userKey := usernameKey(req.Username)
	res, err := s.reserveCredentialCheck(userKey, ip)
	if err != nil {
		return model.AuthResponse{}, err
	}

	user, err := s.repo.GetUserByUsername(ctx, req.Username)
	if err != nil {
		res.refund() // not a password failure (e.g. DB error)
		return model.AuthResponse{}, err
	}
	var hash string
	if user != nil {
		hash = user.PasswordHash
	} else {
		hash = dummyHash()
	}
	ok, err := VerifyPassword(ctx, req.Password, hash)
	if err != nil {
		res.refund() // e.g. request cancelled while waiting for a hash slot
		return model.AuthResponse{}, err
	}
	if user == nil || !ok {
		return model.AuthResponse{}, ErrInvalidCredentials // the reservation stays counted
	}
	s.credentialSuccess(res, userKey, ip)

	token, device, err := s.newDevice(user.ID, req.DeviceID, name)
	if err != nil {
		return model.AuthResponse{}, err
	}
	if err := s.repo.UpsertDevice(ctx, device); err != nil {
		return model.AuthResponse{}, err
	}
	return authResponse(token, *user, device), nil
}

// ---------------------------------------------------------------------------
// Token verification
// ---------------------------------------------------------------------------

// Authenticate resolves a bearer token to the calling user and device and
// slides the session expiry forward.
func (s *Service) Authenticate(ctx context.Context, token string) (Identity, error) {
	if !strings.HasPrefix(token, tokenPrefix) {
		return Identity{}, ErrUnauthenticated
	}
	d, err := s.repo.GetDeviceByTokenHash(ctx, hashToken(token))
	if err != nil {
		return Identity{}, err
	}
	now := s.opts.Now()
	if d == nil || d.ExpiresAt <= now.UnixMilli() {
		return Identity{}, ErrUnauthenticated
	}
	if now.UnixMilli()-d.LastSeenAt >= touchInterval.Milliseconds() {
		exp := now.Add(s.opts.SessionTTL).UnixMilli()
		if err := s.repo.TouchDevice(ctx, d.UserID, d.DeviceID, now.UnixMilli(), exp); err != nil {
			// Not fatal: the token is still valid, we just didn't extend it.
			log.Printf("auth: touch device: %v", err)
		}
	}
	return Identity{UserID: d.UserID, DeviceID: d.DeviceID}, nil
}

// ---------------------------------------------------------------------------
// Authenticated account operations
// ---------------------------------------------------------------------------

func (s *Service) Me(ctx context.Context, id Identity) (model.MeResponse, error) {
	u, err := s.repo.GetUserByID(ctx, id.UserID)
	if err != nil {
		return model.MeResponse{}, err
	}
	if u == nil {
		return model.MeResponse{}, ErrUnauthenticated
	}
	return model.MeResponse{UserID: u.ID, Username: u.Username, DeviceID: id.DeviceID}, nil
}

// Logout revokes the calling device's token.
func (s *Service) Logout(ctx context.Context, id Identity) error {
	_, err := s.repo.DeleteDevice(ctx, id.UserID, id.DeviceID)
	return err
}

func (s *Service) ListDevices(ctx context.Context, id Identity) (model.DevicesResponse, error) {
	devices, err := s.repo.ListDevices(ctx, id.UserID)
	if err != nil {
		return model.DevicesResponse{}, err
	}
	out := make([]model.DeviceDTO, 0, len(devices))
	for _, d := range devices {
		out = append(out, model.DeviceDTO{
			DeviceID: d.DeviceID, Name: d.Name,
			CreatedAt: d.CreatedAt, LastSeenAt: d.LastSeenAt, ExpiresAt: d.ExpiresAt,
			Current: d.DeviceID == id.DeviceID,
		})
	}
	return model.DevicesResponse{Devices: out}, nil
}

// RevokeDevice logs out one of the caller's devices (may be the caller itself).
func (s *Service) RevokeDevice(ctx context.Context, id Identity, deviceID string) error {
	ok, err := s.repo.DeleteDevice(ctx, id.UserID, deviceID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrDeviceNotFound
	}
	return nil
}

// ChangePassword verifies the current password, sets the new one and logs out
// every other device. The calling device stays logged in.
func (s *Service) ChangePassword(ctx context.Context, id Identity, req model.ChangePasswordRequest, clientIP string) error {
	if err := validatePassword(req.NewPassword); err != nil {
		return err
	}
	// Keyed by user ID, so separate from the login counters.
	userKey := userIDKey(id.UserID)
	ip := ipKey(clientIP)
	res, err := s.reserveCredentialCheck(userKey, ip)
	if err != nil {
		return err
	}
	u, err := s.repo.GetUserByID(ctx, id.UserID)
	if err != nil || u == nil {
		res.refund()
		if err == nil {
			err = ErrUnauthenticated
		}
		return err
	}
	ok, err := VerifyPassword(ctx, req.CurrentPassword, u.PasswordHash)
	if err != nil {
		res.refund()
		return err
	}
	if !ok {
		return ErrInvalidCredentials // the reservation stays counted
	}
	s.credentialSuccess(res, userKey, ip)
	hash, err := HashPassword(ctx, req.NewPassword)
	if err != nil {
		return err
	}
	// Sets password_changed_at, an audit field only: it is not used to
	// invalidate tokens (other devices are deleted instead).
	return s.repo.ChangePassword(ctx, u.ID, hash, s.nowMillis(), id.DeviceID)
}

// CleanupExpired deletes expired sessions. Safe to call periodically.
func (s *Service) CleanupExpired(ctx context.Context) (int64, error) {
	return s.repo.DeleteExpiredDevices(ctx, s.nowMillis())
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

func (s *Service) nowMillis() int64 { return s.opts.Now().UnixMilli() }

type limitKey struct {
	l   *Limiter
	key string
}

type reservation struct {
	l *Limiter
	r Reservation
}

// reservations are attempts counted up front by reserve.
type reservations []reservation

func (rs reservations) refund() {
	for _, r := range rs {
		r.l.Refund(r.r)
	}
}

// reserve counts one attempt against every key, all or nothing: if any limit
// is reached, the attempts already counted are refunded and a RateLimitError
// is returned. Each Reserve is atomic, so concurrent requests can't all pass
// the check before any of them is counted.
func (s *Service) reserve(keys ...limitKey) (reservations, error) {
	rs := make(reservations, 0, len(keys))
	for _, k := range keys {
		r, ok, retry := k.l.Reserve(k.key)
		if !ok {
			rs.refund()
			return nil, &RateLimitError{RetryAfter: retry}
		}
		rs = append(rs, reservation{k.l, r})
	}
	return rs, nil
}

// reserveCredentialCheck counts one password check against the per-IP,
// per-(user, IP) and per-user limits. Keep it if the password turns out to be
// wrong; refund it if the check didn't happen (error) or use credentialSuccess.
func (s *Service) reserveCredentialCheck(userKey, ip string) (reservations, error) {
	return s.reserve(
		limitKey{s.ipLimiter, ip},
		limitKey{s.userIPLimiter, userIPKey(userKey, ip)},
		limitKey{s.userLimiter, userKey},
	)
}

// credentialSuccess refunds a successful check's reservation and resets the
// per-(user, IP) counter. Earlier failures still count towards the per-IP and
// per-user limits.
func (s *Service) credentialSuccess(res reservations, userKey, ip string) {
	res.refund()
	s.userIPLimiter.Reset(userIPKey(userKey, ip))
}

// Limiter key spaces. Each has its own prefix so they can't collide: valid
// usernames only contain [A-Za-z0-9_.-] and user IDs are UUIDs, so neither
// contains ':' or '|'. Login only builds a username key after validateUsername,
// which also bounds key length.
func usernameKey(username string) string { return "u:" + strings.ToLower(username) }
func userIDKey(userID string) string     { return "uid:" + userID }

// userIPKey joins a user key and a normalized client IP (from ipKey). The
// user part never contains '|', so the split is unambiguous.
func userIPKey(userKey, ip string) string { return userKey + "|" + ip }

// maxRawIPKey bounds the key for a client IP that doesn't parse.
const maxRawIPKey = 64

// ipKey normalizes a client IP for rate limiting: IPv4 (including
// IPv4-mapped IPv6) as is, IPv6 reduced to its /64 prefix (one subscriber
// usually owns a whole /64, so per-address keys would be trivial to rotate),
// anything unparsable as the raw string truncated to maxRawIPKey bytes.
func ipKey(clientIP string) string {
	addr, err := netip.ParseAddr(clientIP)
	if err != nil {
		if len(clientIP) > maxRawIPKey {
			clientIP = clientIP[:maxRawIPKey]
		}
		return clientIP
	}
	addr = addr.WithZone("").Unmap()
	if addr.Is4() {
		return addr.String()
	}
	p, err := addr.Prefix(64)
	if err != nil { // unreachable for a valid IPv6 address
		return addr.String()
	}
	return p.String()
}

func (s *Service) newDevice(userID, deviceID, name string) (string, model.Device, error) {
	token, err := newToken()
	if err != nil {
		return "", model.Device{}, err
	}
	now := s.opts.Now()
	return token, model.Device{
		UserID: userID, DeviceID: deviceID, Name: name,
		TokenHash:  hashToken(token),
		CreatedAt:  now.UnixMilli(),
		LastSeenAt: now.UnixMilli(),
		ExpiresAt:  now.Add(s.opts.SessionTTL).UnixMilli(),
	}, nil
}

func authResponse(token string, u model.User, d model.Device) model.AuthResponse {
	return model.AuthResponse{
		Token: token, TokenType: "Bearer", ExpiresAt: d.ExpiresAt,
		UserID: u.ID, Username: u.Username, DeviceID: d.DeviceID,
	}
}

func validateUsername(u string) error {
	if len(u) < 3 || len(u) > 32 {
		return &ValidationError{"username must be 3-32 characters"}
	}
	for _, r := range u {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.') {
			return &ValidationError{"username may only contain letters, digits, '_', '-' and '.'"}
		}
	}
	return nil
}

func validatePassword(p string) error {
	if n := utf8.RuneCountInString(p); n < 8 {
		return &ValidationError{"password must be at least 8 characters"}
	}
	if len(p) > 256 {
		return &ValidationError{"password must be at most 256 bytes"}
	}
	return nil
}

// validateDevice checks the device ID and returns the name to store
// (defaults to the device ID).
func validateDevice(id, name string) (string, error) {
	if id == "" || len(id) > 128 {
		return "", &ValidationError{"device_id is required (max 128 characters)"}
	}
	for _, r := range id {
		if !unicode.IsPrint(r) || unicode.IsSpace(r) {
			return "", &ValidationError{"device_id must not contain spaces or control characters"}
		}
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = id
	}
	if utf8.RuneCountInString(name) > 64 {
		return "", &ValidationError{fmt.Sprintf("device_name must be at most %d characters", 64)}
	}
	return name, nil
}
