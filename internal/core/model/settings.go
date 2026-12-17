package model

import (
	"context"

	"github.com/samber/mo"
)

type Settings struct {
	TimeZone    string      `bson:"timeZone"` // IANA name, such as "Asia/Tokyo"
	HeightCm    int         `bson:"heightCm"` // 0 if not set
	GmailDigest GmailDigest `bson:"gmailDigest"`
}

// GmailDigest is the daily Notification asking for the Gmail Digest (ADR 0009).
type GmailDigest struct {
	Enabled bool   `bson:"enabled"`
	Time    string `bson:"time"` // "HH:MM", on the hour or half hour
}

// DefaultSettings apply until the Owner first saves theirs.
var DefaultSettings = Settings{
	TimeZone:    "UTC",
	GmailDigest: GmailDigest{Enabled: false, Time: "08:00"},
}

type SettingsRepository interface {
	// Find returns utils.ErrNotFound if none were ever saved.
	Find(ctx context.Context) mo.Result[Settings]
	Save(ctx context.Context, settings Settings) mo.Result[bool]
}

type SettingsJSON struct {
	TimeZone    string                     `json:"timeZone"`
	HeightCm    mo.Option[int]             `json:"heightCm"`
	GmailDigest mo.Option[GmailDigestJSON] `json:"gmailDigest,omitzero"`
}

type GmailDigestJSON struct {
	Enabled bool   `json:"enabled"`
	Time    string `json:"time"`
}
