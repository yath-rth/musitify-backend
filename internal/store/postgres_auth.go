package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"musitify/internal/model"
)

const userCols = `id, username, password_hash, created_at, password_changed_at`

func scanUser(row pgx.Row, u *model.User) error {
	return row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.CreatedAt, &u.PasswordChangedAt)
}

const deviceCols = `user_id, device_id, name, token_hash, created_at, last_seen_at, expires_at`

func scanDevice(row pgx.Row, d *model.Device) error {
	return row.Scan(&d.UserID, &d.DeviceID, &d.Name, &d.TokenHash, &d.CreatedAt, &d.LastSeenAt, &d.ExpiresAt)
}

func (p *Postgres) CreateUser(ctx context.Context, u model.User, d model.Device) error {
	return pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`INSERT INTO users (`+userCols+`) VALUES ($1, $2, $3, $4, $5)`,
			u.ID, u.Username, u.PasswordHash, u.CreatedAt, u.PasswordChangedAt); err != nil {
			return wrap("create user", err)
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO devices (`+deviceCols+`) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			d.UserID, d.DeviceID, d.Name, d.TokenHash, d.CreatedAt, d.LastSeenAt, d.ExpiresAt)
		return wrap("create device", err)
	})
}

func (p *Postgres) GetUserByID(ctx context.Context, id string) (*model.User, error) {
	return getOne(ctx, p.db, "get user", scanUser, `SELECT `+userCols+` FROM users WHERE id = $1`, id)
}

func (p *Postgres) GetUserByUsername(ctx context.Context, username string) (*model.User, error) {
	return getOne(ctx, p.db, "get user by name", scanUser,
		`SELECT `+userCols+` FROM users WHERE lower(username) = lower($1)`, username)
}

func (p *Postgres) ChangePassword(ctx context.Context, userID, hash string, changedAt int64, keepDeviceID string) error {
	return pgx.BeginFunc(ctx, p.db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE users SET password_hash = $2, password_changed_at = $3 WHERE id = $1`,
			userID, hash, changedAt); err != nil {
			return wrap("change password", err)
		}
		_, err := tx.Exec(ctx,
			`DELETE FROM devices WHERE user_id = $1 AND device_id <> $2`, userID, keepDeviceID)
		return wrap("revoke other devices", err)
	})
}

func (p *Postgres) UpsertDevice(ctx context.Context, d model.Device) error {
	return p.exec(ctx, "upsert device", `
		INSERT INTO devices (`+deviceCols+`) VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (user_id, device_id) DO UPDATE SET
			name         = EXCLUDED.name,
			token_hash   = EXCLUDED.token_hash,
			created_at   = EXCLUDED.created_at,
			last_seen_at = EXCLUDED.last_seen_at,
			expires_at   = EXCLUDED.expires_at`,
		d.UserID, d.DeviceID, d.Name, d.TokenHash, d.CreatedAt, d.LastSeenAt, d.ExpiresAt)
}

func (p *Postgres) GetDeviceByTokenHash(ctx context.Context, hash []byte) (*model.Device, error) {
	return getOne(ctx, p.db, "get device", scanDevice,
		`SELECT `+deviceCols+` FROM devices WHERE token_hash = $1`, hash)
}

func (p *Postgres) TouchDevice(ctx context.Context, userID, deviceID string, lastSeenAt, expiresAt int64) error {
	return p.exec(ctx, "touch device",
		`UPDATE devices SET last_seen_at = $3, expires_at = $4 WHERE user_id = $1 AND device_id = $2`,
		userID, deviceID, lastSeenAt, expiresAt)
}

func (p *Postgres) ListDevices(ctx context.Context, userID string) ([]model.Device, error) {
	return list(ctx, p.db, "list devices", scanDevice,
		`SELECT `+deviceCols+` FROM devices WHERE user_id = $1 ORDER BY last_seen_at DESC`, userID)
}

func (p *Postgres) DeleteDevice(ctx context.Context, userID, deviceID string) (bool, error) {
	tag, err := p.db.Exec(ctx, `DELETE FROM devices WHERE user_id = $1 AND device_id = $2`, userID, deviceID)
	if err != nil {
		return false, wrap("delete device", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (p *Postgres) DeleteExpiredDevices(ctx context.Context, now int64) (int64, error) {
	tag, err := p.db.Exec(ctx, `DELETE FROM devices WHERE expires_at <= $1`, now)
	if err != nil {
		return 0, wrap("delete expired devices", err)
	}
	return tag.RowsAffected(), nil
}
