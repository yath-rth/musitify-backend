package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"

	"golang.org/x/crypto/argon2"
)

// argon2id parameters (OWASP minimum recommendation: 19 MiB, t=2, p=1).
// Kept modest so a small EC2 instance can absorb login bursts.
const (
	argonMemory  uint32 = 19 * 1024 // KiB
	argonTime    uint32 = 2
	argonThreads uint8  = 1
	argonKeyLen  uint32 = 32
	argonSaltLen        = 16
)

// Bounds accepted when verifying a stored hash. They guard against corrupt or
// hostile hashes (argon2 panics on p=0; huge m/t would exhaust memory/CPU).
const (
	maxArgonMemory  = 1 << 20 // KiB (1 GiB)
	maxArgonTime    = 10
	maxArgonThreads = 255
	minArgonKeyLen  = 16
	maxArgonKeyLen  = 128
	minArgonSaltLen = 8
)

// hashSlots caps concurrent password hashing (each one allocates argonMemory).
var hashSlots = make(chan struct{}, 4)

// withHashSlot runs fn once a hashing slot is free. It gives up with
// ctx.Err() if ctx is done before a slot becomes available.
func withHashSlot[T any](ctx context.Context, fn func() T) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	select {
	case hashSlots <- struct{}{}:
	case <-ctx.Done():
		return zero, ctx.Err()
	}
	defer func() { <-hashSlots }()
	return fn(), nil
}

// HashPassword returns an argon2id hash in PHC string format:
// $argon2id$v=19$m=19456,t=2,p=1$<salt>$<hash>
// It returns ctx.Err() if ctx is cancelled while waiting for a hashing slot.
func HashPassword(ctx context.Context, password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := withHashSlot(ctx, func() []byte {
		return argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	})
	if err != nil {
		return "", err
	}
	return encodeHash(salt, key), nil
}

func encodeHash(salt, key []byte) string {
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

var errBadHash = errors.New("malformed password hash")

// VerifyPassword reports whether password matches the PHC-encoded hash.
// Parameters are read from the hash (and bounds-checked), so old hashes keep
// working if the defaults above change. It returns ctx.Err() if ctx is
// cancelled while waiting for a hashing slot.
func VerifyPassword(ctx context.Context, password, encoded string) (bool, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" {
		return false, errBadHash
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false, errBadHash
	}
	var m, t, p uint32
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false, errBadHash
	}
	if t < 1 || t > maxArgonTime || p < 1 || p > maxArgonThreads ||
		uint64(m) < 8*uint64(p) || m > maxArgonMemory {
		return false, errBadHash
	}
	b64 := base64.RawStdEncoding
	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) < minArgonSaltLen {
		return false, errBadHash
	}
	want, err := b64.DecodeString(parts[5])
	if err != nil || len(want) < minArgonKeyLen || len(want) > maxArgonKeyLen {
		return false, errBadHash
	}
	got, err := withHashSlot(ctx, func() []byte {
		return argon2.IDKey([]byte(password), salt, t, m, uint8(p), uint32(len(want)))
	})
	if err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

var (
	dummyHashOnce sync.Once
	dummyHashVal  string
)

// dummyHash is verified against when a username does not exist, so a login
// for an unknown user costs the same time as one with a wrong password. It is
// computed lazily on first use (not at init) with the current parameters.
// It bypasses the hashing slots: it runs once per process, and taking a slot
// under a request context could leave it unset if that request were cancelled.
func dummyHash() string {
	dummyHashOnce.Do(func() {
		salt := make([]byte, argonSaltLen)
		if _, err := rand.Read(salt); err != nil {
			panic(err)
		}
		key := argon2.IDKey([]byte("musitify-dummy-password"), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
		dummyHashVal = encodeHash(salt, key)
	})
	return dummyHashVal
}
