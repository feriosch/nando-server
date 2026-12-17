package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

type SentNotificationsRepository interface {
	// Claim is Ok(false) if the ID was already claimed, so each is sent only once.
	Claim(ctx context.Context, id string, now, expiresAt time.Time) mo.Result[bool]
}
