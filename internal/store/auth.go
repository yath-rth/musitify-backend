package store

import (
	"context"

	"musitify/internal/model"
)

// AuthRepository is the data-access contract for accounts and device sessions.
//
// Get* methods return (nil, nil) when the row does not exist.
type AuthRepository interface {
	// CreateUser inserts the user and its first device atomically.
	// Returns ErrDuplicate if the username is taken (case-insensitive).
	CreateUser(ctx context.Context, u model.User, d model.Device) error
	GetUserByID(ctx context.Context, id string) (*model.User, error)
	// GetUserByUsername matches case-insensitively.
	GetUserByUsername(ctx context.Context, username string) (*model.User, error)
	// ChangePassword updates the hash and deletes every device of the user
	// except keepDeviceID, atomically.
	ChangePassword(ctx context.Context, userID, hash string, changedAt int64, keepDeviceID string) error

	// UpsertDevice inserts the device, or replaces the token, name and
	// timestamps of an existing (user_id, device_id) row.
	UpsertDevice(ctx context.Context, d model.Device) error
	GetDeviceByTokenHash(ctx context.Context, hash []byte) (*model.Device, error)
	// TouchDevice updates last_seen_at and expires_at.
	TouchDevice(ctx context.Context, userID, deviceID string, lastSeenAt, expiresAt int64) error
	// ListDevices returns the user's devices, most recently seen first.
	ListDevices(ctx context.Context, userID string) ([]model.Device, error)
	// DeleteDevice reports whether a row was deleted.
	DeleteDevice(ctx context.Context, userID, deviceID string) (bool, error)
	// DeleteExpiredDevices removes sessions with expires_at <= now.
	DeleteExpiredDevices(ctx context.Context, now int64) (int64, error)
}
