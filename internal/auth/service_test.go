package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"musitify/internal/model"
	"musitify/internal/store/storetest"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newTestService(allowSignup bool) (*Service, *storetest.AuthRepo, *clock) {
	repo := storetest.NewAuthRepo()
	c := &clock{t: time.UnixMilli(1_700_000_000_000)}
	return New(repo, Options{AllowSignup: allowSignup, Now: c.now}), repo, c
}

func creds(user, pass, device string) model.CredentialsRequest {
	return model.CredentialsRequest{Username: user, Password: pass, DeviceID: device}
}

func TestPasswordHash(t *testing.T) {
	ctx := context.Background()
	h, err := HashPassword(ctx, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$") {
		t.Fatalf("hash format: %s", h)
	}
	if ok, err := VerifyPassword(ctx, "correct horse", h); !ok || err != nil {
		t.Fatalf("verify good: %v %v", ok, err)
	}
	if ok, _ := VerifyPassword(ctx, "wrong", h); ok {
		t.Fatal("verify bad password succeeded")
	}
	if h2, _ := HashPassword(ctx, "correct horse"); h2 == h {
		t.Fatal("salt not random")
	}
	if _, err := VerifyPassword(ctx, "x", "garbage"); err == nil {
		t.Fatal("malformed hash accepted")
	}
	if ok, err := VerifyPassword(ctx, "musitify-dummy-password", dummyHash()); !ok || err != nil {
		t.Fatalf("dummy hash: %v %v", ok, err)
	}
}

func TestVerifyPasswordBadParams(t *testing.T) {
	salt := "c29tZXNhbHRzb21lc2FsdA"                     // 16 bytes
	key := "a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2V5a2U" // 32 bytes
	cases := map[string]string{
		"p=0":        "$argon2id$v=19$m=19456,t=2,p=0$" + salt + "$" + key,
		"t=0":        "$argon2id$v=19$m=19456,t=0,p=1$" + salt + "$" + key,
		"t too big":  "$argon2id$v=19$m=19456,t=11,p=1$" + salt + "$" + key,
		"m < 8p":     "$argon2id$v=19$m=15,t=2,p=2$" + salt + "$" + key,
		"m too big":  "$argon2id$v=19$m=1048577,t=2,p=1$" + salt + "$" + key,
		"p too big":  "$argon2id$v=19$m=19456,t=2,p=256$" + salt + "$" + key,
		"short salt": "$argon2id$v=19$m=19456,t=2,p=1$c2FsdA$" + key,
		"short key":  "$argon2id$v=19$m=19456,t=2,p=1$" + salt + "$a2V5",
		"bad ver":    "$argon2id$v=16$m=19456,t=2,p=1$" + salt + "$" + key,
		"argon2i":    "$argon2i$v=19$m=19456,t=2,p=1$" + salt + "$" + key,
	}
	// Control: the same pieces with sane parameters parse fine (just don't match).
	if ok, err := VerifyPassword(context.Background(), "password", "$argon2id$v=19$m=64,t=1,p=1$"+salt+"$"+key); ok || err != nil {
		t.Fatalf("control: %v %v", ok, err)
	}
	for name, h := range cases {
		ok, err := VerifyPassword(context.Background(), "password", h)
		if ok || !errors.Is(err, errBadHash) {
			t.Errorf("%s: got %v %v, want errBadHash", name, ok, err)
		}
	}
}

func TestHashSlotRespectsContext(t *testing.T) {
	// Occupy every slot so the next caller has to wait.
	for i := 0; i < cap(hashSlots); i++ {
		hashSlots <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(hashSlots); i++ {
			<-hashSlots
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := HashPassword(ctx, "password1"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("hash: want deadline exceeded, got %v", err)
	}

	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if _, err := VerifyPassword(ctx2, "password1", dummyHash()); !errors.Is(err, context.Canceled) {
		t.Fatalf("verify: want canceled, got %v", err)
	}
}

func TestLimiterSweepAndCap(t *testing.T) {
	c := &clock{t: time.UnixMilli(1_700_000_000_000)}
	l := NewLimiter(2, time.Minute)
	l.now = c.now
	l.maxKeys = 3

	for _, k := range []string{"a", "b", "c"} {
		l.Hit(k)
	}
	// Full: a new key is not tracked (fails open), existing keys still count.
	l.Hit("d")
	l.Hit("d")
	if ok, _ := l.Allow("d"); !ok || l.Len() != 3 {
		t.Fatalf("untracked key limited or table grew: ok=%v len=%d", ok, l.Len())
	}
	l.Hit("a")
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("tracked key not limited when table is full")
	}

	// After the window, the next call sweeps expired entries and frees space.
	c.advance(time.Minute)
	l.Hit("d")
	if l.Len() != 1 {
		t.Fatalf("after sweep len=%d, want 1", l.Len())
	}
	l.Hit("d")
	if ok, _ := l.Allow("d"); ok {
		t.Fatal("new key not tracked after sweep")
	}
}

func TestSignupLoginAuthenticate(t *testing.T) {
	s, _, _ := newTestService(true)
	ctx := context.Background()

	resp, err := s.Signup(ctx, creds("Alice", "password1", "phone"), "1.1.1.1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(resp.Token, tokenPrefix) || resp.UserID == "" || resp.DeviceID != "phone" || resp.TokenType != "Bearer" {
		t.Fatalf("signup resp: %+v", resp)
	}
	if _, err := s.Signup(ctx, creds("alice", "password2", "x"), "1.1.1.1"); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("case-insensitive duplicate: %v", err)
	}

	// Second device logs in to the same account (case-insensitive username).
	resp2, err := s.Login(ctx, creds("ALICE", "password1", "laptop"), "1.1.1.1")
	if err != nil || resp2.UserID != resp.UserID {
		t.Fatalf("login: %+v %v", resp2, err)
	}

	id, err := s.Authenticate(ctx, resp.Token)
	if err != nil || id != (Identity{UserID: resp.UserID, DeviceID: "phone"}) {
		t.Fatalf("auth phone: %+v %v", id, err)
	}
	id, err = s.Authenticate(ctx, resp2.Token)
	if err != nil || id.DeviceID != "laptop" {
		t.Fatalf("auth laptop: %+v %v", id, err)
	}

	for _, bad := range []string{"", "nope", tokenPrefix + "unknown", resp.Token + "x"} {
		if _, err := s.Authenticate(ctx, bad); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("token %q: %v", bad, err)
		}
	}

	if _, err := s.Login(ctx, creds("alice", "wrong-pass", "x"), "1.1.1.1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := s.Login(ctx, creds("bob", "whatever1", "x"), "1.1.1.1"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user: %v", err)
	}
}

func TestReloginSameDeviceReplacesToken(t *testing.T) {
	s, _, _ := newTestService(true)
	ctx := context.Background()
	first, _ := s.Signup(ctx, creds("alice", "password1", "phone"), "ip")
	second, err := s.Login(ctx, creds("alice", "password1", "phone"), "ip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, first.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("old token still valid after re-login")
	}
	if _, err := s.Authenticate(ctx, second.Token); err != nil {
		t.Fatal(err)
	}
}

func TestValidation(t *testing.T) {
	s, _, _ := newTestService(true)
	ctx := context.Background()
	cases := []model.CredentialsRequest{
		creds("ab", "password1", "d"),         // username too short
		creds("bad name", "password1", "d"),   // space in username
		creds("alice", "short", "d"),          // password too short
		creds("alice", "password1", ""),       // missing device
		creds("alice", "password1", "has sp"), // space in device id
		{Username: "alice", Password: "password1", DeviceID: "d", DeviceName: strings.Repeat("n", 65)},
	}
	for _, c := range cases {
		var verr *ValidationError
		if _, err := s.Signup(ctx, c, "ip"); !errors.As(err, &verr) {
			t.Errorf("%+v: got %v", c, err)
		}
	}
}

func TestSignupDisabled(t *testing.T) {
	s, _, _ := newTestService(false)
	if _, err := s.Signup(context.Background(), creds("alice", "password1", "d"), "ip"); !errors.Is(err, ErrSignupDisabled) {
		t.Fatal(err)
	}
}

func TestSlidingExpiry(t *testing.T) {
	s, _, c := newTestService(true)
	ctx := context.Background()
	resp, _ := s.Signup(ctx, creds("alice", "password1", "phone"), "ip")

	// Used every 80 days: never expires.
	for i := 0; i < 3; i++ {
		c.advance(80 * 24 * time.Hour)
		if _, err := s.Authenticate(ctx, resp.Token); err != nil {
			t.Fatalf("round %d: %v", i, err)
		}
	}
	// Idle for 91 days: expired.
	c.advance(91 * 24 * time.Hour)
	if _, err := s.Authenticate(ctx, resp.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expired token: %v", err)
	}
	if n, _ := s.CleanupExpired(ctx); n != 1 {
		t.Fatalf("cleanup removed %d", n)
	}
}

func TestDevicesAndRevoke(t *testing.T) {
	s, _, c := newTestService(true)
	ctx := context.Background()
	phone, _ := s.Signup(ctx, creds("alice", "password1", "phone"), "ip")
	c.advance(time.Minute)
	laptop, _ := s.Login(ctx, creds("alice", "password1", "laptop"), "ip")
	other, _ := s.Signup(ctx, creds("bob", "password1", "bobphone"), "ip")

	me := Identity{UserID: phone.UserID, DeviceID: "phone"}
	list, err := s.ListDevices(ctx, me)
	if err != nil || len(list.Devices) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	for _, d := range list.Devices {
		if d.Current != (d.DeviceID == "phone") {
			t.Errorf("current flag wrong: %+v", d)
		}
	}

	// Cannot revoke another user's device.
	if err := s.RevokeDevice(ctx, me, "bobphone"); !errors.Is(err, ErrDeviceNotFound) {
		t.Fatalf("cross-user revoke: %v", err)
	}
	if _, err := s.Authenticate(ctx, other.Token); err != nil {
		t.Fatal("bob's device was revoked")
	}

	if err := s.RevokeDevice(ctx, me, "laptop"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, laptop.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("revoked token still valid")
	}

	if err := s.Logout(ctx, me); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, phone.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("logged-out token still valid")
	}
}

func TestChangePassword(t *testing.T) {
	s, _, _ := newTestService(true)
	ctx := context.Background()
	phone, _ := s.Signup(ctx, creds("alice", "password1", "phone"), "ip")
	laptop, _ := s.Login(ctx, creds("alice", "password1", "laptop"), "ip")
	me := Identity{UserID: phone.UserID, DeviceID: "phone"}

	err := s.ChangePassword(ctx, me, model.ChangePasswordRequest{CurrentPassword: "nope-nope", NewPassword: "password2"}, "ip")
	if !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong current: %v", err)
	}
	err = s.ChangePassword(ctx, me, model.ChangePasswordRequest{CurrentPassword: "password1", NewPassword: "password2"}, "ip")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, phone.Token); err != nil {
		t.Fatal("current device was logged out")
	}
	if _, err := s.Authenticate(ctx, laptop.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatal("other device still logged in")
	}
	if _, err := s.Login(ctx, creds("alice", "password1", "x"), "ip"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("old password still works")
	}
	if _, err := s.Login(ctx, creds("alice", "password2", "x"), "ip"); err != nil {
		t.Fatal(err)
	}
}

func TestLoginRateLimit(t *testing.T) {
	s, _, c := newTestService(true)
	ctx := context.Background()
	s.Signup(ctx, creds("alice", "password1", "phone"), "ip0")

	// Per (username, IP): 10 failures lock that username from that IP only.
	for i := 0; i < userIPMaxFailures; i++ {
		s.Login(ctx, creds("alice", "wrong-pass", "d"), "attacker")
	}
	var rl *RateLimitError
	if _, err := s.Login(ctx, creds("alice", "password1", "d"), "attacker"); !errors.As(err, &rl) || rl.RetryAfter <= 0 {
		t.Fatalf("want rate limit, got %v", err)
	}
	// The real user on another IP is not locked out.
	if _, err := s.Login(ctx, creds("alice", "password1", "d"), "home-ip"); err != nil {
		t.Fatalf("other IP locked out: %v", err)
	}
	c.advance(failureWindow)
	if _, err := s.Login(ctx, creds("alice", "password1", "d"), "attacker"); err != nil {
		t.Fatalf("after window: %v", err)
	}

	// Per-IP: 20 failures across usernames block that IP only.
	for i := 0; i < ipMaxFailures; i++ {
		s.Login(ctx, creds("user"+string(rune('a'+i)), "wrong-pass", "d"), "attacker")
	}
	if _, err := s.Login(ctx, creds("alice", "password1", "d"), "attacker"); !errors.As(err, &rl) {
		t.Fatalf("want IP rate limit, got %v", err)
	}
	if _, err := s.Login(ctx, creds("alice", "password1", "d"), "someone-else"); err != nil {
		t.Fatalf("other IP blocked: %v", err)
	}
}

func TestLoginPerUserBackstop(t *testing.T) {
	s, _, c := newTestService(true)
	ctx := context.Background()
	s.Signup(ctx, creds("alice", "password1", "phone"), "ip0")
	// Spread the failures over many IPs so no per-(user, IP) limit is hit.
	for i := 0; i < userMaxFailures; i++ {
		s.Login(ctx, creds("alice", "wrong-pass", "d"), fmt.Sprintf("10.0.%d.%d", i/256, i%256))
	}
	var rl *RateLimitError
	if _, err := s.Login(ctx, creds("alice", "password1", "d"), "fresh-ip"); !errors.As(err, &rl) {
		t.Fatalf("want per-user backstop, got %v", err)
	}
	// Other usernames are unaffected.
	s.Signup(ctx, creds("bob", "password1", "phone"), "ip0")
	if _, err := s.Login(ctx, creds("bob", "password1", "d"), "fresh-ip"); err != nil {
		t.Fatalf("bob blocked: %v", err)
	}
	c.advance(failureWindow)
	if _, err := s.Login(ctx, creds("alice", "password1", "d"), "fresh-ip"); err != nil {
		t.Fatalf("after window: %v", err)
	}
}

func TestChangePasswordRateLimit(t *testing.T) {
	s, _, _ := newTestService(true)
	ctx := context.Background()
	phone, _ := s.Signup(ctx, creds("alice", "password1", "phone"), "ip0")
	me := Identity{UserID: phone.UserID, DeviceID: "phone"}
	bad := model.ChangePasswordRequest{CurrentPassword: "nope-nope", NewPassword: "password2"}
	for i := 0; i < userIPMaxFailures; i++ {
		s.ChangePassword(ctx, me, bad, "ip1")
	}
	good := model.ChangePasswordRequest{CurrentPassword: "password1", NewPassword: "password2"}
	var rl *RateLimitError
	if err := s.ChangePassword(ctx, me, good, "ip1"); !errors.As(err, &rl) {
		t.Fatalf("want rate limit, got %v", err)
	}
	// Login counters are separate and other IPs are unaffected.
	if _, err := s.Login(ctx, creds("alice", "password1", "d"), "ip1"); err != nil {
		t.Fatalf("login blocked by change-password failures: %v", err)
	}
	if err := s.ChangePassword(ctx, me, good, "ip2"); err != nil {
		t.Fatalf("other IP blocked: %v", err)
	}
}

func TestLimiterSuccessResetsUser(t *testing.T) {
	s, _, _ := newTestService(true)
	ctx := context.Background()
	s.Signup(ctx, creds("alice", "password1", "phone"), "ip")
	for i := 0; i < userIPMaxFailures-1; i++ {
		s.Login(ctx, creds("alice", "wrong-pass", "d"), "ip")
	}
	if _, err := s.Login(ctx, creds("alice", "password1", "d"), "ip"); err != nil {
		t.Fatal(err)
	}
	// Counter was reset, so another failure doesn't lock the account.
	s.Login(ctx, creds("alice", "wrong-pass", "d"), "ip")
	if _, err := s.Login(ctx, creds("alice", "password1", "d"), "ip"); err != nil {
		t.Fatalf("locked after reset: %v", err)
	}
}

func TestLoginConcurrentRateLimit(t *testing.T) {
	s, _, _ := newTestService(true)
	ctx := context.Background()
	if _, err := s.Signup(ctx, creds("alice", "password1", "phone"), "ip0"); err != nil {
		t.Fatal(err)
	}
	const n = 50
	errs := make(chan error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := s.Login(ctx, creds("alice", "wrong-pass", "d"), "6.6.6.6")
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	var invalid, limited int
	for err := range errs {
		var rl *RateLimitError
		switch {
		case errors.Is(err, ErrInvalidCredentials):
			invalid++
		case errors.As(err, &rl):
			limited++
		default:
			t.Errorf("unexpected error: %v", err)
		}
	}
	if invalid != userIPMaxFailures || limited != n-userIPMaxFailures {
		t.Fatalf("password checked %d times (want %d), rate-limited %d", invalid, userIPMaxFailures, limited)
	}
}

func TestLimiterReserveRefund(t *testing.T) {
	c := &clock{t: time.UnixMilli(1_700_000_000_000)}
	l := NewLimiter(2, time.Minute)
	l.now = c.now
	r1, ok1, _ := l.Reserve("k")
	_, ok2, _ := l.Reserve("k")
	_, ok3, retry := l.Reserve("k")
	if !ok1 || !ok2 || ok3 || retry <= 0 {
		t.Fatalf("reserve: %v %v %v %v", ok1, ok2, ok3, retry)
	}
	l.Refund(r1)
	if _, ok, _ := l.Reserve("k"); !ok {
		t.Fatal("refund did not free a slot")
	}
	// A refund from an earlier window doesn't touch the new window's count.
	old, _, _ := l.Reserve("j")
	c.advance(time.Minute)
	l.Reserve("j")
	l.Reserve("j")
	l.Refund(old)
	if _, ok, _ := l.Reserve("j"); ok {
		t.Fatal("stale refund freed a slot in the new window")
	}
	l.Refund(Reservation{}) // untracked: no-op
}

func TestReserveAllOrNothing(t *testing.T) {
	s, _, _ := newTestService(true)
	ctx := context.Background()
	s.Signup(ctx, creds("alice", "password1", "phone"), "ip0")
	s.Signup(ctx, creds("bob", "password1", "phone"), "ip0")
	for i := 0; i < userMaxFailures; i++ {
		s.Login(ctx, creds("alice", "wrong-pass", "d"), fmt.Sprintf("10.0.%d.%d", i/256, i%256))
	}
	// alice's backstop rejects; the per-IP attempts reserved first are refunded,
	// so hammering alice doesn't use up this IP's budget.
	for i := 0; i < 2*ipMaxFailures; i++ {
		var rl *RateLimitError
		if _, err := s.Login(ctx, creds("alice", "wrong-pass", "d"), "7.7.7.7"); !errors.As(err, &rl) {
			t.Fatalf("want rate limit, got %v", err)
		}
	}
	if _, err := s.Login(ctx, creds("bob", "password1", "d"), "7.7.7.7"); err != nil {
		t.Fatalf("IP budget used by rejected attempts: %v", err)
	}
}

func TestSuccessfulLoginsDontCount(t *testing.T) {
	s, _, _ := newTestService(true)
	ctx := context.Background()
	s.Signup(ctx, creds("alice", "password1", "phone"), "ip0")
	for i := 0; i < ipMaxFailures+userIPMaxFailures; i++ {
		if _, err := s.Login(ctx, creds("alice", "password1", "d"), "ip"); err != nil {
			t.Fatalf("login %d: %v", i, err)
		}
	}
}

func TestInvalidUsernameLogin(t *testing.T) {
	s, _, _ := newTestService(true)
	ctx := context.Background()
	phone, _ := s.Signup(ctx, creds("alice", "password1", "phone"), "ip0")
	me := Identity{UserID: phone.UserID, DeviceID: "phone"}
	// Usernames that can't exist fail like a wrong password, and (spread over
	// many IPs) never touch the per-user counters, e.g. the change-password
	// backstop keyed by user ID.
	for _, u := range []string{"id:" + phone.UserID, "uid:" + phone.UserID, "alice|ip", strings.Repeat("a", 33)} {
		for i := 0; i < userMaxFailures; i++ {
			_, err := s.Login(ctx, creds(u, "wrong-pass", "d"), fmt.Sprintf("10.1.%d.%d", i/256, i%256))
			if !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("%q: want invalid credentials, got %v", u, err)
			}
		}
	}
	if s.userLimiter.Len() != 0 || s.userIPLimiter.Len() != 0 {
		t.Fatalf("per-user tables grew: %d %d", s.userLimiter.Len(), s.userIPLimiter.Len())
	}
	good := model.ChangePasswordRequest{CurrentPassword: "password1", NewPassword: "password2"}
	if err := s.ChangePassword(ctx, me, good, "ip1"); err != nil {
		t.Fatalf("change password blocked: %v", err)
	}
	// Invalid usernames still count against the IP.
	for i := 0; i < ipMaxFailures; i++ {
		s.Login(ctx, creds("bad name", "wrong-pass", "d"), "8.8.8.8")
	}
	var rl *RateLimitError
	if _, err := s.Login(ctx, creds("alice", "password2", "d"), "8.8.8.8"); !errors.As(err, &rl) {
		t.Fatalf("want IP rate limit, got %v", err)
	}
}

func TestIPKey(t *testing.T) {
	long := strings.Repeat("x", 100)
	cases := map[string]string{
		"1.2.3.4":              "1.2.3.4",
		"::ffff:1.2.3.4":       "1.2.3.4",
		"2001:db8:1:2:3:4:5:6": "2001:db8:1:2::/64",
		"2001:db8:1:2:ffff::1": "2001:db8:1:2::/64",
		"fe80::1%eth0":         "fe80::/64",
		"not-an-ip":            "not-an-ip",
		long:                   long[:maxRawIPKey],
		"":                     "",
	}
	for in, want := range cases {
		if got := ipKey(in); got != want {
			t.Errorf("ipKey(%q) = %q, want %q", in, got, want)
		}
	}
	// Two addresses in the same /64 share a limit.
	s, _, _ := newTestService(true)
	ctx := context.Background()
	for i := 0; i < ipMaxFailures; i++ {
		s.Login(ctx, creds(fmt.Sprintf("user%d", i), "wrong-pass", "d"), fmt.Sprintf("2001:db8::%x", i+1))
	}
	var rl *RateLimitError
	if _, err := s.Login(ctx, creds("bob", "wrong-pass", "d"), "2001:db8::ffff"); !errors.As(err, &rl) {
		t.Fatalf("want /64 rate limit, got %v", err)
	}
}
