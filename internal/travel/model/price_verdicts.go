package model

import (
	"context"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// PriceVerdict is Google Flights' judgement of a Trip's Party's price on some dates, through SerpApi (ADR 0013).
type PriceVerdict struct {
	ID         string        `bson:"_id"`
	TripID     string        `bson:"tripId"`
	Party      PartyKey      `bson:"party"`
	DepartDate coremodel.Day `bson:"departDate"`
	ReturnDate coremodel.Day `bson:"returnDate"`
	Day        coremodel.Day `bson:"day"` // fetched on, in the Owner Time Zone
	FetchedAt  time.Time     `bson:"fetchedAt"`
	// Search is what SerpApi was asked, without the key, so a Trip changed since is asked again.
	Search           string     `bson:"search"`
	Level            string     `bson:"level"` // low, typical or high
	LowestPrice      int        `bson:"lowestPrice"`
	TypicalRange     []int      `bson:"typicalRange"`
	History          [][2]int64 `bson:"history"` // [Unix seconds, price] pairs
	CheapestPrice    int        `bson:"cheapestPrice"`
	CheapestAirlines []string   `bson:"cheapestAirlines"`
}

type PriceVerdictsRepository interface {
	Insert(ctx context.Context, verdict PriceVerdict) mo.Result[bool]
	// FindOn is the verdict fetched on day for a Trip's Party's dates with search.
	FindOn(ctx context.Context, tripID string, party PartyKey, depart, back, day coremodel.Day, search string) mo.Result[PriceVerdict]
	// List is newest first.
	List(ctx context.Context, tripID string, party PartyKey, limit int) mo.Result[[]PriceVerdict]
	DeleteTrip(ctx context.Context, tripID string) mo.Result[bool]
}

// SerpAPICallsRepository keeps each call to SerpApi, which bills each, answered or not.
type SerpAPICallsRepository interface {
	Insert(ctx context.Context, at time.Time) mo.Result[bool]
	CountSince(ctx context.Context, since time.Time) mo.Result[int]
}

type PriceVerdictJSON struct {
	TripID           string     `json:"tripId"`
	Party            string     `json:"party"`
	DepartDate       string     `json:"departDate"`
	ReturnDate       string     `json:"returnDate"`
	Level            string     `json:"level"`
	LowestPrice      int        `json:"lowestPrice"`
	TypicalRange     []int      `json:"typicalRange"`
	History          [][2]int64 `json:"history"`
	CheapestPrice    int        `json:"cheapestPrice"`
	CheapestAirlines []string   `json:"cheapestAirlines"`
	FetchedAt        string     `json:"fetchedAt"`
}
