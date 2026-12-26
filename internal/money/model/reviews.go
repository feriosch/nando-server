package model

import (
	"context"

	"github.com/samber/mo"
)

// ReviewsRepository records which months' Monthly Reviews were asked for (ADR 0014).
type ReviewsRepository interface {
	// From is the first month Reviews are asked for, set to month if it isn't yet.
	From(ctx context.Context, month string) mo.Result[string]
	// Asked is the Day month's Review was first asked for, "" if never.
	Asked(ctx context.Context, month string) mo.Result[string]
	// Record keeps the first Day it was asked for.
	Record(ctx context.Context, month, day string) mo.Result[bool]
}
