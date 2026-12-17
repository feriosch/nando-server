package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// AuthorizationCode is exchanged once for a Connector's first tokens.
type AuthorizationCode struct {
	Hash          []byte               `bson:"_id"`
	ConnectorID   string               `bson:"connectorId"`
	ClientID      string               `bson:"clientId"`
	RedirectURI   string               `bson:"redirectUri"`
	CodeChallenge string               `bson:"codeChallenge"`    // S256 PKCE
	UsedAt        mo.Option[time.Time] `bson:"usedAt,omitempty"` // a used code is kept until it expires
	ExpiresAt     time.Time            `bson:"expiresAt"`
}

type AuthorizationCodesRepository interface {
	Insert(ctx context.Context, code AuthorizationCode) mo.Result[bool]
	// Use marks an unexpired code used, and returns it as it was before.
	Use(ctx context.Context, hash []byte, now time.Time) mo.Result[AuthorizationCode]
}
