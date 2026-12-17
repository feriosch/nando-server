package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// Session is one signed-in browser or Home Screen app.
type Session struct {
	ID        string    `bson:"_id"`
	TokenHash []byte    `bson:"tokenHash"`
	UserAgent string    `bson:"userAgent"`
	CreatedAt time.Time `bson:"createdAt"`
	RenewedAt time.Time `bson:"renewedAt"` // when ExpiresAt was last pushed back
	ExpiresAt time.Time `bson:"expiresAt"`
}

type SessionsRepository interface {
	Insert(ctx context.Context, session Session) mo.Result[bool]
	Find(ctx context.Context, tokenHash []byte, now time.Time) mo.Result[Session]
	// List is oldest first, without expired ones.
	List(ctx context.Context, now time.Time) mo.Result[[]Session]
	Renew(ctx context.Context, id string, renewedAt, expiresAt time.Time) mo.Result[bool]
	Delete(ctx context.Context, id string) mo.Result[bool]
}

type SessionJSON struct {
	ID        string    `json:"id"`
	UserAgent string    `json:"userAgent"`
	CreatedAt time.Time `json:"createdAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Current   bool      `json:"current"` // the Session asking
}
