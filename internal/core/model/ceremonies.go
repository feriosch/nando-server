package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// Ceremony is a Passkey prompt between its begin and finish requests.
type Ceremony struct {
	Challenge              string    `bson:"_id"`
	SessionData            []byte    `bson:"sessionData"`                      // go-webauthn's state, as JSON
	EnrollmentCodeHash     []byte    `bson:"enrollmentCodeHash,omitempty"`     // for a registration
	AuthorizationRequestID string    `bson:"authorizationRequestId,omitempty"` // for a Connector approval
	SyncKeyName            string    `bson:"syncKeyName,omitempty"`            // for a Sync Key creation
	ExpiresAt              time.Time `bson:"expiresAt"`
}

type CeremoniesRepository interface {
	Insert(ctx context.Context, ceremony Ceremony) mo.Result[bool]
	// Take deletes and returns an unexpired ceremony, so it finishes only once.
	Take(ctx context.Context, challenge string, now time.Time) mo.Result[Ceremony]
}
