package domain

import (
	"errors"
	"time"
)

const (
	ProDeviceMobile  = "mobile"
	ProDeviceDesktop = "desktop"
)

// Slot keys of store-scoped authorizations (pro_device_authorizations.slot_key).
// "" is the older account-wide slot of a category; "ios" and "android" hold
// the phone of an App Store or Google Play purchase.
const (
	// ProSlotWebDesktop — the computer (macOS or Windows) of a website purchase.
	ProSlotWebDesktop = "web"
	// ProSlotMacStorePrefix + Apple original transaction asks for a Mac App
	// Store purchase; it is stored as ProSlotMacDevicePrefix + device ID.
	ProSlotMacStorePrefix  = "macos:"
	ProSlotMacDevicePrefix = "macos-device:"
)

var (
	ErrProDeviceLimit               = errors.New("pro device limit reached")
	ErrProDeviceRevoked             = errors.New("pro device authorization revoked")
	ErrProDeviceIdentity            = errors.New("pro device identity unavailable or inconsistent")
	ErrProPlatformMismatch          = errors.New("pro store subscription is not available on this platform")
	ErrProStoreDeviceLimit          = errors.New("verified store subscription device slot already occupied")
	ErrProDeviceManagementForbidden = errors.New("pro device management requires an authorized device")
)

// ProDeviceAuthorization refers to the existing device row, never a second
// client identity. The opaque authorization ID is safe for management APIs.
// DeviceID stays server-side because existing device IDs originate on clients.
type ProDeviceAuthorization struct {
	ID                string     `json:"id"`
	UserID            string     `json:"user_id"`
	DeviceID          string     `json:"-"`
	Category          string     `json:"device_category"`
	Platform          string     `json:"platform"`
	SlotKey           string     `json:"-"`
	DisplayName       string     `json:"display_name"`
	FirstAuthorizedAt time.Time  `json:"first_authorized_at"`
	LastSeenAt        time.Time  `json:"last_seen_at"`
	RevokedAt         *time.Time `json:"revoked_at,omitempty"`
	RevokedReason     string     `json:"revoked_reason,omitempty"`
}

// ProDeviceEvent contains security metadata only, never request contents,
// tokens, hardware identifiers or the raw installation identifier.
type ProDeviceEvent struct {
	ID        string    `json:"id"`
	UserID    string    `json:"user_id"`
	DeviceID  string    `json:"-"`
	Category  string    `json:"device_category"`
	Platform  string    `json:"platform"`
	Kind      string    `json:"kind"`
	Mode      string    `json:"mode"`
	Reason    string    `json:"reason"`
	CreatedAt time.Time `json:"created_at"`
	// NotificationRequested is a durable delivery intent, set only for an
	// actual enforced denial while security notifications are enabled.
	NotificationRequested bool `json:"-"`
}
