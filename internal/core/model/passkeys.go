package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

type Passkey struct {
	ID         []byte    `bson:"_id"`
	Credential []byte    `bson:"credential"` // go-webauthn's, as JSON
	CreatedAt  time.Time `bson:"createdAt"`
}

type PasskeysRepository interface {
	Insert(ctx context.Context, passkey Passkey) mo.Result[bool]
	FindByID(ctx context.Context, id []byte) mo.Result[Passkey]
	// List is oldest first.
	List(ctx context.Context) mo.Result[[]Passkey]
	// Update returns utils.ErrNotFound if the Credential isn't old anymore.
	Update(ctx context.Context, id []byte, old, credential []byte) mo.Result[bool]
	Delete(ctx context.Context, id []byte) mo.Result[bool]
}

type PasskeyJSON struct {
	ID        string    `json:"id"` // base64url
	CreatedAt time.Time `json:"createdAt"`
}
