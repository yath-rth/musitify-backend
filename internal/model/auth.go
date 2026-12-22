package model

// User is a row in users. Username is unique case-insensitively.
type User struct {
	ID                string // server-generated UUID
	Username          string
	PasswordHash      string // argon2id, PHC string format
	CreatedAt         int64  // ms
	PasswordChangedAt int64  // ms
}

// Device is a row in devices: one logged-in device (session) of a user.
// (UserID, DeviceID) is the primary key; logging in again from the same
// device replaces its token.
type Device struct {
	UserID     string
	DeviceID   string // client-generated, stable per install
	Name       string // human-readable label, e.g. "Pixel 7"
	TokenHash  []byte // sha256 of the bearer token; the raw token is never stored
	CreatedAt  int64  // ms
	LastSeenAt int64  // ms
	ExpiresAt  int64  // ms; slides forward on use
}

// ---------------------------------------------------------------------------
// Auth wire DTOs (all snake_case)
// ---------------------------------------------------------------------------

// CredentialsRequest is the body of POST /auth/signup and POST /auth/login.
type CredentialsRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
}

// AuthResponse is returned by signup and login.
type AuthResponse struct {
	Token     string `json:"token"`
	TokenType string `json:"token_type"` // always "Bearer"
	ExpiresAt int64  `json:"expires_at"`
	UserID    string `json:"user_id"`
	Username  string `json:"username"`
	DeviceID  string `json:"device_id"`
}

// MeResponse is the body of GET /auth/me.
type MeResponse struct {
	UserID   string `json:"user_id"`
	Username string `json:"username"`
	DeviceID string `json:"device_id"`
}

type DeviceDTO struct {
	DeviceID   string `json:"device_id"`
	Name       string `json:"name"`
	CreatedAt  int64  `json:"created_at"`
	LastSeenAt int64  `json:"last_seen_at"`
	ExpiresAt  int64  `json:"expires_at"`
	Current    bool   `json:"current"` // true for the device making the request
}

// DevicesResponse is the body of GET /auth/devices. Devices is never nil.
type DevicesResponse struct {
	Devices []DeviceDTO `json:"devices"`
}

// ChangePasswordRequest is the body of POST /auth/password.
type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password"`
	NewPassword     string `json:"new_password"`
}
