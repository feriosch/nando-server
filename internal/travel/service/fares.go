package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

// FaresService handles Fare Checks and what they find. Only the Travel Assistant records and reads them.
type FaresService struct {
	checks model.FareChecksRepository
	fares  model.FaresRepository
	alerts model.FareAlertsRepository
	stays  model.StaysRepository
	trips  model.TripsRepository
	core   coremodel.CoreService
}

func NewFares(checks model.FareChecksRepository, fares model.FaresRepository, alerts model.FareAlertsRepository,
	stays model.StaysRepository, trips model.TripsRepository, core coremodel.CoreService) *FaresService {
	return &FaresService{checks: checks, fares: fares, alerts: alerts, stays: stays, trips: trips, core: core}
}

func (s *FaresService) Tools() []coremodel.Tool {
	return append([]coremodel.Tool{{
		Name: "travel_start_fare_check",
		Description: "Starts a Fare Check of kind daily, weekly or asked (one the Owner asked for in the chat). " +
			"Answers its id, for travel_record_fares and travel_finish_fare_check, and lastFinished: when the last " +
			"finished check of each kind finished, or null.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"kind":{"type":"string","enum":["daily","weekly","asked"]}},"required":["kind"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.startCheck(ctx, arguments).Get()
		},
	}, {
		Name: "travel_record_fares",
		Description: "Records Fares found in the Fare Check checkId, each for a Watching Trip and one of its " +
			"parties, round trip, priced in JPY in total for the Party with total. Each Fare is kept or refused on " +
			"its own: answers {recorded: [{index, id}], refused: [{index, reason}]}, by place in the list sent.",
		InputSchema: json.RawMessage(recordFaresSchema),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.recordFares(ctx, arguments).Get()
		},
	}, {
		Name: "travel_finish_fare_check",
		Description: "Finishes the Fare Check id, with the sources it searched, a short summary and any errors. " +
			"A check that isn't finished never counts as the last one. Answers the check.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},` +
			`"sources":{"type":"array","items":{"type":"string"}},"summary":{"type":"string"},` +
			`"errors":{"type":"array","items":{"type":"string"}}},"required":["id"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.finishCheck(ctx, arguments).Get()
		},
	}, {
		Name: "travel_record_fare_alert",
		Description: "Records that the Owner was just told about fareId, why (reasons: lowest_seen, low_verdict, " +
			"big_drop, below_target, ending_soon, and lowest_trip_total for a Trip with Stays, once the Fare has one) " +
			"and whether it was urgent, sent at once. Call it after telling them, so a later run doesn't repeat it. Answers the alert.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"fareId":{"type":"string"},` +
			`"reasons":{"type":"array","items":{"type":"string","enum":["lowest_seen","low_verdict","big_drop","below_target","ending_soon","lowest_trip_total"]}},` +
			`"urgent":{"type":"boolean"}},"required":["fareId","reasons"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.recordAlert(ctx, arguments).Get()
		},
	}, {
		Name:        "travel_list_fare_alerts",
		Description: "The Fare Alerts sent about tripId's Party since since (RFC 3339; 30 days ago when left out), newest first, as {alerts: [...]}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"tripId":{"type":"string"},` +
			`"party":{"type":"string","enum":["owner","with_companion"]},"since":{"type":"string"}},"required":["tripId","party"]}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listAlerts(ctx, arguments).Get()
		},
	}, {
		Name:        "travel_fare_stats",
		Description: "What the Fares of tripId's Party say: lowestEver; the bestThisWeek and bestLastWeek found (weeks Monday to Sunday); byWeek, the cheapest per departure week; top, the 3 cheapest found in the last 7 days; and targetFare, the Party's Target Fare per person, or null.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"tripId":{"type":"string"},"party":{"type":"string","enum":["owner","with_companion"]}},"required":["tripId","party"]}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.fareStats(ctx, arguments).Get()
		},
	}}, s.staysTools()...)
}

const recordFaresSchema = `{"type":"object","properties":{"checkId":{"type":"string"},"fares":{"type":"array","items":{"type":"object","properties":{` +
	`"tripId":{"type":"string"},` +
	`"party":{"type":"string","enum":["owner","with_companion"]},` +
	`"source":{"type":"string","enum":["kiwi","expedia","skiplagged","slicktrip","price_alert","other"]},` +
	`"departDate":{"type":"string","description":"YYYY-MM-DD."},` +
	`"returnDate":{"type":"string","description":"YYYY-MM-DD."},` +
	`"outbound":` + legSchema + `,"inbound":` + legSchema + `,` +
	`"separateTickets":{"type":"boolean"},` +
	`"cabin":{"type":"string","enum":["economy","premium_economy","business","first"]},` +
	`"bagsIncluded":{"type":"boolean","description":"Whether total includes the Trip's checked bags."},` +
	`"total":{"type":"integer","description":"JPY, for the whole Party."},` +
	`"bookingUrl":{"type":"string"},` +
	`"leaveNeeded":{"type":"object","properties":{"days":{"type":"integer"},"withRemoteDays":{"type":"integer"}},` +
	`"description":"Only for with_companion: the Companion's days off, and with the remote days allowed."}}}}},` +
	`"required":["checkId","fares"]}`

const legSchema = `{"type":"object","properties":{"flights":{"type":"array","items":{"type":"object","properties":{` +
	`"carrier":{"type":"string"},"number":{"type":"string"},"from":{"type":"string"},"to":{"type":"string"},` +
	`"departs":{"type":"string","description":"Local time, YYYY-MM-DDTHH:MM."},"arrives":{"type":"string","description":"Local time, YYYY-MM-DDTHH:MM."}}}},` +
	`"stops":{"type":"integer"},"durationMinutes":{"type":"integer"}}}`

func (s *FaresService) startCheck(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil || !slices.Contains(model.FareCheckKinds, model.FareCheckKind(args.Kind)) {
		return mo.Err[any](errors.New("kind must be daily, weekly or asked"))
	}
	last := map[string]mo.Option[string]{}
	for _, kind := range model.FareCheckKinds {
		at := s.checks.LastFinished(ctx, kind)
		if at.IsError() {
			return mo.Err[any](at.Error())
		}
		last[string(kind)] = mo.None[string]()
		if finished, ok := at.MustGet().Get(); ok {
			last[string(kind)] = mo.Some(finished.UTC().Format(time.RFC3339))
		}
	}
	id := s.checks.Insert(ctx, model.FareCheck{
		Kind: model.FareCheckKind(args.Kind), StartedAt: s.core.Now().UTC(), Sources: []string{}, Errors: []string{},
	})
	if id.IsError() {
		return mo.Err[any](id.Error())
	}
	return mo.Ok[any](model.FareCheckStartJSON{ID: id.MustGet(), LastFinished: last})
}

func (s *FaresService) finishCheck(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID      string   `json:"id"`
		Sources []string `json:"sources"`
		Summary string   `json:"summary"`
		Errors  []string `json:"errors"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("give id, and sources, summary and errors if any"))
	}
	if args.Sources == nil {
		args.Sources = []string{}
	}
	if args.Errors == nil {
		args.Errors = []string{}
	}
	finished := s.checks.Finish(ctx, args.ID, s.core.Now().UTC(), args.Sources, args.Summary, args.Errors)
	if errors.Is(finished.Error(), coreutils.ErrNotFound) {
		return mo.Err[any](errors.New("there is no unfinished Fare Check " + args.ID))
	}
	if finished.IsError() {
		return mo.Err[any](finished.Error())
	}
	check := s.checks.Find(ctx, args.ID)
	if check.IsError() {
		return mo.Err[any](check.Error())
	}
	return mo.Ok[any](toFareCheckJSON(check.MustGet()))
}

func toFareCheckJSON(c model.FareCheck) model.FareCheckJSON {
	j := model.FareCheckJSON{
		ID: c.ID, Kind: string(c.Kind), StartedAt: c.StartedAt.UTC().Format(time.RFC3339),
		Sources: c.Sources, Summary: c.Summary, Errors: c.Errors,
	}
	if at, ok := c.FinishedAt.Get(); ok {
		j.FinishedAt = mo.Some(at.UTC().Format(time.RFC3339))
	}
	return j
}

// recordFares keeps each Fare that fits its Trip, and says why it refused the others.
func (s *FaresService) recordFares(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		CheckID string           `json:"checkId"`
		Fares   []model.FareJSON `json:"fares"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("travel_record_fares' arguments don't fit its schema: " + err.Error()))
	}
	check := s.openCheck(ctx, args.CheckID)
	if check.IsError() {
		return mo.Err[any](check.Error())
	}
	answer := model.RecordedFaresJSON{Recorded: []model.RecordedFareJSON{}, Refused: []model.RefusedFareJSON{}}
	for i, j := range args.Fares {
		trip := s.trips.Find(ctx, j.TripID)
		if trip.IsError() && !errors.Is(trip.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](trip.Error())
		}
		fare, reason := fareFrom(j, trip.OrEmpty(), trip.IsOk())
		if reason != "" {
			answer.Refused = append(answer.Refused, model.RefusedFareJSON{Index: i, Reason: reason})
			continue
		}
		fare.CheckID, fare.FoundAt = check.MustGet().ID, s.core.Now().UTC()
		id := s.fares.Insert(ctx, fare)
		if id.IsError() {
			return mo.Err[any](id.Error())
		}
		answer.Recorded = append(answer.Recorded, model.RecordedFareJSON{Index: i, ID: id.MustGet()})
	}
	return mo.Ok[any](answer)
}

// openCheck is the unfinished Fare Check that Fares and Stays are recorded in.
func (s *FaresService) openCheck(ctx context.Context, id string) mo.Result[model.FareCheck] {
	check := s.checks.Find(ctx, id)
	if errors.Is(check.Error(), coreutils.ErrNotFound) {
		return mo.Err[model.FareCheck](errors.New("there is no Fare Check " + id + ": start one with travel_start_fare_check"))
	}
	if check.IsError() {
		return check
	}
	if check.MustGet().FinishedAt.IsPresent() {
		return mo.Err[model.FareCheck](errors.New("the Fare Check " + id + " is finished: start another with travel_start_fare_check"))
	}
	return check
}

// fareFrom is the Fare j describes for trip, or why it can't be recorded. found is whether the Trip exists.
func fareFrom(j model.FareJSON, trip model.Trip, found bool) (model.Fare, string) {
	if !found {
		return model.Fare{}, "there is no Trip " + j.TripID
	}
	if trip.Status != model.Watching {
		return model.Fare{}, "the Trip is " + string(trip.Status) + ": only a Watching Trip's Fares are recorded"
	}
	party := model.PartyKey(j.Party)
	i := slices.IndexFunc(trip.Parties, func(p model.Party) bool { return p.Key == party })
	if i < 0 {
		return model.Fare{}, fmt.Sprintf("the Trip has no Party %q", j.Party)
	}
	if !slices.Contains(model.FareSources, model.FareSource(j.Source)) {
		return model.Fare{}, "source must be kiwi, expedia, skiplagged, slicktrip, price_alert or other"
	}
	if err := checkRange("departDate to returnDate", coremodel.Day(j.DepartDate), coremodel.Day(j.ReturnDate)); err != nil {
		return model.Fare{}, err.Error()
	}
	depart, back := coremodel.Day(j.DepartDate), coremodel.Day(j.ReturnDate)
	if !slices.Contains(cabins, model.Cabin(j.Cabin)) {
		return model.Fare{}, "cabin must be economy, premium_economy, business or first"
	}
	if j.Total <= 0 {
		return model.Fare{}, "total must be the Fare's price in JPY for the whole Party, more than 0"
	}
	if j.BookingURL != "" && !strings.HasPrefix(j.BookingURL, "https://") {
		return model.Fare{}, "bookingUrl must be an https:// link"
	}
	leave, hasLeave := j.LeaveNeeded.Get()
	if hasLeave && party != model.WithCompanion {
		return model.Fare{}, "leaveNeeded is only for a Fare for the Party with the Companion"
	}
	if !hasLeave && party == model.WithCompanion {
		return model.Fare{}, "a Fare for the Party with the Companion needs leaveNeeded, worked out from their calendars"
	}
	if hasLeave && (leave.Days < 0 || leave.WithRemoteDays < 0 || leave.WithRemoteDays > leave.Days) {
		return model.Fare{}, "leaveNeeded must be {days, withRemoteDays} with 0 ≤ withRemoteDays ≤ days"
	}
	adults := trip.Parties[i].Adults
	fare := model.Fare{
		TripID: trip.ID, Party: party, Source: model.FareSource(j.Source),
		DepartDate: depart, ReturnDate: back, Nights: nightsBetween(depart, back),
		Outbound: legFrom(j.Outbound), Inbound: legFrom(j.Inbound),
		SeparateTickets: j.SeparateTickets, Cabin: model.Cabin(j.Cabin), BagsIncluded: j.BagsIncluded,
		Currency: "JPY", Total: j.Total, PerPerson: (j.Total + adults/2) / adults,
		BookingURL: j.BookingURL,
	}
	if hasLeave {
		fare.LeaveNeeded = mo.Some(model.LeaveNeeded{Days: leave.Days, WithRemoteDays: leave.WithRemoteDays})
	}
	return fare, fitsTrip(fare, trip)
}

// fitsTrip says why fare doesn't fit trip as it is now, or "" when it does (info.md).
func fitsTrip(fare model.Fare, trip model.Trip) string {
	if !slices.ContainsFunc(trip.Parties, func(p model.Party) bool { return p.Key == fare.Party }) {
		return fmt.Sprintf("the Trip has no Party %q", fare.Party)
	}
	if fare.Nights < trip.Nights.Min || fare.Nights > trip.Nights.Max {
		return fmt.Sprintf("%d nights is outside the Trip's %d to %d", fare.Nights, trip.Nights.Min, trip.Nights.Max)
	}
	if !slices.ContainsFunc(trip.Windows, func(w model.Window) bool { return w.From <= fare.DepartDate && fare.DepartDate <= w.To }) {
		return "it departs on " + string(fare.DepartDate) + ", outside every window of the Trip"
	}
	for _, a := range trip.Avoid {
		if a.From <= fare.ReturnDate && fare.DepartDate <= a.To {
			return fmt.Sprintf("it touches %s to %s, which the Trip avoids", a.From, a.To)
		}
	}
	if reason := flies(fare.Outbound, trip.Origins, trip.Destinations, "out"); reason != "" {
		return reason
	}
	if reason := flies(fare.Inbound, trip.Destinations, trip.Origins, "back"); reason != "" {
		return reason
	}
	if fare.SeparateTickets && !trip.SeparateTickets {
		return "the Trip doesn't welcome Fares on Separate Tickets"
	}
	if fare.Outbound.Stops > trip.MaxStops || fare.Inbound.Stops > trip.MaxStops {
		return fmt.Sprintf("it makes more stops each way than the Trip's %d", trip.MaxStops)
	}
	if slices.Index(cabins, fare.Cabin) < slices.Index(cabins, trip.Cabin) {
		return "it is in " + string(fare.Cabin) + ", below the Trip's " + string(trip.Cabin)
	}
	return ""
}

// flies says why leg doesn't fly between from and to. A leg without flights or airport codes passes: some sources
// give none.
func flies(leg model.Leg, from, to []string, way string) string {
	if len(leg.Flights) == 0 {
		return ""
	}
	first, last := leg.Flights[0].From, leg.Flights[len(leg.Flights)-1].To
	if first == "" || last == "" {
		return ""
	}
	if !slices.Contains(from, first) || !slices.Contains(to, last) {
		return fmt.Sprintf("it flies %s from %s to %s, not between the Trip's %s and %s",
			way, first, last, strings.Join(from, "/"), strings.Join(to, "/"))
	}
	return ""
}

// cabins are cheapest first.
var cabins = []model.Cabin{model.Economy, model.PremiumEconomy, model.Business, model.First}

func nightsBetween(depart, back coremodel.Day) int {
	from, _ := time.Parse(time.DateOnly, string(depart))
	to, _ := time.Parse(time.DateOnly, string(back))
	return int(to.Sub(from).Hours() / 24)
}

func legFrom(j model.LegJSON) model.Leg {
	flights := make([]model.Flight, len(j.Flights))
	for i, f := range j.Flights {
		flights[i] = model.Flight(f)
	}
	return model.Leg{Flights: flights, Stops: j.Stops, DurationMinutes: j.DurationMinutes}
}

func (s *FaresService) fareStats(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		TripID string `json:"tripId"`
		Party  string `json:"party"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("give tripId and party"))
	}
	found := s.trips.Find(ctx, args.TripID)
	if errors.Is(found.Error(), coreutils.ErrNotFound) {
		return mo.Err[any](errors.New("there is no Trip " + args.TripID))
	}
	if found.IsError() {
		return mo.Err[any](found.Error())
	}
	trip := found.MustGet()
	party := model.PartyKey(args.Party)
	if !slices.ContainsFunc(trip.Parties, func(p model.Party) bool { return p.Key == party }) {
		return mo.Err[any](fmt.Errorf("the Trip has no Party %q", args.Party))
	}
	statsRes := s.stats(ctx, trip, party)
	if statsRes.IsError() {
		return mo.Err[any](statsRes.Error())
	}
	stats := statsRes.MustGet()
	if i := slices.IndexFunc(trip.TargetFares, func(t model.TargetFare) bool { return t.Party == party }); i >= 0 {
		stats.TargetFare = mo.Some(trip.TargetFares[i].PerPerson)
	}
	if err := s.addTripTotals(ctx, trip, party, &stats); err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](stats)
}

func (s *FaresService) recordAlert(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		FareID  string   `json:"fareId"`
		Reasons []string `json:"reasons"`
		Urgent  bool     `json:"urgent"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("give fareId, reasons and urgent"))
	}
	if len(args.Reasons) == 0 {
		return mo.Err[any](errors.New("reasons must name why: " + reasonNames))
	}
	for i, r := range args.Reasons {
		if !slices.Contains(model.FareAlertReasons, r) {
			return mo.Err[any](fmt.Errorf("reasons: %q must be %s", r, reasonNames))
		}
		if slices.Contains(args.Reasons[:i], r) {
			return mo.Err[any](fmt.Errorf("reasons has %s twice", r))
		}
	}
	foundFare := s.fares.Find(ctx, args.FareID)
	if errors.Is(foundFare.Error(), coreutils.ErrNotFound) {
		return mo.Err[any](errors.New("there is no Fare " + args.FareID))
	}
	if foundFare.IsError() {
		return mo.Err[any](foundFare.Error())
	}
	fare := foundFare.MustGet()
	// A Fare the Trip no longer fits, such as one on dates since avoided, isn't worth telling.
	foundTrip := s.trips.Find(ctx, fare.TripID)
	if foundTrip.IsError() {
		return mo.Err[any](foundTrip.Error())
	}
	trip := foundTrip.MustGet()
	if reason := fitsTrip(fare, trip); reason != "" {
		return mo.Err[any](errors.New("the Fare no longer fits its Trip: " + reason))
	}
	if slices.Contains(args.Reasons, model.LowestTripTotal) {
		if err := s.hasTripTotal(ctx, fare, trip); err != nil {
			return mo.Err[any](err)
		}
	}
	alert := model.FareAlert{
		FareID: fare.ID, TripID: fare.TripID, Party: fare.Party,
		Reasons: args.Reasons, Urgent: args.Urgent, SentAt: s.core.Now().UTC(),
	}
	id := s.alerts.Insert(ctx, alert)
	if id.IsError() {
		return mo.Err[any](id.Error())
	}
	alert.ID = id.MustGet()
	return mo.Ok[any](toFareAlertJSON(alert))
}

const reasonNames = "lowest_seen, low_verdict, big_drop, below_target, ending_soon or lowest_trip_total"

// alertsSince is how far back travel_list_fare_alerts looks by default.
const alertsSince = 30 * 24 * time.Hour

func (s *FaresService) listAlerts(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		TripID string `json:"tripId"`
		Party  string `json:"party"`
		Since  string `json:"since"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("give tripId, party and since"))
	}
	since := s.core.Now().Add(-alertsSince)
	if args.Since != "" {
		t, err := time.Parse(time.RFC3339, args.Since)
		if err != nil {
			return mo.Err[any](errors.New("since must be a time written as RFC 3339, such as 2026-11-22T00:00:00Z"))
		}
		since = t
	}
	// An unknown Trip or Party is refused: no alerts would read as none sent, and get them sent again.
	found := s.trips.Find(ctx, args.TripID)
	if errors.Is(found.Error(), coreutils.ErrNotFound) {
		return mo.Err[any](errors.New("there is no Trip " + args.TripID))
	}
	if found.IsError() {
		return mo.Err[any](found.Error())
	}
	trip := found.MustGet()
	party := model.PartyKey(args.Party)
	if !slices.ContainsFunc(trip.Parties, func(p model.Party) bool { return p.Key == party }) {
		return mo.Err[any](fmt.Errorf("the Trip has no Party %q", args.Party))
	}
	alerts := s.alerts.List(ctx, trip.ID, party, since)
	if alerts.IsError() {
		return mo.Err[any](alerts.Error())
	}
	list := make([]model.FareAlertJSON, len(alerts.MustGet()))
	for i, a := range alerts.MustGet() {
		list[i] = toFareAlertJSON(a)
	}
	return mo.Ok[any](map[string][]model.FareAlertJSON{"alerts": list})
}

func toFareAlertJSON(a model.FareAlert) model.FareAlertJSON {
	return model.FareAlertJSON{
		ID: a.ID, FareID: a.FareID, TripID: a.TripID, Party: string(a.Party),
		Reasons: a.Reasons, Urgent: a.Urgent, SentAt: a.SentAt.UTC().Format(time.RFC3339),
	}
}

// topFares is how many Fares found in the last current travel_fare_stats answers.
const (
	topFares = 3
	current  = 7 * 24 * time.Hour
)

// stats is what a Trip's Party's Fares say. Weeks run Monday to Sunday in the Owner Time Zone.
func (s *FaresService) stats(ctx context.Context, trip model.Trip, party model.PartyKey) mo.Result[model.FareStatsJSON] {
	now := s.faresNow(ctx, trip, party)
	if now.IsError() {
		return mo.Err[model.FareStatsJSON](now.Error())
	}
	return mo.Ok(statsOf(now.MustGet().Fares, now.MustGet().Loc, now.MustGet().Now))
}

// FaresNow is what statsOf needs.
type FaresNow struct {
	Fares []model.Fare
	Loc   *time.Location
	Now   time.Time
}

// faresNow is the Fares of a Trip's Party that fit the Trip as it is now, cheapest per person first. One that no
// longer fits stays stored, in case the Trip changes back.
func (s *FaresService) faresNow(ctx context.Context, trip model.Trip, party model.PartyKey) mo.Result[FaresNow] {
	fares := s.fares.List(ctx, trip.ID, party, time.Time{})
	if fares.IsError() {
		return mo.Err[FaresNow](fares.Error())
	}
	fitting := slices.DeleteFunc(fares.MustGet(), func(f model.Fare) bool { return fitsTrip(f, trip) != "" })
	loc, err := s.core.OwnerTimeZone(ctx)
	if err != nil {
		return mo.Err[FaresNow](err)
	}
	return mo.Ok(FaresNow{Fares: fitting, Loc: loc, Now: s.core.Now()})
}

// statsOf is what fares, cheapest per person first, say at now.
func statsOf(fares []model.Fare, loc *time.Location, now time.Time) model.FareStatsJSON {
	stats := model.FareStatsJSON{ByWeek: []model.WeekFareJSON{}, Top: []model.FareJSON{}}
	thisWeek := coremodel.DayOf(now, loc).Week()
	lastWeek := thisWeek.AddDays(-7)
	byWeek := map[coremodel.Day]model.FareJSON{}
	// Each check records an itinerary it finds again, so top counts each once.
	inTop := map[string]bool{}
	for _, f := range fares {
		j := toFareJSON(f)
		if stats.LowestEver == nil {
			stats.LowestEver = &j
		}
		switch coremodel.DayOf(f.FoundAt, loc).Week() {
		case thisWeek:
			if stats.BestThisWeek == nil {
				stats.BestThisWeek = &j
			}
		case lastWeek:
			if stats.BestLastWeek == nil {
				stats.BestLastWeek = &j
			}
		}
		if _, ok := byWeek[f.DepartDate.Week()]; !ok {
			byWeek[f.DepartDate.Week()] = j
		}
		if key := itinerary(j); len(stats.Top) < topFares && now.Sub(f.FoundAt) <= current && !inTop[key] {
			inTop[key] = true
			stats.Top = append(stats.Top, j)
		}
	}
	for week, f := range byWeek {
		stats.ByWeek = append(stats.ByWeek, model.WeekFareJSON{Week: string(week), Fare: f})
	}
	slices.SortFunc(stats.ByWeek, func(a, b model.WeekFareJSON) int { return strings.Compare(a.Week, b.Week) })
	return stats
}

// itinerary is the same for Fares on the same dates and flights, on Separate Tickets or not.
func itinerary(f model.FareJSON) string {
	key := []string{f.DepartDate, f.ReturnDate, fmt.Sprint(f.SeparateTickets)}
	for _, leg := range []model.LegJSON{f.Outbound, f.Inbound} {
		key = append(key, "|")
		for _, flight := range leg.Flights {
			key = append(key, flight.Carrier+flight.Number+flight.Departs)
		}
	}
	return strings.Join(key, " ")
}

func toFareJSON(f model.Fare) model.FareJSON {
	j := model.FareJSON{
		ID: f.ID, TripID: f.TripID, Party: string(f.Party), CheckID: f.CheckID,
		FoundAt: f.FoundAt.UTC().Format(time.RFC3339), Source: string(f.Source),
		DepartDate: string(f.DepartDate), ReturnDate: string(f.ReturnDate), Nights: f.Nights,
		Outbound: toLegJSON(f.Outbound), Inbound: toLegJSON(f.Inbound),
		SeparateTickets: f.SeparateTickets, Cabin: string(f.Cabin), BagsIncluded: f.BagsIncluded,
		Currency: f.Currency, Total: f.Total, PerPerson: f.PerPerson, BookingURL: f.BookingURL,
	}
	if leave, ok := f.LeaveNeeded.Get(); ok {
		j.LeaveNeeded = mo.Some(model.LeaveNeededJSON{Days: leave.Days, WithRemoteDays: leave.WithRemoteDays})
	}
	return j
}

func toLegJSON(l model.Leg) model.LegJSON {
	flights := make([]model.FlightJSON, len(l.Flights))
	for i, f := range l.Flights {
		flights[i] = model.FlightJSON(f)
	}
	return model.LegJSON{Flights: flights, Stops: l.Stops, DurationMinutes: l.DurationMinutes}
}
