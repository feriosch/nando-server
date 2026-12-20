package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

// TripsService is read and written by the Travel Assistant, through its Tools.
type TripsService struct {
	trips    model.TripsRepository
	fares    model.FaresRepository
	verdicts model.PriceVerdictsRepository
	alerts   model.FareAlertsRepository
	stays    model.StaysRepository
	settings *SettingsService
	core     coremodel.CoreService
}

func NewTrips(trips model.TripsRepository, fares model.FaresRepository, verdicts model.PriceVerdictsRepository, alerts model.FareAlertsRepository,
	stays model.StaysRepository, settings *SettingsService, core coremodel.CoreService) *TripsService {
	return &TripsService{trips: trips, fares: fares, verdicts: verdicts, alerts: alerts, stays: stays, settings: settings, core: core}
}

func (s *TripsService) Tools() []coremodel.Tool {
	id := `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`
	return append([]coremodel.Tool{{
		Name:        "travel_list_trips",
		Description: "The Owner's Trips by name, as {trips: [...]}: the Watching ones, or those with status (watching, booked, dropped or all).",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"status":{"type":"string","enum":["watching","booked","dropped","all"]}}}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listTrips(ctx, arguments).Get()
		},
	}, {
		Name:        "travel_get_trip",
		Description: "The Trip with id.",
		InputSchema: json.RawMessage(id),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			trip := s.find(ctx, arguments)
			if trip.IsError() {
				return nil, trip.Error()
			}
			return toTripJSON(trip.MustGet()), nil
		},
	}, {
		Name: "travel_save_trip",
		Description: "Saves a Trip. Without id, a new one, Watching: name, destinations, nights and windows are needed; " +
			"origins default to the settings' home, cabin to economy, checkedBags to 1, maxStops to 1, " +
			"separateTickets to true and parties to the Owner alone. With id, changes only the fields given. Answers the Trip.",
		InputSchema: json.RawMessage(tripSchema),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveTrip(ctx, arguments).Get()
		},
	}, {
		Name: "travel_set_trip_status",
		Description: "Sets the Trip with id to status: booked once the Owner booked it, dropped once they no longer want it, " +
			"or watching again. Only Watching Trips are searched. Ask the Owner before dropping one. Answers the Trip.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},` +
			`"status":{"type":"string","enum":["watching","booked","dropped"]}},"required":["id","status"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.setTripStatus(ctx, arguments).Get()
		},
	}, {
		Name: "travel_set_target_fare",
		Description: "Sets the Target Fare of tripId's Party: the price per person in JPY below which the Owner wants " +
			"to hear, only once they agreed it. perPerson null clears it. Answers the Trip.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"tripId":{"type":"string"},` +
			`"party":{"type":"string","enum":["owner","with_companion"]},"perPerson":{"type":["integer","null"]}},` +
			`"required":["tripId","party","perPerson"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.setTargetFare(ctx, arguments).Get()
		},
	}, {
		Name: "travel_delete_trip",
		Description: "Deletes the Trip with id for good, with its Fares, Stays, Price Verdicts and Fare Alerts. Only on the Owner's yes in a later message: " +
			"a Trip they booked or no longer want is better set to booked or dropped.",
		InputSchema: json.RawMessage(id),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.deleteTrip(ctx, arguments).Get()
		},
	}}, s.tentativeDateTools()...)
}

// statuses are what travel_list_trips takes.
var statuses = map[string][]model.Status{
	"watching": {model.Watching},
	"booked":   {model.Booked},
	"dropped":  {model.Dropped},
	"all":      {model.Watching, model.Booked, model.Dropped},
}

// deleteTrip deletes its Fares and verdicts first, so a Trip left without them can still be deleted again.
func (s *TripsService) deleteTrip(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	found := s.find(ctx, arguments)
	if found.IsError() {
		return mo.Err[any](found.Error())
	}
	id := found.MustGet().ID
	if deleted := s.fares.DeleteTrip(ctx, id); deleted.IsError() {
		return mo.Err[any](deleted.Error())
	}
	if deleted := s.verdicts.DeleteTrip(ctx, id); deleted.IsError() {
		return mo.Err[any](deleted.Error())
	}
	if deleted := s.alerts.DeleteTrip(ctx, id); deleted.IsError() {
		return mo.Err[any](deleted.Error())
	}
	if deleted := s.stays.DeleteTrip(ctx, id); deleted.IsError() {
		return mo.Err[any](deleted.Error())
	}
	if deleted := s.trips.Delete(ctx, id); deleted.IsError() {
		return mo.Err[any](deleted.Error())
	}
	// Again, for any a Fare Check or a Fare Alert recorded while the Trip was going.
	if deleted := s.fares.DeleteTrip(ctx, id); deleted.IsError() {
		return mo.Err[any](deleted.Error())
	}
	if deleted := s.stays.DeleteTrip(ctx, id); deleted.IsError() {
		return mo.Err[any](deleted.Error())
	}
	if deleted := s.alerts.DeleteTrip(ctx, id); deleted.IsError() {
		return mo.Err[any](deleted.Error())
	}
	return mo.Ok[any](map[string]string{"deleted": id})
}

func (s *TripsService) listTrips(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("status must be watching, booked, dropped or all"))
	}
	if args.Status == "" {
		args.Status = "watching"
	}
	wanted, ok := statuses[args.Status]
	if !ok {
		return mo.Err[any](errors.New("status must be watching, booked, dropped or all"))
	}
	trips := s.trips.List(ctx, wanted)
	if trips.IsError() {
		return mo.Err[any](trips.Error())
	}
	list := make([]model.TripJSON, len(trips.MustGet()))
	for i, trip := range trips.MustGet() {
		list[i] = toTripJSON(trip)
	}
	return mo.Ok[any](map[string][]model.TripJSON{"trips": list})
}

func (s *TripsService) setTripStatus(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("give the Trip's id and its status: watching, booked or dropped"))
	}
	status := model.Status(args.Status)
	if status != model.Watching && status != model.Booked && status != model.Dropped {
		return mo.Err[any](errors.New("status must be watching, booked or dropped"))
	}
	found := s.find(ctx, arguments)
	if found.IsError() {
		return mo.Err[any](found.Error())
	}
	trip := found.MustGet()
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[any](err)
	}
	if trip.Status == status {
		return mo.Ok[any](toTripJSON(trip))
	}
	if status == model.Watching && !slices.ContainsFunc(trip.Windows, func(w model.Window) bool { return w.To >= today }) {
		return mo.Err[any](errors.New("every window of the Trip is over before today: give it a window ahead with travel_save_trip first"))
	}
	if set := s.trips.SetStatus(ctx, trip.ID, status, today); set.IsError() {
		if errors.Is(set.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](errors.New("there is no Trip " + trip.ID))
		}
		return mo.Err[any](set.Error())
	}
	trip.Status, trip.StatusChangedOn = status, today
	return mo.Ok[any](toTripJSON(trip))
}

const tripSchema = `{"type":"object","properties":{` +
	`"id":{"type":"string","description":"The Trip to change; leave out for a new one."},` +
	`"name":{"type":"string"},` +
	`"origins":{"type":"array","items":{"type":"string"},"description":"Airport or city codes, 3 capital letters each."},` +
	`"destinations":{"type":"array","items":{"type":"string"},"description":"Airport or city codes, 3 capital letters each."},` +
	`"nights":{"type":"object","properties":{"min":{"type":"integer"},"max":{"type":"integer"}},"description":"1 to 60."},` +
	`"windows":{"type":"array","items":{"type":"object","properties":{"from":{"type":"string"},"to":{"type":"string"},"note":{"type":"string"}}},` +
	`"description":"Ranges of departure dates, YYYY-MM-DD, from and to included."},` +
	`"avoid":{"type":"array","items":{"type":"object","properties":{"from":{"type":"string"},"to":{"type":"string"},"reason":{"type":"string"}}},` +
	`"description":"Ranges of dates, YYYY-MM-DD, the trip must not touch."},` +
	`"cabin":{"type":"string","enum":["economy","premium_economy","business","first"]},` +
	`"checkedBags":{"type":"integer","description":"Per person, 0 to 2."},` +
	`"maxStops":{"type":"integer","description":"Each way, 0 to 3."},` +
	`"separateTickets":{"type":"boolean","description":"Whether Fares on Separate Tickets are welcome."},` +
	`"parties":{"type":"array","items":{"type":"object","properties":{"key":{"type":"string","enum":["owner","with_companion"]},"adults":{"type":"integer"}}},` +
	`"description":"One or two: the Owner alone (1 adult), and with the Companion (2 or more)."},` +
	`"notes":{"type":"string"},` +
	`"stays":{"type":"boolean","description":"Whether the Trip needs a place to stay, so Stays are found for its Fares."},` +
	`"stayStandard":{"type":"object","description":"The bar its Stays must meet; only the fields sent change.","properties":{` +
	`"minStars":{"type":"number","description":"0 to 5, in halves."},` +
	`"minScore":{"type":"number","description":"A review score out of 10, in tenths."},` +
	`"minReviews":{"type":"integer"},` +
	`"freeCancellation":{"type":"boolean","description":"Whether free cancellation is required."},` +
	`"areas":{"type":"string"},"propertyTypes":{"type":"string"},` +
	`"mustHaves":{"type":"array","items":{"type":"string"}},"niceToHaves":{"type":"array","items":{"type":"string"}}}},` +
	`"sharing":{"type":"object","description":"Sharing with the Companion (ADR 0017); only the fields sent change. Tentative Dates have their own Tools.","properties":{` +
	`"enabled":{"type":"boolean","description":"Needs the Companion's email and shared calendar in the settings, and a with_companion Party."},` +
	`"folderId":{"type":"string","description":"The Google Drive folder shared with the Companion."},` +
	`"rankingDocId":{"type":"string","description":"The Ranking Doc's Google Drive file ID."}}}}}`

// find answers the Trip whose id the arguments give.
func (s *TripsService) find(ctx context.Context, arguments json.RawMessage) mo.Result[model.Trip] {
	var args struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil || args.ID == "" {
		return mo.Err[model.Trip](errors.New("give the Trip's id"))
	}
	trip := s.trips.Find(ctx, args.ID)
	if errors.Is(trip.Error(), coreutils.ErrNotFound) {
		return mo.Err[model.Trip](errors.New("there is no Trip " + args.ID))
	}
	return trip
}

func (s *TripsService) saveTrip(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args model.SaveTripJSON
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("travel_save_trip's arguments don't fit its schema: " + err.Error()))
	}
	saved := s.settings.savedOrDefault(ctx)
	if saved.IsError() {
		return mo.Err[any](saved.Error())
	}
	settings := saved.MustGet()
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[any](err)
	}
	if args.ID != "" {
		found := s.trips.Find(ctx, args.ID)
		if errors.Is(found.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](errors.New("there is no Trip " + args.ID))
		}
		if found.IsError() {
			return mo.Err[any](found.Error())
		}
		trip := changedTrip(found.MustGet(), args)
		if err := checkTrip(trip, args, settings, today); err != nil {
			return mo.Err[any](err)
		}
		if updated := s.trips.Update(ctx, trip); updated.IsError() {
			if errors.Is(updated.Error(), coreutils.ErrNotFound) {
				return mo.Err[any](errors.New("there is no Trip " + args.ID))
			}
			return mo.Err[any](updated.Error())
		}
		// A removed Party's Target Fare goes with it: added again, it needs the Owner's agreement again.
		kept := trip.TargetFares[:0:0]
		for _, target := range trip.TargetFares {
			if slices.ContainsFunc(trip.Parties, func(p model.Party) bool { return p.Key == target.Party }) {
				kept = append(kept, target)
				continue
			}
			if cleared := s.trips.SetTargetFare(ctx, trip.ID, target.Party, mo.None[model.TargetFare]()); cleared.IsError() {
				return mo.Err[any](cleared.Error())
			}
		}
		trip.TargetFares = kept
		return mo.Ok[any](toTripJSON(trip))
	}
	trip := model.Trip{
		Origins:         settings.Home,
		Avoid:           []model.Avoid{},
		Cabin:           model.Economy,
		CheckedBags:     1,
		MaxStops:        1,
		SeparateTickets: true,
		Parties:         []model.Party{{Key: model.OwnerAlone, Adults: 1}},
		Status:          model.Watching,
		StatusChangedOn: today,
	}
	trip = changedTrip(trip, args)
	if err := checkTrip(trip, args, settings, today); err != nil {
		return mo.Err[any](err)
	}
	id := s.trips.Insert(ctx, trip)
	if id.IsError() {
		return mo.Err[any](id.Error())
	}
	trip.ID = id.MustGet()
	return mo.Ok[any](toTripJSON(trip))
}

func changedTrip(trip model.Trip, args model.SaveTripJSON) model.Trip {
	if name, ok := args.Name.Get(); ok {
		trip.Name = strings.TrimSpace(name)
	}
	if origins, ok := args.Origins.Get(); ok {
		trip.Origins = origins
	}
	if destinations, ok := args.Destinations.Get(); ok {
		trip.Destinations = destinations
	}
	if nights, ok := args.Nights.Get(); ok {
		trip.Nights = model.Nights{Min: nights.Min, Max: nights.Max}
	}
	if windows, ok := args.Windows.Get(); ok {
		trip.Windows = make([]model.Window, len(windows))
		for i, w := range windows {
			trip.Windows[i] = model.Window{From: coremodel.Day(w.From), To: coremodel.Day(w.To), Note: w.Note}
		}
	}
	if avoid, ok := args.Avoid.Get(); ok {
		trip.Avoid = make([]model.Avoid, len(avoid))
		for i, a := range avoid {
			trip.Avoid[i] = model.Avoid{From: coremodel.Day(a.From), To: coremodel.Day(a.To), Reason: a.Reason}
		}
	}
	if cabin, ok := args.Cabin.Get(); ok {
		trip.Cabin = model.Cabin(cabin)
	}
	if bags, ok := args.CheckedBags.Get(); ok {
		trip.CheckedBags = bags
	}
	if stops, ok := args.MaxStops.Get(); ok {
		trip.MaxStops = stops
	}
	if separate, ok := args.SeparateTickets.Get(); ok {
		trip.SeparateTickets = separate
	}
	if parties, ok := args.Parties.Get(); ok {
		trip.Parties = make([]model.Party, len(parties))
		for i, p := range parties {
			trip.Parties[i] = model.Party{Key: model.PartyKey(p.Key), Adults: p.Adults}
		}
	}
	if notes, ok := args.Notes.Get(); ok {
		trip.Notes = notes
	}
	if stays, ok := args.Stays.Get(); ok {
		trip.Stays = stays
	}
	if sent, ok := args.StayStandard.Get(); ok {
		standard := &trip.StayStandard
		if v, ok := sent.MinStars.Get(); ok {
			standard.MinStars = v
		}
		if v, ok := sent.MinScore.Get(); ok {
			standard.MinScore = v
		}
		if v, ok := sent.MinReviews.Get(); ok {
			standard.MinReviews = v
		}
		if v, ok := sent.FreeCancellation.Get(); ok {
			standard.FreeCancellation = v
		}
		if v, ok := sent.Areas.Get(); ok {
			standard.Areas = strings.TrimSpace(v)
		}
		if v, ok := sent.PropertyTypes.Get(); ok {
			standard.PropertyTypes = strings.TrimSpace(v)
		}
		if v, ok := sent.MustHaves.Get(); ok {
			standard.MustHaves = v
		}
		if v, ok := sent.NiceToHaves.Get(); ok {
			standard.NiceToHaves = v
		}
	}
	if sent, ok := args.Sharing.Get(); ok {
		if v, ok := sent.Enabled.Get(); ok {
			trip.Sharing.Enabled = v
		}
		if v, ok := sent.FolderID.Get(); ok {
			trip.Sharing.FolderID = strings.TrimSpace(v)
		}
		if v, ok := sent.RankingDocID.Get(); ok {
			trip.Sharing.RankingDocID = strings.TrimSpace(v)
		}
	}
	// Sharing is with the Companion: without their Party, it stops.
	if !slices.ContainsFunc(trip.Parties, func(p model.Party) bool { return p.Key == model.WithCompanion }) {
		trip.Sharing.Enabled = false
	}
	return trip
}

func (s *TripsService) setTargetFare(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		TripID    string         `json:"tripId"`
		Party     string         `json:"party"`
		PerPerson mo.Option[int] `json:"perPerson"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("give tripId, party and perPerson, a number or null"))
	}
	// perPerson left out isn't null: a call that forgot it mustn't clear the Target Fare the Owner agreed.
	var given map[string]json.RawMessage
	if err := json.Unmarshal(arguments, &given); err != nil {
		return mo.Err[any](errors.New("give tripId, party and perPerson, a number or null"))
	}
	if _, ok := given["perPerson"]; !ok {
		return mo.Err[any](errors.New("give perPerson: the price per person in JPY, or null to clear it"))
	}
	found := s.find(ctx, json.RawMessage(`{"id":`+strconv.Quote(args.TripID)+`}`))
	if found.IsError() {
		return mo.Err[any](found.Error())
	}
	trip := found.MustGet()
	party := model.PartyKey(args.Party)
	if !slices.ContainsFunc(trip.Parties, func(p model.Party) bool { return p.Key == party }) {
		return mo.Err[any](fmt.Errorf("the Trip has no Party %q", args.Party))
	}
	if perPerson, ok := args.PerPerson.Get(); ok && perPerson <= 0 {
		return mo.Err[any](errors.New("perPerson must be a price in JPY, more than 0, or null to clear it"))
	}
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[any](err)
	}
	target := mo.None[model.TargetFare]()
	if perPerson, ok := args.PerPerson.Get(); ok {
		target = mo.Some(model.TargetFare{Party: party, PerPerson: perPerson, AgreedOn: today})
	}
	if set := s.trips.SetTargetFare(ctx, trip.ID, party, target); set.IsError() {
		if errors.Is(set.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](errors.New("there is no Trip " + trip.ID))
		}
		return mo.Err[any](set.Error())
	}
	// Read again, for any other Party's Target Fare set meanwhile.
	reread := s.trips.Find(ctx, trip.ID)
	if errors.Is(reread.Error(), coreutils.ErrNotFound) {
		return mo.Err[any](errors.New("there is no Trip " + args.TripID))
	}
	if reread.IsError() {
		return mo.Err[any](reread.Error())
	}
	return mo.Ok[any](toTripJSON(reread.MustGet()))
}

func toTripJSON(trip model.Trip) model.TripJSON {
	targets := make([]model.TargetFareJSON, len(trip.TargetFares))
	for i, t := range trip.TargetFares {
		targets[i] = model.TargetFareJSON{Party: string(t.Party), PerPerson: t.PerPerson, AgreedOn: string(t.AgreedOn)}
	}
	windows := make([]model.WindowJSON, len(trip.Windows))
	for i, w := range trip.Windows {
		windows[i] = model.WindowJSON{From: string(w.From), To: string(w.To), Note: w.Note}
	}
	avoid := make([]model.AvoidJSON, len(trip.Avoid))
	for i, a := range trip.Avoid {
		avoid[i] = model.AvoidJSON{From: string(a.From), To: string(a.To), Reason: a.Reason}
	}
	parties := make([]model.PartyJSON, len(trip.Parties))
	for i, p := range trip.Parties {
		parties[i] = model.PartyJSON{Key: string(p.Key), Adults: p.Adults}
	}
	return model.TripJSON{
		ID:              trip.ID,
		Name:            trip.Name,
		Origins:         trip.Origins,
		Destinations:    trip.Destinations,
		Nights:          model.NightsJSON{Min: trip.Nights.Min, Max: trip.Nights.Max},
		Windows:         windows,
		Avoid:           avoid,
		Cabin:           string(trip.Cabin),
		CheckedBags:     trip.CheckedBags,
		MaxStops:        trip.MaxStops,
		SeparateTickets: trip.SeparateTickets,
		Parties:         parties,
		Status:          string(trip.Status),
		StatusChangedOn: string(trip.StatusChangedOn),
		Notes:           trip.Notes,
		TargetFares:     targets,
		Stays:           trip.Stays,
		StayStandard:    toStayStandardJSON(trip.StayStandard),
		Sharing:         toSharingJSON(trip.Sharing),
	}
}

func toSharingJSON(s model.Sharing) model.SharingJSON {
	dates := make([]model.TentativeDateJSON, len(s.TentativeDates))
	for i, d := range s.TentativeDates {
		dates[i] = model.TentativeDateJSON{
			DepartDate: string(d.DepartDate), ReturnDate: string(d.ReturnDate), DocID: d.DocID,
			Status: string(d.Status), AddedOn: string(d.AddedOn),
		}
	}
	return model.SharingJSON{Enabled: s.Enabled, FolderID: s.FolderID, RankingDocID: s.RankingDocID, TentativeDates: dates}
}

func toStayStandardJSON(s model.StayStandard) model.StayStandardJSON {
	return model.StayStandardJSON{
		MinStars: s.MinStars, MinScore: s.MinScore, MinReviews: s.MinReviews, FreeCancellation: s.FreeCancellation,
		Areas: s.Areas, PropertyTypes: s.PropertyTypes,
		MustHaves: orEmpty(s.MustHaves), NiceToHaves: orEmpty(s.NiceToHaves),
	}
}

// orEmpty answers [] in JSON, not null.
func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

const (
	maxTripName    = 100
	maxNights      = 60
	maxCheckedBags = 2
	maxStops       = 3
	maxAdults      = 9
)

// checkTrip refuses a window over before today only when args sends the windows, and a Party with the Companion
// while there is none only when args sends the Parties, so an old Trip can still be changed otherwise.
func checkTrip(trip model.Trip, args model.SaveTripJSON, settings model.Settings, today coremodel.Day) error {
	if trip.Name == "" || len([]rune(trip.Name)) > maxTripName {
		return fmt.Errorf("name must be 1 to %d characters", maxTripName)
	}
	if len(trip.Origins) == 0 {
		if args.Origins.IsPresent() {
			return errors.New("origins must name at least one code")
		}
		return errors.New("origins must name at least one code: there is no home in the settings to leave from")
	}
	if err := checkCodes("origins", trip.Origins); err != nil {
		return err
	}
	if len(trip.Destinations) == 0 {
		return errors.New("destinations must name at least one code")
	}
	if err := checkCodes("destinations", trip.Destinations); err != nil {
		return err
	}
	if trip.Nights.Min < 1 || trip.Nights.Min > trip.Nights.Max || trip.Nights.Max > maxNights {
		return fmt.Errorf("nights must be {min, max} with 1 ≤ min ≤ max ≤ %d", maxNights)
	}
	if len(trip.Windows) == 0 {
		return errors.New("windows must give at least one range of departure dates")
	}
	for _, w := range trip.Windows {
		if err := checkRange("windows", w.From, w.To); err != nil {
			return err
		}
		if args.Windows.IsPresent() && w.To < today {
			return fmt.Errorf("windows: %s to %s is over before today, %s", w.From, w.To, today)
		}
	}
	for _, a := range trip.Avoid {
		if err := checkRange("avoid", a.From, a.To); err != nil {
			return err
		}
	}
	for _, w := range trip.Windows {
		if coveredByAvoid(w, trip.Avoid) {
			return fmt.Errorf("avoid covers the whole window %s to %s, alone or together", w.From, w.To)
		}
	}
	if !slices.Contains([]model.Cabin{model.Economy, model.PremiumEconomy, model.Business, model.First}, trip.Cabin) {
		return errors.New("cabin must be economy, premium_economy, business or first")
	}
	if trip.CheckedBags < 0 || trip.CheckedBags > maxCheckedBags {
		return fmt.Errorf("checkedBags must be 0 to %d per person", maxCheckedBags)
	}
	if trip.MaxStops < 0 || trip.MaxStops > maxStops {
		return fmt.Errorf("maxStops must be 0 to %d", maxStops)
	}
	if err := checkStayStandard(trip.StayStandard); err != nil {
		return err
	}
	if args.Sharing.OrEmpty().Enabled.OrEmpty() {
		if err := checkSharing(trip, settings.Companion); err != nil {
			return err
		}
	}
	return checkParties(trip.Parties, settings.Companion, args.Parties.IsPresent())
}

// checkSharing needs the Companion's email to share the folder with, a calendar the two share, and the Trip their
// Party (ADR 0017).
func checkSharing(trip model.Trip, companion model.Companion) error {
	if companion.Email == "" {
		return errors.New("sharing needs the Companion's email: set companion.email with travel_save_settings first")
	}
	if companion.SharedCalendar == "" {
		return errors.New("sharing needs the calendar the Owner and the Companion share: set companion.sharedCalendar with travel_save_settings first")
	}
	if !slices.ContainsFunc(trip.Parties, func(p model.Party) bool { return p.Key == model.WithCompanion }) {
		return errors.New("sharing is with the Companion: give the Trip a with_companion Party first")
	}
	return nil
}

const (
	maxStars = 5
	maxScore = 10
)

func checkStayStandard(s model.StayStandard) error {
	if s.MinStars < 0 || s.MinStars > maxStars || !inSteps(s.MinStars, 2) {
		return fmt.Errorf("stayStandard.minStars must be 0 to %d, in halves", maxStars)
	}
	if s.MinScore < 0 || s.MinScore > maxScore || !inSteps(s.MinScore, 10) {
		return fmt.Errorf("stayStandard.minScore must be a review score out of %d, in tenths: 0 to %d", maxScore, maxScore)
	}
	if s.MinReviews < 0 {
		return errors.New("stayStandard.minReviews must be 0 or more")
	}
	return nil
}

// inSteps is whether x is a whole number of 1/per steps, such as 3.5 in halves (per 2).
func inSteps(x float64, per int) bool {
	scaled := x * float64(per)
	return math.Abs(scaled-math.Round(scaled)) < 1e-9
}

// coveredByAvoid is whether the avoid ranges, alone or together, leave no Day of w to depart on.
func coveredByAvoid(w model.Window, avoid []model.Avoid) bool {
	// Walk only w.From and the Day after each avoid range, so the walk is as long as avoid.
	d := w.From
	for {
		i := slices.IndexFunc(avoid, func(a model.Avoid) bool { return a.From <= d && d <= a.To })
		if i < 0 {
			return false
		}
		if avoid[i].To >= w.To {
			return true
		}
		d = avoid[i].To.AddDays(1)
	}
}

func checkRange(field string, from, to coremodel.Day) error {
	for _, d := range []coremodel.Day{from, to} {
		if parsed, err := coremodel.ParseDay(string(d)); err != nil || parsed != d {
			return fmt.Errorf("%s: %q isn't a date written YYYY-MM-DD", field, d)
		}
	}
	if from > to {
		return fmt.Errorf("%s: %s is after %s", field, from, to)
	}
	return nil
}

// checkParties needs a Companion for their Party only when the Parties are sent.
func checkParties(parties []model.Party, companion model.Companion, sent bool) error {
	if len(parties) == 0 || len(parties) > 2 {
		return errors.New("parties must be one or two: owner, with_companion or both")
	}
	for i, p := range parties {
		if slices.ContainsFunc(parties[:i], func(q model.Party) bool { return q.Key == p.Key }) {
			return fmt.Errorf("parties has %s twice", p.Key)
		}
		switch p.Key {
		case model.OwnerAlone:
			if p.Adults != 1 {
				return errors.New("the owner Party is the Owner alone: 1 adult")
			}
		case model.WithCompanion:
			if p.Adults < 2 || p.Adults > maxAdults {
				return fmt.Errorf("the with_companion Party is 2 to %d adults", maxAdults)
			}
			if sent && companion.Name == "" {
				return errors.New("there is no Companion in the settings yet: set companion.name with travel_save_settings first")
			}
		default:
			return fmt.Errorf("parties: %q must be owner or with_companion", p.Key)
		}
	}
	return nil
}
