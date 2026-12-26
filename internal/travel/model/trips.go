package model

import (
	"context"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// Trip is a journey the Owner may take, watched until they book or drop it. The repo never names one (ADR 0013).
type Trip struct {
	ID              string        `bson:"_id"`
	Name            string        `bson:"name"`
	Origins         []string      `bson:"origins"` // airport or city codes
	Destinations    []string      `bson:"destinations"`
	Nights          Nights        `bson:"nights"`
	Windows         []Window      `bson:"windows"` // ranges of departure Days
	Avoid           []Avoid       `bson:"avoid"`
	Cabin           Cabin         `bson:"cabin"`
	CheckedBags     int           `bson:"checkedBags"`
	MaxStops        int           `bson:"maxStops"`
	SeparateTickets bool          `bson:"separateTickets"`
	Parties         []Party       `bson:"parties"`
	Status          Status        `bson:"status"`
	StatusChangedOn coremodel.Day `bson:"statusChangedOn"`
	Notes           string        `bson:"notes"`       // the Travel Assistant's own
	TargetFares     []TargetFare  `bson:"targetFares"` // one per Party at most
	Stays           bool          `bson:"stays"`       // whether Stays are found for its Fares (ADR 0016)
	StayStandard    StayStandard  `bson:"stayStandard"`
	Sharing         Sharing       `bson:"sharing"` // ADR 0017
}

// Sharing is a Trip's Drive folder, Ranking Doc and Tentative Dates. Nando keeps only the Docs' IDs.
type Sharing struct {
	Enabled        bool            `bson:"enabled"`
	FolderID       string          `bson:"folderId"`
	RankingDocID   string          `bson:"rankingDocId"`
	TentativeDates []TentativeDate `bson:"tentativeDates"`
}

// TentativeDate is a pair of dates the Owner or the Companion picked, with its Date Doc.
type TentativeDate struct {
	DepartDate coremodel.Day       `bson:"departDate"`
	ReturnDate coremodel.Day       `bson:"returnDate"`
	DocID      string              `bson:"docId"`
	Status     TentativeDateStatus `bson:"status"`
	AddedOn    coremodel.Day       `bson:"addedOn"`
}

type TentativeDateStatus string

const (
	TentativeOpen    TentativeDateStatus = "open"
	TentativeBooked  TentativeDateStatus = "booked"
	TentativeDropped TentativeDateStatus = "dropped"
)

// StayStandard is the bar a Trip's Stays must meet (info.md).
type StayStandard struct {
	MinStars         float64  `bson:"minStars"` // 0 to 5, in halves
	MinScore         float64  `bson:"minScore"` // out of 10, in tenths
	MinReviews       int      `bson:"minReviews"`
	FreeCancellation bool     `bson:"freeCancellation"`
	Areas            string   `bson:"areas"`
	PropertyTypes    string   `bson:"propertyTypes"`
	MustHaves        []string `bson:"mustHaves"`
	NiceToHaves      []string `bson:"niceToHaves"`
}

// TargetFare is the price per person below which the Owner wants to hear about a Party's Fares.
type TargetFare struct {
	Party     PartyKey      `bson:"party"`
	PerPerson int           `bson:"perPerson"`
	AgreedOn  coremodel.Day `bson:"agreedOn"`
}

type Nights struct {
	Min int `bson:"min"`
	Max int `bson:"max"`
}

// Window is a range of departure Days, both included.
type Window struct {
	From coremodel.Day `bson:"from"`
	To   coremodel.Day `bson:"to"`
	Note string        `bson:"note"`
}

// Avoid is a range of Days, both included, the Trip must not touch.
type Avoid struct {
	From   coremodel.Day `bson:"from"`
	To     coremodel.Day `bson:"to"`
	Reason string        `bson:"reason"`
}

type Cabin string

const (
	Economy        Cabin = "economy"
	PremiumEconomy Cabin = "premium_economy"
	Business       Cabin = "business"
	First          Cabin = "first"
)

// PartyKey is the Owner alone, or with the Companion.
type PartyKey string

const (
	OwnerAlone    PartyKey = "owner"
	WithCompanion PartyKey = "with_companion"
)

type Party struct {
	Key    PartyKey `bson:"key"`
	Adults int      `bson:"adults"`
}

// Status is Watching until the Owner says Booked or Dropped.
type Status string

const (
	Watching Status = "watching"
	Booked   Status = "booked"
	Dropped  Status = "dropped"
)

type TripsRepository interface {
	// Insert gives trip a new ID.
	Insert(ctx context.Context, trip Trip) mo.Result[string]
	Find(ctx context.Context, id string) mo.Result[Trip]
	// List is by name.
	List(ctx context.Context, statuses []Status) mo.Result[[]Trip]
	// Update saves all but the Status, Target Fares and Tentative Dates, which have their own methods.
	Update(ctx context.Context, trip Trip) mo.Result[bool]
	SetStatus(ctx context.Context, id string, status Status, on coremodel.Day) mo.Result[bool]
	// SetTargetFare replaces party's, or clears it for None, keeping the other Parties'.
	SetTargetFare(ctx context.Context, id string, party PartyKey, target mo.Option[TargetFare]) mo.Result[bool]
	Delete(ctx context.Context, id string) mo.Result[bool]
	// AddTentativeDate answers Core's utils.ErrNotFound also when one with its dates is there.
	AddTentativeDate(ctx context.Context, id string, date TentativeDate) mo.Result[bool]
	// UpdateTentativeDate sets what is given of the one with those dates.
	UpdateTentativeDate(ctx context.Context, id string, depart, back coremodel.Day, docID mo.Option[string], status mo.Option[TentativeDateStatus]) mo.Result[bool]
}

type TripJSON struct {
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Origins         []string         `json:"origins"`
	Destinations    []string         `json:"destinations"`
	Nights          NightsJSON       `json:"nights"`
	Windows         []WindowJSON     `json:"windows"`
	Avoid           []AvoidJSON      `json:"avoid"`
	Cabin           string           `json:"cabin"`
	CheckedBags     int              `json:"checkedBags"`
	MaxStops        int              `json:"maxStops"`
	SeparateTickets bool             `json:"separateTickets"`
	Parties         []PartyJSON      `json:"parties"`
	Status          string           `json:"status"`
	StatusChangedOn string           `json:"statusChangedOn"`
	Notes           string           `json:"notes"`
	TargetFares     []TargetFareJSON `json:"targetFares"`
	Stays           bool             `json:"stays"`
	StayStandard    StayStandardJSON `json:"stayStandard"`
	Sharing         SharingJSON      `json:"sharing"`
}

type SharingJSON struct {
	Enabled        bool                `json:"enabled"`
	FolderID       string              `json:"folderId"`
	RankingDocID   string              `json:"rankingDocId"`
	TentativeDates []TentativeDateJSON `json:"tentativeDates"`
}

type TentativeDateJSON struct {
	DepartDate string `json:"departDate"`
	ReturnDate string `json:"returnDate"`
	DocID      string `json:"docId"`
	Status     string `json:"status"`
	AddedOn    string `json:"addedOn"`
}

// SaveSharingJSON is what travel_save_trip changes of the sharing; Tentative Dates have their own Tools.
type SaveSharingJSON struct {
	Enabled      mo.Option[bool]   `json:"enabled"`
	FolderID     mo.Option[string] `json:"folderId"`
	RankingDocID mo.Option[string] `json:"rankingDocId"`
}

type StayStandardJSON struct {
	MinStars         float64  `json:"minStars"`
	MinScore         float64  `json:"minScore"`
	MinReviews       int      `json:"minReviews"`
	FreeCancellation bool     `json:"freeCancellation"`
	Areas            string   `json:"areas"`
	PropertyTypes    string   `json:"propertyTypes"`
	MustHaves        []string `json:"mustHaves"`
	NiceToHaves      []string `json:"niceToHaves"`
}

// SaveStayStandardJSON is what travel_save_trip changes of the Stay Standard.
type SaveStayStandardJSON struct {
	MinStars         mo.Option[float64]  `json:"minStars"`
	MinScore         mo.Option[float64]  `json:"minScore"`
	MinReviews       mo.Option[int]      `json:"minReviews"`
	FreeCancellation mo.Option[bool]     `json:"freeCancellation"`
	Areas            mo.Option[string]   `json:"areas"`
	PropertyTypes    mo.Option[string]   `json:"propertyTypes"`
	MustHaves        mo.Option[[]string] `json:"mustHaves"`
	NiceToHaves      mo.Option[[]string] `json:"niceToHaves"`
}

// TargetFareJSON's PerPerson is in JPY.
type TargetFareJSON struct {
	Party     string `json:"party"`
	PerPerson int    `json:"perPerson"`
	AgreedOn  string `json:"agreedOn"`
}

type NightsJSON struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// WindowJSON's Days are YYYY-MM-DD.
type WindowJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
	Note string `json:"note"`
}

type AvoidJSON struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

type PartyJSON struct {
	Key    string `json:"key"`
	Adults int    `json:"adults"`
}

// SaveTripJSON is a new Trip without an id, or what changes of the Trip with id.
type SaveTripJSON struct {
	ID              string                          `json:"id"`
	Name            mo.Option[string]               `json:"name"`
	Origins         mo.Option[[]string]             `json:"origins"`
	Destinations    mo.Option[[]string]             `json:"destinations"`
	Nights          mo.Option[NightsJSON]           `json:"nights"`
	Windows         mo.Option[[]WindowJSON]         `json:"windows"`
	Avoid           mo.Option[[]AvoidJSON]          `json:"avoid"`
	Cabin           mo.Option[string]               `json:"cabin"`
	CheckedBags     mo.Option[int]                  `json:"checkedBags"`
	MaxStops        mo.Option[int]                  `json:"maxStops"`
	SeparateTickets mo.Option[bool]                 `json:"separateTickets"`
	Parties         mo.Option[[]PartyJSON]          `json:"parties"`
	Notes           mo.Option[string]               `json:"notes"`
	Stays           mo.Option[bool]                 `json:"stays"`
	StayStandard    mo.Option[SaveStayStandardJSON] `json:"stayStandard"`
	Sharing         mo.Option[SaveSharingJSON]      `json:"sharing"`
}
