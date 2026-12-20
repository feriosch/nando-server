package model

import (
	"context"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// Stay is one priced room for a Fare's dates and Party, for a Trip that needs Stays (ADR 0016).
type Stay struct {
	ID                    string               `bson:"_id"`
	FareID                string               `bson:"fareId"` // TripID and Party are the Fare's
	TripID                string               `bson:"tripId"`
	Party                 PartyKey             `bson:"party"`
	CheckID               string               `bson:"checkId"`
	FoundAt               time.Time            `bson:"foundAt"`
	Source                StaySource           `bson:"source"`
	PropertyID            string               `bson:"propertyId"` // at Source, to price it again
	PropertyName          string               `bson:"propertyName"`
	Area                  string               `bson:"area"`
	Stars                 float64              `bson:"stars"` // 0 to 5
	Score                 float64              `bson:"score"` // out of 10
	Reviews               int                  `bson:"reviews"`
	RoomType              string               `bson:"roomType"`
	BreakfastIncluded     bool                 `bson:"breakfastIncluded"`
	FreeCancellationUntil mo.Option[time.Time] `bson:"freeCancellationUntil"` // None if it can't be cancelled for free
	Extras                []string             `bson:"extras"`                // the nice-to-haves it has
	CheckIn               coremodel.Day        `bson:"checkIn"`
	CheckOut              coremodel.Day        `bson:"checkOut"`
	Nights                int                  `bson:"nights"`
	Currency              string               `bson:"currency"` // always JPY
	SourceTotal           int                  `bson:"sourceTotal"`
	SourceIncludes        SourceIncludes       `bson:"sourceIncludes"`
	// EstimatedTotal is the full cost; Taxes and ResortFee are the parts the Travel Assistant estimated.
	EstimatedTotal int            `bson:"estimatedTotal"`
	Taxes          mo.Option[int] `bson:"taxes"`
	ResortFee      mo.Option[int] `bson:"resortFee"`
	BookingURL     string         `bson:"bookingUrl"`
}

// Estimated is whether something was added to the source's price.
func (s Stay) Estimated() bool { return s.EstimatedTotal > s.SourceTotal }

// StaySource is where a Stay was found (ADR 0016).
type StaySource string

const (
	StayFromSlickTrip StaySource = "slicktrip"
	StayFromBooking   StaySource = "booking"
	StayFromExpedia   StaySource = "expedia"
	StayFromOther     StaySource = "other"
)

var StaySources = []StaySource{StayFromSlickTrip, StayFromBooking, StayFromExpedia, StayFromOther}

// SourceIncludes is whether a source's price includes taxes.
type SourceIncludes string

const (
	IncludesTaxes   SourceIncludes = "yes"
	ExcludesTaxes   SourceIncludes = "no"
	UnclearIncludes SourceIncludes = "unclear"
)

type StaysRepository interface {
	// Insert gives stay a new ID.
	Insert(ctx context.Context, stay Stay) mo.Result[string]
	// ListFare and ListTrip are cheapest first.
	ListFare(ctx context.Context, fareID string) mo.Result[[]Stay]
	ListTrip(ctx context.Context, tripID string, party PartyKey) mo.Result[[]Stay]
	DeleteTrip(ctx context.Context, tripID string) mo.Result[bool]
}

// StayJSON is a Stay as the Tools answer it, and as travel_record_stays is sent it, without what Nando sets.
type StayJSON struct {
	ID                    string            `json:"id"`
	FareID                string            `json:"fareId"`
	TripID                string            `json:"tripId"`
	Party                 string            `json:"party"`
	CheckID               string            `json:"checkId"`
	FoundAt               string            `json:"foundAt"`
	Source                string            `json:"source"`
	PropertyID            string            `json:"propertyId"`
	PropertyName          string            `json:"propertyName"`
	Area                  string            `json:"area"`
	Stars                 float64           `json:"stars"`
	Score                 float64           `json:"score"`
	Reviews               int               `json:"reviews"`
	RoomType              string            `json:"roomType"`
	BreakfastIncluded     bool              `json:"breakfastIncluded"`
	FreeCancellationUntil mo.Option[string] `json:"freeCancellationUntil"`
	Extras                []string          `json:"extras"`
	CheckIn               string            `json:"checkIn"`
	CheckOut              string            `json:"checkOut"`
	Nights                int               `json:"nights"`
	Currency              string            `json:"currency"`
	SourceTotal           int               `json:"sourceTotal"`
	SourceIncludes        string            `json:"sourceIncludes"`
	EstimatedTotal        int               `json:"estimatedTotal"`
	Taxes                 mo.Option[int]    `json:"taxes"`
	ResortFee             mo.Option[int]    `json:"resortFee"`
	Estimated             bool              `json:"estimated"`
	BookingURL            string            `json:"bookingUrl"`
	TripTotal             int               `json:"tripTotal"` // the Fare's total plus EstimatedTotal
}

// TripTotalJSON is a Fare and a Stay for its dates, and what they cost together.
type TripTotalJSON struct {
	Total int      `json:"total"`
	Fare  FareJSON `json:"fare"`
	Stay  StayJSON `json:"stay"`
}
