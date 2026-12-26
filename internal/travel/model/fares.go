package model

import (
	"context"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// FareCheck is one pass in which the Travel Assistant searches for Fares and records them.
type FareCheck struct {
	ID         string               `bson:"_id"`
	Kind       FareCheckKind        `bson:"kind"`
	StartedAt  time.Time            `bson:"startedAt"`
	FinishedAt mo.Option[time.Time] `bson:"finishedAt"` // None until the run finishes it
	Sources    []string             `bson:"sources"`    // the fare sites searched
	Summary    string               `bson:"summary"`
	Errors     []string             `bson:"errors"`
}

// FareCheckKind is the Daily or Weekly one Nando asked for, or one the Owner asked for in the chat.
type FareCheckKind string

const (
	DailyCheck  FareCheckKind = "daily"
	WeeklyCheck FareCheckKind = "weekly"
	AskedCheck  FareCheckKind = "asked"
)

var FareCheckKinds = []FareCheckKind{DailyCheck, WeeklyCheck, AskedCheck}

type FareChecksRepository interface {
	// Insert gives check a new ID.
	Insert(ctx context.Context, check FareCheck) mo.Result[string]
	Find(ctx context.Context, id string) mo.Result[FareCheck]
	// Finish changes only an unfinished Fare Check, or answers Core's utils.ErrNotFound.
	Finish(ctx context.Context, id string, at time.Time, sources []string, summary string, errors []string) mo.Result[bool]
	// LastFinished is None if no Fare Check of kind has finished.
	LastFinished(ctx context.Context, kind FareCheckKind) mo.Result[mo.Option[time.Time]]
}

// Fare is one priced round trip found for a Trip and Party.
type Fare struct {
	ID              string                 `bson:"_id"`
	TripID          string                 `bson:"tripId"`
	Party           PartyKey               `bson:"party"`
	CheckID         string                 `bson:"checkId"`
	FoundAt         time.Time              `bson:"foundAt"`
	Source          FareSource             `bson:"source"`
	DepartDate      coremodel.Day          `bson:"departDate"`
	ReturnDate      coremodel.Day          `bson:"returnDate"`
	Nights          int                    `bson:"nights"`
	Outbound        Leg                    `bson:"outbound"`
	Inbound         Leg                    `bson:"inbound"`
	SeparateTickets bool                   `bson:"separateTickets"`
	Cabin           Cabin                  `bson:"cabin"`
	BagsIncluded    bool                   `bson:"bagsIncluded"` // not every source prices the checked bags
	Currency        string                 `bson:"currency"`     // always JPY
	Total           int                    `bson:"total"`
	PerPerson       int                    `bson:"perPerson"`
	BookingURL      string                 `bson:"bookingUrl"`
	LeaveNeeded     mo.Option[LeaveNeeded] `bson:"leaveNeeded"` // only for the Party with the Companion
}

type Leg struct {
	Flights         []Flight `bson:"flights"`
	Stops           int      `bson:"stops"`
	DurationMinutes int      `bson:"durationMinutes"`
}

// Flight's Departs and Arrives are local times, "YYYY-MM-DDTHH:MM".
type Flight struct {
	Carrier string `bson:"carrier"`
	Number  string `bson:"number"`
	From    string `bson:"from"`
	To      string `bson:"to"`
	Departs string `bson:"departs"`
	Arrives string `bson:"arrives"`
}

// LeaveNeeded is the Companion's days off for a Fare, and with the remote days the settings allow.
type LeaveNeeded struct {
	Days           int `bson:"days"`
	WithRemoteDays int `bson:"withRemoteDays"`
}

// FareSource is where a Fare was found (ADR 0013).
type FareSource string

const (
	FromKiwi       FareSource = "kiwi"
	FromExpedia    FareSource = "expedia"
	FromSkiplagged FareSource = "skiplagged"
	FromSlickTrip  FareSource = "slicktrip"
	FromPriceAlert FareSource = "price_alert"
	FromOther      FareSource = "other"
)

var FareSources = []FareSource{FromKiwi, FromExpedia, FromSkiplagged, FromSlickTrip, FromPriceAlert, FromOther}

type FaresRepository interface {
	// Insert gives fare a new ID.
	Insert(ctx context.Context, fare Fare) mo.Result[string]
	// List is a Trip's Party's Fares found since, cheapest per person first.
	List(ctx context.Context, tripID string, party PartyKey, since time.Time) mo.Result[[]Fare]
	Find(ctx context.Context, id string) mo.Result[Fare]
	DeleteTrip(ctx context.Context, tripID string) mo.Result[bool]
}

// FareJSON is a Fare as the Tools answer it, and as travel_record_fares is sent it, without what Nando sets.
type FareJSON struct {
	ID              string                     `json:"id"`
	TripID          string                     `json:"tripId"`
	Party           string                     `json:"party"`
	CheckID         string                     `json:"checkId"`
	FoundAt         string                     `json:"foundAt"`
	Source          string                     `json:"source"`
	DepartDate      string                     `json:"departDate"`
	ReturnDate      string                     `json:"returnDate"`
	Nights          int                        `json:"nights"`
	Outbound        LegJSON                    `json:"outbound"`
	Inbound         LegJSON                    `json:"inbound"`
	SeparateTickets bool                       `json:"separateTickets"`
	Cabin           string                     `json:"cabin"`
	BagsIncluded    bool                       `json:"bagsIncluded"`
	Currency        string                     `json:"currency"`
	Total           int                        `json:"total"`
	PerPerson       int                        `json:"perPerson"`
	BookingURL      string                     `json:"bookingUrl"`
	LeaveNeeded     mo.Option[LeaveNeededJSON] `json:"leaveNeeded"`
}

type LegJSON struct {
	Flights         []FlightJSON `json:"flights"`
	Stops           int          `json:"stops"`
	DurationMinutes int          `json:"durationMinutes"`
}

type FlightJSON struct {
	Carrier string `json:"carrier"`
	Number  string `json:"number"`
	From    string `json:"from"`
	To      string `json:"to"`
	Departs string `json:"departs"`
	Arrives string `json:"arrives"`
}

type LeaveNeededJSON struct {
	Days           int `json:"days"`
	WithRemoteDays int `json:"withRemoteDays"`
}

// FareCheckStartJSON's LastFinished is when the last of each kind finished (RFC 3339), or null.
type FareCheckStartJSON struct {
	ID           string                       `json:"id"`
	LastFinished map[string]mo.Option[string] `json:"lastFinished"`
}

type FareCheckJSON struct {
	ID         string            `json:"id"`
	Kind       string            `json:"kind"`
	StartedAt  string            `json:"startedAt"`
	FinishedAt mo.Option[string] `json:"finishedAt"`
	Sources    []string          `json:"sources"`
	Summary    string            `json:"summary"`
	Errors     []string          `json:"errors"`
}

// RecordedFaresJSON's indexes are places in the list sent.
type RecordedFaresJSON struct {
	Recorded []RecordedFareJSON `json:"recorded"`
	Refused  []RefusedFareJSON  `json:"refused"`
}

type RecordedFareJSON struct {
	Index int    `json:"index"`
	ID    string `json:"id"`
}

type RefusedFareJSON struct {
	Index  int    `json:"index"`
	Reason string `json:"reason"`
}

// FareStatsJSON keeps Fares and Trip Totals as pointers, as Core writes a Tool's answer without escaping & (info.md).
// The Trip Totals are by when their Stay was found, each null for a Trip without Stays.
type FareStatsJSON struct {
	LowestEver        *FareJSON      `json:"lowestEver"`
	BestThisWeek      *FareJSON      `json:"bestThisWeek"`
	BestLastWeek      *FareJSON      `json:"bestLastWeek"`
	ByWeek            []WeekFareJSON `json:"byWeek"`
	Top               []FareJSON     `json:"top"`
	TargetFare        mo.Option[int] `json:"targetFare"` // per person
	LowestTripTotal   *TripTotalJSON `json:"lowestTripTotal"`
	TripTotalThisWeek *TripTotalJSON `json:"tripTotalThisWeek"`
	TripTotalLastWeek *TripTotalJSON `json:"tripTotalLastWeek"`
}

// WeekFareJSON is the cheapest Fare and Trip Total departing in a week, by its Monday.
type WeekFareJSON struct {
	Week      string         `json:"week"`
	Fare      FareJSON       `json:"fare"`
	TripTotal *TripTotalJSON `json:"tripTotal"`
}
