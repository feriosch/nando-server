package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// FareAlert is a message the Travel Assistant sent about a Fare, kept so a later run doesn't tell it again.
type FareAlert struct {
	ID      string    `bson:"_id"`
	FareID  string    `bson:"fareId"`
	TripID  string    `bson:"tripId"`
	Party   PartyKey  `bson:"party"`
	Reasons []string  `bson:"reasons"`
	Urgent  bool      `bson:"urgent"` // sent at once, outside the day's one message
	SentAt  time.Time `bson:"sentAt"`
}

// FareAlertReasons are why a Fare is worth a Fare Alert (ADR 0013).
var FareAlertReasons = []string{"lowest_seen", "low_verdict", "big_drop", "below_target", "ending_soon", LowestTripTotal}

// LowestTripTotal is only for a Trip with Stays (ADR 0016).
const LowestTripTotal = "lowest_trip_total"

type FareAlertsRepository interface {
	// Insert gives alert a new ID.
	Insert(ctx context.Context, alert FareAlert) mo.Result[string]
	// List is a Trip's Party's Fare Alerts sent since, newest first.
	List(ctx context.Context, tripID string, party PartyKey, since time.Time) mo.Result[[]FareAlert]
	DeleteTrip(ctx context.Context, tripID string) mo.Result[bool]
}

type FareAlertJSON struct {
	ID      string   `json:"id"`
	FareID  string   `json:"fareId"`
	TripID  string   `json:"tripId"`
	Party   string   `json:"party"`
	Reasons []string `json:"reasons"`
	Urgent  bool     `json:"urgent"`
	SentAt  string   `json:"sentAt"`
}
