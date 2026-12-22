// Package storetest provides in-memory store implementations for tests.
package storetest

import (
	"bytes"
	"context"
	"sort"
	"strings"
	"sync"

	"musitify/internal/model"
	"musitify/internal/store"
)

// AuthRepo is an in-memory store.AuthRepository.
type AuthRepo struct {
	mu      sync.Mutex
	users   map[string]model.User   // by ID
	devices map[string]model.Device // by userID + "\x00" + deviceID
}

var _ store.AuthRepository = (*AuthRepo)(nil)

func NewAuthRepo() *AuthRepo {
	return &AuthRepo{users: map[string]model.User{}, devices: map[string]model.Device{}}
}

func devKey(userID, deviceID string) string { return userID + "\x00" + deviceID }

func (r *AuthRepo) CreateUser(_ context.Context, u model.User, d model.Device) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range r.users {
		if strings.EqualFold(x.Username, u.Username) {
			return store.ErrDuplicate
		}
	}
	r.users[u.ID] = u
	r.devices[devKey(d.UserID, d.DeviceID)] = d
	return nil
}

func (r *AuthRepo) GetUserByID(_ context.Context, id string) (*model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if u, ok := r.users[id]; ok {
		return &u, nil
	}
	return nil, nil
}

func (r *AuthRepo) GetUserByUsername(_ context.Context, username string) (*model.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if strings.EqualFold(u.Username, username) {
			return &u, nil
		}
	}
	return nil, nil
}

func (r *AuthRepo) ChangePassword(_ context.Context, userID, hash string, changedAt int64, keep string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	u := r.users[userID]
	u.PasswordHash, u.PasswordChangedAt = hash, changedAt
	r.users[userID] = u
	for k, d := range r.devices {
		if d.UserID == userID && d.DeviceID != keep {
			delete(r.devices, k)
		}
	}
	return nil
}

func (r *AuthRepo) UpsertDevice(_ context.Context, d model.Device) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.devices[devKey(d.UserID, d.DeviceID)] = d
	return nil
}

func (r *AuthRepo) GetDeviceByTokenHash(_ context.Context, hash []byte) (*model.Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, d := range r.devices {
		if bytes.Equal(d.TokenHash, hash) {
			return &d, nil
		}
	}
	return nil, nil
}

func (r *AuthRepo) TouchDevice(_ context.Context, userID, deviceID string, lastSeen, expires int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := devKey(userID, deviceID)
	if d, ok := r.devices[k]; ok {
		d.LastSeenAt, d.ExpiresAt = lastSeen, expires
		r.devices[k] = d
	}
	return nil
}

func (r *AuthRepo) ListDevices(_ context.Context, userID string) ([]model.Device, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []model.Device{}
	for _, d := range r.devices {
		if d.UserID == userID {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeenAt > out[j].LastSeenAt })
	return out, nil
}

func (r *AuthRepo) DeleteDevice(_ context.Context, userID, deviceID string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	k := devKey(userID, deviceID)
	_, ok := r.devices[k]
	delete(r.devices, k)
	return ok, nil
}

func (r *AuthRepo) DeleteExpiredDevices(_ context.Context, now int64) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	for k, d := range r.devices {
		if d.ExpiresAt <= now {
			delete(r.devices, k)
			n++
		}
	}
	return n, nil
}
