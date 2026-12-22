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

// Runs only when MUSITIFY_TEST_DATABASE_URL is set.
func TestPostgresAuth(t *testing.T) {
	url := os.Getenv("MUSITIFY_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("MUSITIFY_TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	p, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err := p.Migrate(ctx); err != nil {
		t.Fatal(err)
	}

	sfx := fmt.Sprintf("%d", time.Now().UnixNano())
	u := model.User{ID: "u" + sfx, Username: "Alice" + sfx, PasswordHash: "h1", CreatedAt: 1, PasswordChangedAt: 1}
	dev := func(id string, hash string, seen int64) model.Device {
		return model.Device{UserID: u.ID, DeviceID: id, Name: id, TokenHash: []byte(hash + sfx), CreatedAt: 1, LastSeenAt: seen, ExpiresAt: 100}
	}

	if err := p.CreateUser(ctx, u, dev("phone", "t1", 1)); err != nil {
		t.Fatal(err)
	}
	dup := model.User{ID: "u2" + sfx, Username: "alice" + sfx, PasswordHash: "h"}
	if err := p.CreateUser(ctx, dup, model.Device{UserID: dup.ID, DeviceID: "x", TokenHash: []byte("tx" + sfx)}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("case-insensitive dup username: %v", err)
	}
	if got, _ := p.GetUserByID(ctx, dup.ID); got != nil {
		t.Fatal("failed signup left a user row behind")
	}

	got, err := p.GetUserByUsername(ctx, "ALICE"+sfx)
	if err != nil || got == nil || got.ID != u.ID {
		t.Fatalf("by username: %+v %v", got, err)
	}
	if got, err := p.GetUserByUsername(ctx, "nobody"+sfx); got != nil || err != nil {
		t.Fatalf("missing user: %+v %v", got, err)
	}

	if err := p.UpsertDevice(ctx, dev("laptop", "t2", 5)); err != nil {
		t.Fatal(err)
	}
	// Re-login on the same device replaces the token.
	if err := p.UpsertDevice(ctx, dev("laptop", "t3", 6)); err != nil {
		t.Fatal(err)
	}
	if d, _ := p.GetDeviceByTokenHash(ctx, []byte("t2"+sfx)); d != nil {
		t.Fatal("old token still present")
	}
	d, err := p.GetDeviceByTokenHash(ctx, []byte("t3"+sfx))
	if err != nil || d == nil || d.DeviceID != "laptop" || d.UserID != u.ID {
		t.Fatalf("by token: %+v %v", d, err)
	}

	if err := p.TouchDevice(ctx, u.ID, "phone", 50, 500); err != nil {
		t.Fatal(err)
	}
	list, err := p.ListDevices(ctx, u.ID)
	if err != nil || len(list) != 2 || list[0].DeviceID != "phone" || list[0].ExpiresAt != 500 {
		t.Fatalf("list: %+v %v", list, err)
	}

	if err := p.ChangePassword(ctx, u.ID, "h2", 9, "phone"); err != nil {
		t.Fatal(err)
	}
	list, _ = p.ListDevices(ctx, u.ID)
	if got, _ := p.GetUserByID(ctx, u.ID); got.PasswordHash != "h2" || len(list) != 1 || list[0].DeviceID != "phone" {
		t.Fatalf("after password change: %+v %+v", got, list)
	}

	if ok, err := p.DeleteDevice(ctx, u.ID, "phone"); !ok || err != nil {
		t.Fatalf("delete: %v %v", ok, err)
	}
	if ok, _ := p.DeleteDevice(ctx, u.ID, "phone"); ok {
		t.Fatal("deleted twice")
	}

	_ = p.UpsertDevice(ctx, dev("old", "t4", 1)) // ExpiresAt 100
	if n, err := p.DeleteExpiredDevices(ctx, 100); err != nil || n < 1 {
		t.Fatalf("expire: %d %v", n, err)
	}
}
