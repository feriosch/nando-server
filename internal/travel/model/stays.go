package model

import (
	"context"
	"time"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// Stay is one priced place to stay found for a Fare's dates, for a Trip that
// needs Stays (ADR 0016): one property, in one room type and rate, for one
// room for the Fare's Party.
type Stay struct {
	ID string `bson:"_id"`
	// FareID is the Fare whose dates the Stay is for; TripID and Party are
	// that Fare's.
	FareID  string     `bson:"fareId"`
	TripID  string     `bson:"tripId"`
	Party   PartyKey   `bson:"party"`
	CheckID string     `bson:"checkId"`
	FoundAt time.Time  `bson:"foundAt"`
	Source  StaySource `bson:"source"`
	// PropertyID is the property's ID at Source, to price it again.
	PropertyID   string `bson:"propertyId"`
	PropertyName string `bson:"propertyName"`
	Area         string `bson:"area"`
	// Stars are 0 to 5; Score is a review score out of 10.
	Stars             float64 `bson:"stars"`
	Score             float64 `bson:"score"`
	Reviews           int     `bson:"reviews"`
	RoomType          string  `bson:"roomType"`
	BreakfastIncluded bool    `bson:"breakfastIncluded"`
	// FreeCancellationUntil is nil when the rate can't be cancelled for
	// free.
	FreeCancellationUntil *time.Time `bson:"freeCancellationUntil"`
	// Extras are the nice-to-haves it has, such as a sea view.
	Extras   []string      `bson:"extras"`
	CheckIn  coremodel.Day `bson:"checkIn"`
	CheckOut coremodel.Day `bson:"checkOut"`
	Nights   int           `bson:"nights"`
	// Currency is always JPY.
	Currency string `bson:"currency"`
	// SourceTotal is the price for the stay as Source shows it, and
	// SourceIncludes whether it includes taxes.
	SourceTotal    int            `bson:"sourceTotal"`
	SourceIncludes SourceIncludes `bson:"sourceIncludes"`
	// EstimatedTotal is the full cost, with Taxes and ResortFee its parts the
	// Travel Assistant estimated, each nil when not.
	EstimatedTotal int    `bson:"estimatedTotal"`
	Taxes          *int   `bson:"taxes"`
	ResortFee      *int   `bson:"resortFee"`
	BookingURL     string `bson:"bookingUrl"`
}

// Estimated reports whether the Stay's full total is more than its source's
// price: something was added to it.
func (s Stay) Estimated() bool { return s.EstimatedTotal > s.SourceTotal }

// StaySource is where a Stay was found.
type StaySource string

// The sources of Stays (ADR 0016).
const (
	StayFromSlickTrip StaySource = "slicktrip"
	StayFromBooking   StaySource = "booking"
	StayFromExpedia   StaySource = "expedia"
	StayFromOther     StaySource = "other"
)

// StaySources are every source of Stays.
var StaySources = []StaySource{StayFromSlickTrip, StayFromBooking, StayFromExpedia, StayFromOther}

// SourceIncludes is whether a source's price includes taxes.
type SourceIncludes string

// What a source's price may include.
const (
	IncludesTaxes   SourceIncludes = "yes"
	ExcludesTaxes   SourceIncludes = "no"
	UnclearIncludes SourceIncludes = "unclear"
)

// StaysRepository reads and writes the stays collection.
type StaysRepository interface {
	// Insert stores a new Stay, giving it an ID, and returns that ID.
	Insert(ctx context.Context, stay Stay) (string, error)
	// ListFare returns the Stays for the Fare with id.
	ListFare(ctx context.Context, fareID string) ([]Stay, error)
	// ListTrip returns the Stays of a Trip's Party.
	ListTrip(ctx context.Context, tripID string, party PartyKey) ([]Stay, error)
	// DeleteTrip deletes every Stay of the Trip with id.
	DeleteTrip(ctx context.Context, tripID string) error
}

// StayJSON is a Stay as the Tools answer it, with its Trip Total, and,
// without the fields Nando sets (id, tripId, party, checkId, foundAt, nights,
// currency, estimated, tripTotal), as travel_record_stays is sent it.
type StayJSON struct {
	ID                    string   `json:"id"`
	FareID                string   `json:"fareId"`
	TripID                string   `json:"tripId"`
	Party                 string   `json:"party"`
	CheckID               string   `json:"checkId"`
	FoundAt               string   `json:"foundAt"`
	Source                string   `json:"source"`
	PropertyID            string   `json:"propertyId"`
	PropertyName          string   `json:"propertyName"`
	Area                  string   `json:"area"`
	Stars                 float64  `json:"stars"`
	Score                 float64  `json:"score"`
	Reviews               int      `json:"reviews"`
	RoomType              string   `json:"roomType"`
	BreakfastIncluded     bool     `json:"breakfastIncluded"`
	FreeCancellationUntil *string  `json:"freeCancellationUntil"`
	Extras                []string `json:"extras"`
	CheckIn               string   `json:"checkIn"`
	CheckOut              string   `json:"checkOut"`
	Nights                int      `json:"nights"`
	Currency              string   `json:"currency"`
	SourceTotal           int      `json:"sourceTotal"`
	SourceIncludes        string   `json:"sourceIncludes"`
	EstimatedTotal        int      `json:"estimatedTotal"`
	Taxes                 *int     `json:"taxes"`
	ResortFee             *int     `json:"resortFee"`
	Estimated             bool     `json:"estimated"`
	BookingURL            string   `json:"bookingUrl"`
	// TripTotal is the Fare's total plus EstimatedTotal.
	TripTotal int `json:"tripTotal"`
}

// TripTotalJSON is a Trip Total: a Fare and a Stay for its dates, and what
// they cost together.
type TripTotalJSON struct {
	Total int      `json:"total"`
	Fare  FareJSON `json:"fare"`
	Stay  StayJSON `json:"stay"`
}
