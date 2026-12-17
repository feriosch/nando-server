package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// EnrollmentCode lets the Owner register one new Passkey.
type EnrollmentCode struct {
	Hash      []byte    `bson:"_id"`
	ExpiresAt time.Time `bson:"expiresAt"`
}

type EnrollmentCodesRepository interface {
	Insert(ctx context.Context, code EnrollmentCode) mo.Result[bool]
	Find(ctx context.Context, hash []byte, now time.Time) mo.Result[EnrollmentCode]
	// Use deletes an unexpired code, or returns utils.ErrNotFound if there is none.
	Use(ctx context.Context, hash []byte, now time.Time) mo.Result[bool]
}
