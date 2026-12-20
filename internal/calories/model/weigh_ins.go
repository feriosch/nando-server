package model

import (
	"context"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// WeighIn is the Owner's weight for one week, Monday to Sunday (ADR 0012).
type WeighIn struct {
	Week coremodel.Day `bson:"_id"` // the week's Monday
	Kg   float64       `bson:"kg"`  // to 1 decimal
}

// WeighInsRepository takes a week as its Monday.
type WeighInsRepository interface {
	// Save replaces any for the same week.
	Save(ctx context.Context, weighIn WeighIn) mo.Result[bool]
	Find(ctx context.Context, week coremodel.Day) mo.Result[WeighIn]
	FindLatest(ctx context.Context) mo.Result[WeighIn]
	// List is newest first.
	List(ctx context.Context) mo.Result[[]WeighIn]
	// Delete succeeds even if the week has none.
	Delete(ctx context.Context, week coremodel.Day) mo.Result[bool]
}

type WeighInJSON struct {
	Week coremodel.Day `json:"week"`
	Kg   float64       `json:"kg"`
}

// WeightCardJSON is the Weight Home Card.
type WeightCardJSON struct {
	Latest mo.Option[WeighInJSON] `json:"latest"`
	BMI    mo.Option[float64]     `json:"bmi"`    // null until the Owner's height is set in Core
	Change mo.Option[float64]     `json:"change"` // null if the week before has no Weigh-in
}

// WeighInsJSON is what the Weigh-in Tools answer.
type WeighInsJSON struct {
	WeighIns []WeighInJSON `json:"weighIns"`
	WeightCardJSON
}
