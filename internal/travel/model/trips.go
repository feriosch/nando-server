package model

import (
	"context"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// Trip is a journey the Owner may take, watched until they book it or drop
// it. It is the Owner's own data: the repo never names one (ADR 0013).
type Trip struct {
	ID   string `bson:"_id"`
	Name string `bson:"name"`
	// Origins and Destinations are airport or city codes.
	Origins      []string `bson:"origins"`
	Destinations []string `bson:"destinations"`
	Nights       Nights   `bson:"nights"`
	// Windows are the ranges of departure dates the Trip may fall in.
	Windows []Window `bson:"windows"`
	// Avoid are the ranges of dates the Trip must not touch.
	Avoid           []Avoid `bson:"avoid"`
	Cabin           Cabin   `bson:"cabin"`
	CheckedBags     int     `bson:"checkedBags"`
	MaxStops        int     `bson:"maxStops"`
	SeparateTickets bool    `bson:"separateTickets"`
	Parties         []Party `bson:"parties"`
	Status          Status  `bson:"status"`
	// StatusChangedOn is the Day the Trip got its Status.
	StatusChangedOn coremodel.Day `bson:"statusChangedOn"`
	// Notes is free text the Travel Assistant keeps for itself.
	Notes string `bson:"notes"`
	// TargetFares are the prices per person, one per Party at most, below
	// which the Owner wants to hear, which only SetTargetFares changes.
	TargetFares []TargetFare `bson:"targetFares"`
	// Stays is whether the Trip needs a place to stay, so Stays are found
	// for its Fares (ADR 0016).
	Stays bool `bson:"stays"`
	// StayStandard is the bar the Trip's Stays must meet.
	StayStandard StayStandard `bson:"stayStandard"`
	// Sharing is how the Trip is shared with the Companion (ADR 0017).
	Sharing Sharing `bson:"sharing"`
}

// Sharing is how a Trip is shared with the Companion: its Drive folder, its
// Ranking Doc and its Tentative Dates. Only the Travel Assistant writes the
// Docs; Nando keeps their IDs.
type Sharing struct {
	Enabled        bool            `bson:"enabled"`
	FolderID       string          `bson:"folderId"`
	RankingDocID   string          `bson:"rankingDocId"`
	TentativeDates []TentativeDate `bson:"tentativeDates"`
}

// TentativeDate is a pair of dates the Owner or the Companion picked, with
// its Date Doc and whether it is still open.
type TentativeDate struct {
	DepartDate coremodel.Day       `bson:"departDate"`
	ReturnDate coremodel.Day       `bson:"returnDate"`
	DocID      string              `bson:"docId"`
	Status     TentativeDateStatus `bson:"status"`
	AddedOn    coremodel.Day       `bson:"addedOn"`
}

// TentativeDateStatus is whether a Tentative Date is open, booked or
// dropped.
type TentativeDateStatus string

// The statuses of a Tentative Date.
const (
	TentativeOpen    TentativeDateStatus = "open"
	TentativeBooked  TentativeDateStatus = "booked"
	TentativeDropped TentativeDateStatus = "dropped"
)

// StayStandard is the bar a Trip's Stays must meet. Nando refuses a Stay
// below MinStars, MinScore or MinReviews, or without free cancellation when
// FreeCancellation is set; the Travel Assistant applies the rest, which is
// free text.
type StayStandard struct {
	// MinStars is 0 to 5, in halves.
	MinStars float64 `bson:"minStars"`
	// MinScore is a review score out of 10, in tenths.
	MinScore         float64  `bson:"minScore"`
	MinReviews       int      `bson:"minReviews"`
	FreeCancellation bool     `bson:"freeCancellation"`
	Areas            string   `bson:"areas"`
	PropertyTypes    string   `bson:"propertyTypes"`
	MustHaves        []string `bson:"mustHaves"`
	NiceToHaves      []string `bson:"niceToHaves"`
}

// TargetFare is the price per person below which the Owner wants to hear
// about a Party's Fares, and the Day they agreed it.
type TargetFare struct {
	Party     PartyKey      `bson:"party"`
	PerPerson int           `bson:"perPerson"`
	AgreedOn  coremodel.Day `bson:"agreedOn"`
}

// Nights is how long the stay may be, Min to Max nights.
type Nights struct {
	Min int `bson:"min"`
	Max int `bson:"max"`
}

// Window is a range of departure Days, From to To included.
type Window struct {
	From coremodel.Day `bson:"from"`
	To   coremodel.Day `bson:"to"`
	Note string        `bson:"note"`
}

// Avoid is a range of Days, From to To included, the Trip must not touch.
type Avoid struct {
	From   coremodel.Day `bson:"from"`
	To     coremodel.Day `bson:"to"`
	Reason string        `bson:"reason"`
}

// Cabin is the class a Trip is searched in.
type Cabin string

// The cabins a Trip may be searched in.
const (
	Economy        Cabin = "economy"
	PremiumEconomy Cabin = "premium_economy"
	Business       Cabin = "business"
	First          Cabin = "first"
)

// PartyKey is which Party: the Owner alone, or with the Companion.
type PartyKey string

// The Parties a Trip may be priced for.
const (
	OwnerAlone    PartyKey = "owner"
	WithCompanion PartyKey = "with_companion"
)

// Party is who a Trip is priced for, and how many adults that is.
type Party struct {
	Key    PartyKey `bson:"key"`
	Adults int      `bson:"adults"`
}

// Status is whether a Trip is still watched.
type Status string

// A Trip is Watching until the Owner says it is Booked or Dropped.
const (
	Watching Status = "watching"
	Booked   Status = "booked"
	Dropped  Status = "dropped"
)

// TripsRepository reads and writes the trips collection.
type TripsRepository interface {
	// Insert stores a new Trip, giving it an ID, and returns that ID.
	Insert(ctx context.Context, trip Trip) (string, error)
	// Find returns the Trip with id, or Core's utils.ErrNotFound.
	Find(ctx context.Context, id string) (Trip, error)
	// List returns the Trips with one of statuses, by name.
	List(ctx context.Context, statuses []Status) ([]Trip, error)
	// Update stores trip's fields over those of the Trip with its ID, all
	// but its Status and StatusChangedOn, which only SetStatus changes, its
	// TargetFares and its Tentative Dates, which have their own methods, or
	// returns Core's utils.ErrNotFound.
	Update(ctx context.Context, trip Trip) error
	// SetStatus sets the Status of the Trip with id, since on, changing
	// nothing else, or returns Core's utils.ErrNotFound.
	SetStatus(ctx context.Context, id string, status Status, on coremodel.Day) error
	// SetTargetFare replaces party's Target Fare on the Trip with id with
	// target, or clears it when target is nil, in one atomic update that
	// keeps the other Parties' Target Fares, changing nothing else, or
	// returns Core's utils.ErrNotFound.
	SetTargetFare(ctx context.Context, id string, party PartyKey, target *TargetFare) error
	// Delete deletes the Trip with id, or returns Core's utils.ErrNotFound.
	Delete(ctx context.Context, id string) error
	// AddTentativeDate adds date to the Tentative Dates of the Trip with id
	// in one atomic update, changing nothing else, unless one with its dates
	// is there already, or returns Core's utils.ErrNotFound for either.
	AddTentativeDate(ctx context.Context, id string, date TentativeDate) error
	// UpdateTentativeDate sets the docID and status given (each when not
	// nil) of the Tentative Date with those dates of the Trip with id, in one
	// atomic update, or returns Core's utils.ErrNotFound.
	UpdateTentativeDate(ctx context.Context, id string, depart, back coremodel.Day, docID *string, status *TentativeDateStatus) error
}

// The JSON shapes below are what the Tools answer with and are sent.

// TripJSON is a Trip as the Tools answer it.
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

// SharingJSON is a Trip's sharing with the Companion as the Tools answer it.
type SharingJSON struct {
	Enabled        bool                `json:"enabled"`
	FolderID       string              `json:"folderId"`
	RankingDocID   string              `json:"rankingDocId"`
	TentativeDates []TentativeDateJSON `json:"tentativeDates"`
}

// TentativeDateJSON is a Tentative Date as the Tools answer it.
type TentativeDateJSON struct {
	DepartDate string `json:"departDate"`
	ReturnDate string `json:"returnDate"`
	DocID      string `json:"docId"`
	Status     string `json:"status"`
	AddedOn    string `json:"addedOn"`
}

// SaveSharingJSON is the fields of a Trip's sharing travel_save_trip is sent
// to change; Tentative Dates have their own Tools. A field left out is nil.
type SaveSharingJSON struct {
	Enabled      *bool   `json:"enabled"`
	FolderID     *string `json:"folderId"`
	RankingDocID *string `json:"rankingDocId"`
}

// StayStandardJSON is a Trip's Stay Standard as the Tools answer it.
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

// SaveStayStandardJSON is the fields of a Stay Standard travel_save_trip is
// sent to change. A field left out is nil.
type SaveStayStandardJSON struct {
	MinStars         *float64  `json:"minStars"`
	MinScore         *float64  `json:"minScore"`
	MinReviews       *int      `json:"minReviews"`
	FreeCancellation *bool     `json:"freeCancellation"`
	Areas            *string   `json:"areas"`
	PropertyTypes    *string   `json:"propertyTypes"`
	MustHaves        *[]string `json:"mustHaves"`
	NiceToHaves      *[]string `json:"niceToHaves"`
}

// TargetFareJSON is a Party's Target Fare, per person in JPY, and the Day
// the Owner agreed it.
type TargetFareJSON struct {
	Party     string `json:"party"`
	PerPerson int    `json:"perPerson"`
	AgreedOn  string `json:"agreedOn"`
}

// NightsJSON is how long the stay may be.
type NightsJSON struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// WindowJSON is a range of departure Days, YYYY-MM-DD.
type WindowJSON struct {
	From string `json:"from"`
	To   string `json:"to"`
	Note string `json:"note"`
}

// AvoidJSON is a range of Days, YYYY-MM-DD, the Trip must not touch.
type AvoidJSON struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Reason string `json:"reason"`
}

// PartyJSON is who a Trip is priced for.
type PartyJSON struct {
	Key    string `json:"key"`
	Adults int    `json:"adults"`
}

// SaveTripJSON is what travel_save_trip is sent: a new Trip without an id,
// or the fields to change of the Trip with id. A field left out is nil.
type SaveTripJSON struct {
	ID              string                `json:"id"`
	Name            *string               `json:"name"`
	Origins         *[]string             `json:"origins"`
	Destinations    *[]string             `json:"destinations"`
	Nights          *NightsJSON           `json:"nights"`
	Windows         *[]WindowJSON         `json:"windows"`
	Avoid           *[]AvoidJSON          `json:"avoid"`
	Cabin           *string               `json:"cabin"`
	CheckedBags     *int                  `json:"checkedBags"`
	MaxStops        *int                  `json:"maxStops"`
	SeparateTickets *bool                 `json:"separateTickets"`
	Parties         *[]PartyJSON          `json:"parties"`
	Notes           *string               `json:"notes"`
	Stays           *bool                 `json:"stays"`
	StayStandard    *SaveStayStandardJSON `json:"stayStandard"`
	Sharing         *SaveSharingJSON      `json:"sharing"`
}
