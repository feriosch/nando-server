package model

import "github.com/samber/mo"

// The shapes below are what only the web app reads, under /api/travel/, so they may hold texts in a mo.Option.

// TripsJSON is Watching first.
type TripsJSON struct {
	Trips []TripSummaryJSON `json:"trips"`
}

type TripSummaryJSON struct {
	ID           string             `json:"id"`
	Name         string             `json:"name"`
	Origins      []string           `json:"origins"`
	Destinations []string           `json:"destinations"`
	Status       string             `json:"status"`
	Parties      []PartySummaryJSON `json:"parties"`
}

// PartySummaryJSON's Best and BestTripTotal are the cheapest found in the last 7 days.
type PartySummaryJSON struct {
	Key           string                   `json:"key"`
	Adults        int                      `json:"adults"`
	Best          mo.Option[FareJSON]      `json:"best"`
	SinceLastWeek mo.Option[int]           `json:"sinceLastWeek"` // the change in the best per person
	TargetFare    mo.Option[int]           `json:"targetFare"`
	VerdictLevel  mo.Option[string]        `json:"verdictLevel"` // the latest Price Verdict's
	BestTripTotal mo.Option[TripTotalJSON] `json:"bestTripTotal"`
}

type TripPageJSON struct {
	Trip    TripJSON        `json:"trip"`
	Parties []PartyPageJSON `json:"parties"`
}

// PartyPageJSON's BestSingleTicket is shown beside Separate Tickets.
type PartyPageJSON struct {
	Key              string              `json:"key"`
	Adults           int                 `json:"adults"`
	History          []DayFareJSON       `json:"history"` // the best per person each Day it was checked
	ByWeek           []WeekFareJSON      `json:"byWeek"`
	Top              []TopFareJSON       `json:"top"`
	BestSingleTicket mo.Option[FareJSON] `json:"bestSingleTicket"`
	Verdicts         []PriceVerdictJSON  `json:"verdicts"`
	TargetFare       mo.Option[int]      `json:"targetFare"`
}

// TopFareJSON's Stays are cheapest Trip Total first, null for a Trip without Stays.
type TopFareJSON struct {
	FareJSON
	Stays []StayJSON `json:"stays"`
}

type DayFareJSON struct {
	Day       string `json:"day"`
	PerPerson int    `json:"perPerson"`
}

type CardsJSON struct {
	Cards []HomeCardJSON `json:"cards"`
}

// HomeCardJSON is a Watching Trip's: the cheaper Party's best Fare per person now, and its trend since last week.
type HomeCardJSON struct {
	TripID        string                   `json:"tripId"`
	Name          string                   `json:"name"`
	Party         mo.Option[string]        `json:"party"`
	PerPerson     mo.Option[int]           `json:"perPerson"`
	Trend         mo.Option[string]        `json:"trend"` // down, flat or up
	BestTripTotal mo.Option[TripTotalJSON] `json:"bestTripTotal"`
}
