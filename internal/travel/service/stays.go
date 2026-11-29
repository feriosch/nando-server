package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

// staysTools are what the FaresService offers Connectors about Stays (ADR
// 0016): recording them in a Fare Check, and reading them with their Trip
// Totals.
func (s *FaresService) staysTools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "travel_record_stays",
		Description: "Records Stays found in the Fare Check checkId, each for the dates of the Fare fareId, of a " +
			"Watching Trip that needs Stays: one property, in one room type and rate, for one room for the Fare's Party, " +
			"priced in JPY for the whole stay. sourceTotal is the source's own price and estimatedTotal the full cost, " +
			"with the taxes and resortFee you added, if any. Each Stay is kept or refused on its own: answers " +
			"{recorded: [{index, id}], refused: [{index, reason}]}, by place in the list sent.",
		InputSchema: json.RawMessage(recordStaysSchema),
		Handle:      s.recordStays,
	}, {
		Name: "travel_list_stays",
		Description: "The Stays for the Fare fareId, or for tripId's Party, that meet the Trip's Stay Standard today, " +
			"each with its tripTotal (the Fare's total plus the Stay's estimatedTotal), the cheapest Trip Total first, " +
			"as {stays: [...]}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"fareId":{"type":"string"},"tripId":{"type":"string"},` +
			`"party":{"type":"string","enum":["owner","with_companion"]}}}`),
		ReadOnly: true,
		Handle:   s.listStays,
	}}
}

// recordStaysSchema is the JSON Schema of travel_record_stays' arguments.
const recordStaysSchema = `{"type":"object","properties":{"checkId":{"type":"string"},"stays":{"type":"array","items":{"type":"object","properties":{` +
	`"fareId":{"type":"string","description":"The Fare whose dates the Stay is for."},` +
	`"source":{"type":"string","enum":["slicktrip","booking","expedia","other"]},` +
	`"propertyId":{"type":"string","description":"The property's ID at the source, to price it again."},` +
	`"propertyName":{"type":"string"},"area":{"type":"string"},` +
	`"stars":{"type":"number","description":"0 to 5."},` +
	`"score":{"type":"number","description":"The review score out of 10 (double a score out of 5)."},` +
	`"reviews":{"type":"integer"},` +
	`"roomType":{"type":"string"},"breakfastIncluded":{"type":"boolean"},` +
	`"freeCancellationUntil":{"type":["string","null"],"description":"RFC 3339, or null when it can't be cancelled for free."},` +
	`"extras":{"type":"array","items":{"type":"string"},"description":"The nice-to-haves it has."},` +
	`"checkIn":{"type":"string","description":"YYYY-MM-DD: the Day the outbound lands."},` +
	`"checkOut":{"type":"string","description":"YYYY-MM-DD: the Fare's returnDate."},` +
	`"sourceTotal":{"type":"integer","description":"JPY, for the stay, as the source shows it."},` +
	`"sourceIncludes":{"type":"string","enum":["yes","no","unclear"],"description":"Whether sourceTotal includes taxes."},` +
	`"estimatedTotal":{"type":"integer","description":"JPY, the full cost: sourceTotal plus taxes and resortFee when added."},` +
	`"taxes":{"type":["integer","null"],"description":"JPY of taxes you added, or null."},` +
	`"resortFee":{"type":["integer","null"],"description":"JPY of resort fees you added, for every night, or null."},` +
	`"bookingUrl":{"type":"string"}}}}},` +
	`"required":["checkId","stays"]}`

// recordStays records each Stay that fits its Fare and Trip, and says why it
// refused the others.
func (s *FaresService) recordStays(ctx context.Context, arguments json.RawMessage) (any, error) {
	var args struct {
		CheckID string           `json:"checkId"`
		Stays   []model.StayJSON `json:"stays"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return nil, errors.New("travel_record_stays' arguments don't fit its schema: " + err.Error())
	}
	check, err := s.openCheck(ctx, args.CheckID)
	if err != nil {
		return nil, err
	}
	answer := model.RecordedFaresJSON{Recorded: []model.RecordedFareJSON{}, Refused: []model.RefusedFareJSON{}}
	for i, j := range args.Stays {
		stay, reason, err := s.stayFrom(ctx, j)
		if err != nil {
			return nil, err
		}
		if reason != "" {
			answer.Refused = append(answer.Refused, model.RefusedFareJSON{Index: i, Reason: reason})
			continue
		}
		stay.CheckID, stay.FoundAt = check.ID, s.core.Now().UTC()
		id, err := s.stays.Insert(ctx, stay)
		if err != nil {
			return nil, err
		}
		answer.Recorded = append(answer.Recorded, model.RecordedFareJSON{Index: i, ID: id})
	}
	return answer, nil
}

// stayFrom is the Stay j describes, or why it can't be recorded.
func (s *FaresService) stayFrom(ctx context.Context, j model.StayJSON) (model.Stay, string, error) {
	fare, err := s.fares.Find(ctx, j.FareID)
	if errors.Is(err, coreutils.ErrNotFound) {
		return model.Stay{}, "there is no Fare " + j.FareID, nil
	}
	if err != nil {
		return model.Stay{}, "", err
	}
	trip, err := s.trips.Find(ctx, fare.TripID)
	if errors.Is(err, coreutils.ErrNotFound) {
		return model.Stay{}, "the Fare's Trip is deleted", nil
	}
	if err != nil {
		return model.Stay{}, "", err
	}
	if trip.Status != model.Watching {
		return model.Stay{}, "the Trip is " + string(trip.Status) + ": only a Watching Trip's Stays are recorded", nil
	}
	if reason := checkStayFields(j); reason != "" {
		return model.Stay{}, reason, nil
	}
	checkIn, checkOut := coremodel.Day(j.CheckIn), coremodel.Day(j.CheckOut)
	if err := checkRange("checkIn to checkOut", checkIn, checkOut); err != nil {
		return model.Stay{}, err.Error(), nil
	}
	if checkIn == checkOut {
		return model.Stay{}, "checkIn must be before checkOut: a Stay is at least one night", nil
	}
	var until *time.Time
	if j.FreeCancellationUntil != nil {
		t, err := time.Parse(time.RFC3339, *j.FreeCancellationUntil)
		if err != nil {
			return model.Stay{}, "freeCancellationUntil must be a time written as RFC 3339, or null", nil
		}
		t = t.UTC()
		until = &t
	}
	stay := model.Stay{
		FareID: fare.ID, TripID: fare.TripID, Party: fare.Party, Source: model.StaySource(j.Source),
		PropertyID: j.PropertyID, PropertyName: strings.TrimSpace(j.PropertyName), Area: j.Area,
		Stars: j.Stars, Score: j.Score, Reviews: j.Reviews, RoomType: j.RoomType, BreakfastIncluded: j.BreakfastIncluded,
		FreeCancellationUntil: until, Extras: orEmpty(j.Extras),
		CheckIn: checkIn, CheckOut: checkOut, Nights: nightsBetween(checkIn, checkOut), Currency: "JPY",
		SourceTotal: j.SourceTotal, SourceIncludes: model.SourceIncludes(j.SourceIncludes),
		EstimatedTotal: j.EstimatedTotal, Taxes: j.Taxes, ResortFee: j.ResortFee, BookingURL: j.BookingURL,
	}
	return stay, stayFits(stay, fare, trip), nil
}

// checkStayFields says what's wrong with the fields of j that don't depend
// on its Fare or Trip, or "" when nothing is.
func checkStayFields(j model.StayJSON) string {
	switch {
	case !slices.Contains(model.StaySources, model.StaySource(j.Source)):
		return "source must be slicktrip, booking, expedia or other"
	case strings.TrimSpace(j.PropertyName) == "":
		return "propertyName must name the property"
	case j.Stars < 0 || j.Stars > maxStars:
		return fmt.Sprintf("stars must be 0 to %d", maxStars)
	case j.Score < 0 || j.Score > maxScore:
		return fmt.Sprintf("score must be a review score out of %d (double a score out of 5)", maxScore)
	case j.Reviews < 0:
		return "reviews must be 0 or more"
	case j.SourceTotal <= 0:
		return "sourceTotal must be the source's price in JPY for the whole stay, more than 0"
	case !slices.Contains([]model.SourceIncludes{model.IncludesTaxes, model.ExcludesTaxes, model.UnclearIncludes}, model.SourceIncludes(j.SourceIncludes)):
		return "sourceIncludes must be yes, no or unclear: whether sourceTotal includes taxes"
	case j.Taxes != nil && *j.Taxes < 0:
		return "taxes must be the JPY of taxes added, 0 or more, or null"
	case j.ResortFee != nil && *j.ResortFee < 0:
		return "resortFee must be the JPY of resort fees added, 0 or more, or null"
	case j.EstimatedTotal < j.SourceTotal:
		return "estimatedTotal must be the full cost, at least sourceTotal"
	case j.BookingURL != "" && !strings.HasPrefix(j.BookingURL, "https://"):
		return "bookingUrl must be an https:// link"
	}
	return ""
}

// stayFits says why stay doesn't fit fare and trip as they are now, or ""
// when it does: the Trip needs Stays, its nights are the Fare's at the
// destination (checking in from the Day before the Fare departs to the Day
// after, and out on its returnDate), and it meets the Stay Standard.
// Recording refuses a Stay that doesn't fit, and the lists and stats leave
// out one that no longer does.
func stayFits(stay model.Stay, fare model.Fare, trip model.Trip) string {
	if !trip.Stays {
		return "the Trip doesn't need Stays: turn stays on with travel_save_trip first"
	}
	if stay.CheckOut != fare.ReturnDate {
		return "checkOut must be the Fare's returnDate, " + string(fare.ReturnDate)
	}
	if stay.CheckIn < fare.DepartDate.AddDays(-1) || stay.CheckIn > fare.DepartDate.AddDays(1) {
		return fmt.Sprintf("checkIn must be the Day the Fare's outbound lands: %s to %s", fare.DepartDate.AddDays(-1), fare.DepartDate.AddDays(1))
	}
	standard := trip.StayStandard
	if stay.Stars < standard.MinStars {
		return fmt.Sprintf("%g stars is below the Stay Standard's %g", stay.Stars, standard.MinStars)
	}
	if stay.Score < standard.MinScore {
		return fmt.Sprintf("a score of %g is below the Stay Standard's %g", stay.Score, standard.MinScore)
	}
	if stay.Reviews < standard.MinReviews {
		return fmt.Sprintf("%d reviews is fewer than the Stay Standard's %d", stay.Reviews, standard.MinReviews)
	}
	if standard.FreeCancellation && stay.FreeCancellationUntil == nil {
		return "the Stay Standard requires free cancellation"
	}
	return ""
}

// listStays answers the Stays of a Fare, or of a Trip's Party, that fit.
func (s *FaresService) listStays(ctx context.Context, arguments json.RawMessage) (any, error) {
	var args struct {
		FareID string `json:"fareId"`
		TripID string `json:"tripId"`
		Party  string `json:"party"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil || (args.FareID == "") == (args.TripID == "") {
		return nil, errors.New("give fareId, or tripId and party")
	}
	var stays []model.Stay
	if args.FareID != "" {
		fare, err := s.fares.Find(ctx, args.FareID)
		if errors.Is(err, coreutils.ErrNotFound) {
			return nil, errors.New("there is no Fare " + args.FareID)
		}
		if err != nil {
			return nil, err
		}
		if stays, err = s.stays.ListFare(ctx, fare.ID); err != nil {
			return nil, err
		}
	} else {
		trip, err := s.trips.Find(ctx, args.TripID)
		if errors.Is(err, coreutils.ErrNotFound) {
			return nil, errors.New("there is no Trip " + args.TripID)
		}
		if err != nil {
			return nil, err
		}
		party := model.PartyKey(args.Party)
		if !slices.ContainsFunc(trip.Parties, func(p model.Party) bool { return p.Key == party }) {
			return nil, fmt.Errorf("the Trip has no Party %q: give one of its parties", args.Party)
		}
		if stays, err = s.stays.ListTrip(ctx, trip.ID, party); err != nil {
			return nil, err
		}
	}
	totals, err := s.tripTotals(ctx, stays)
	if err != nil {
		return nil, err
	}
	list := make([]model.StayJSON, len(totals))
	for i, t := range totals {
		list[i] = t.Stay
	}
	return map[string][]model.StayJSON{"stays": list}, nil
}

// tripTotals are the Trip Totals stays make with their Fares, leaving out a
// Stay that no longer fits, the cheapest first.
func (s *FaresService) tripTotals(ctx context.Context, stays []model.Stay) ([]model.TripTotalJSON, error) {
	fares, trips := map[string]model.Fare{}, map[string]model.Trip{}
	totals := []model.TripTotalJSON{}
	for _, stay := range stays {
		// A Fare or Trip deleted meanwhile, as travel_delete_trip deletes
		// Fares before Stays, leaves its Stays out.
		fare, ok := fares[stay.FareID]
		if !ok {
			var err error
			fare, err = s.fares.Find(ctx, stay.FareID)
			if errors.Is(err, coreutils.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			fares[stay.FareID] = fare
		}
		trip, ok := trips[stay.TripID]
		if !ok {
			var err error
			trip, err = s.trips.Find(ctx, stay.TripID)
			if errors.Is(err, coreutils.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			trips[stay.TripID] = trip
		}
		if fitsTrip(fare, trip) != "" || stayFits(stay, fare, trip) != "" {
			continue
		}
		totals = append(totals, tripTotalOf(fare, stay))
	}
	slices.SortStableFunc(totals, func(a, b model.TripTotalJSON) int { return a.Total - b.Total })
	return totals, nil
}

// addTripTotals adds to stats what a Trip's Party's Trip Totals say, when the
// Trip needs Stays. Weeks run Monday to Sunday in the Owner Time Zone.
func (s *FaresService) addTripTotals(ctx context.Context, trip model.Trip, party model.PartyKey, stats *model.FareStatsJSON) error {
	totals, err := s.partyTripTotals(ctx, trip, party)
	if err != nil || totals == nil {
		return err
	}
	loc, err := s.core.OwnerTimeZone(ctx)
	if err != nil {
		return err
	}
	tripTotalStats(stats, totals, loc, s.core.Now())
	return nil
}

// partyTripTotals are a Trip's Party's Trip Totals, the cheapest first, or
// nil when the Trip doesn't need Stays.
func (s *FaresService) partyTripTotals(ctx context.Context, trip model.Trip, party model.PartyKey) ([]model.TripTotalJSON, error) {
	if !trip.Stays {
		return nil, nil
	}
	stays, err := s.stays.ListTrip(ctx, trip.ID, party)
	if err != nil {
		return nil, err
	}
	return s.tripTotals(ctx, stays)
}

// tripTotalStats adds to stats what totals, cheapest first, say at now.
func tripTotalStats(stats *model.FareStatsJSON, totals []model.TripTotalJSON, loc *time.Location, now time.Time) {
	thisWeek := coremodel.DayOf(now, loc).Week()
	lastWeek := thisWeek.AddDays(-7)
	byWeek := map[string]*model.TripTotalJSON{}
	// totals are cheapest first, so the first to fit each is its best.
	for i := range totals {
		total := &totals[i]
		if stats.LowestTripTotal == nil {
			stats.LowestTripTotal = total
		}
		found, _ := time.Parse(time.RFC3339, total.Stay.FoundAt)
		switch coremodel.DayOf(found, loc).Week() {
		case thisWeek:
			if stats.TripTotalThisWeek == nil {
				stats.TripTotalThisWeek = total
			}
		case lastWeek:
			if stats.TripTotalLastWeek == nil {
				stats.TripTotalLastWeek = total
			}
		}
		week := string(coremodel.Day(total.Fare.DepartDate).Week())
		if byWeek[week] == nil {
			byWeek[week] = total
		}
	}
	for i, w := range stats.ByWeek {
		stats.ByWeek[i].TripTotal = byWeek[w.Week]
	}
}

// bestTripTotalNow is the cheapest of totals, cheapest first, whose Fare and
// Stay were both found in the last 7 days before now, or nil.
func bestTripTotalNow(totals []model.TripTotalJSON, now time.Time) *model.TripTotalJSON {
	isCurrent := func(at string) bool {
		found, err := time.Parse(time.RFC3339, at)
		return err == nil && now.Sub(found) <= current
	}
	for i, t := range totals {
		if isCurrent(t.Fare.FoundAt) && isCurrent(t.Stay.FoundAt) {
			return &totals[i]
		}
	}
	return nil
}

// pageStays is how many Stays a top Fare shows on a Trip's page.
const pageStays = 3

// withStays is each of fares with its best Stays from totals, the cheapest
// first, each with its Trip Total with that Fare: null for each when totals
// is nil, as for a Trip without Stays. A top Fare stands for its itinerary,
// so it shows the Stays recorded for any Fare of the same itinerary, as one
// found again in a later check, and a room found again counts once, at its
// cheapest.
func withStays(fares []model.FareJSON, totals []model.TripTotalJSON) []model.TopFareJSON {
	top := make([]model.TopFareJSON, len(fares))
	for i, f := range fares {
		top[i].FareJSON = f
		if totals == nil {
			continue
		}
		key := itinerary(f)
		var candidates []model.StayJSON
		for _, t := range totals {
			if itinerary(t.Fare) == key {
				stay := t.Stay
				stay.TripTotal = f.Total + stay.EstimatedTotal
				candidates = append(candidates, stay)
			}
		}
		slices.SortStableFunc(candidates, func(a, b model.StayJSON) int { return a.EstimatedTotal - b.EstimatedTotal })
		top[i].Stays = []model.StayJSON{}
		shown := map[[2]string]bool{}
		for _, stay := range candidates {
			room := [2]string{stay.PropertyID, stay.RoomType}
			if len(top[i].Stays) < pageStays && !shown[room] {
				shown[room] = true
				top[i].Stays = append(top[i].Stays, stay)
			}
		}
	}
	return top
}

// hasTripTotal explains why fare can't have the lowest_trip_total reason, if
// it can't: its Trip needs Stays, and it has one that fits.
func (s *FaresService) hasTripTotal(ctx context.Context, fare model.Fare, trip model.Trip) error {
	if !trip.Stays {
		return errors.New("lowest_trip_total is only for a Trip with Stays")
	}
	stays, err := s.stays.ListFare(ctx, fare.ID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(stays, func(stay model.Stay) bool { return stayFits(stay, fare, trip) == "" }) {
		return errors.New("lowest_trip_total needs a Stay for the Fare that meets the Stay Standard: record one with travel_record_stays")
	}
	return nil
}

// tripTotalOf is the Trip Total fare and stay make.
func tripTotalOf(fare model.Fare, stay model.Stay) model.TripTotalJSON {
	total := fare.Total + stay.EstimatedTotal
	j := toStayJSON(stay)
	j.TripTotal = total
	return model.TripTotalJSON{Total: total, Fare: toFareJSON(fare), Stay: j}
}

func toStayJSON(s model.Stay) model.StayJSON {
	j := model.StayJSON{
		ID: s.ID, FareID: s.FareID, TripID: s.TripID, Party: string(s.Party), CheckID: s.CheckID,
		FoundAt: s.FoundAt.UTC().Format(time.RFC3339), Source: string(s.Source),
		PropertyID: s.PropertyID, PropertyName: s.PropertyName, Area: s.Area,
		Stars: s.Stars, Score: s.Score, Reviews: s.Reviews, RoomType: s.RoomType, BreakfastIncluded: s.BreakfastIncluded,
		Extras: orEmpty(s.Extras), CheckIn: string(s.CheckIn), CheckOut: string(s.CheckOut), Nights: s.Nights,
		Currency: s.Currency, SourceTotal: s.SourceTotal, SourceIncludes: string(s.SourceIncludes),
		EstimatedTotal: s.EstimatedTotal, Taxes: s.Taxes, ResortFee: s.ResortFee, Estimated: s.Estimated(),
		BookingURL: s.BookingURL,
	}
	if s.FreeCancellationUntil != nil {
		until := s.FreeCancellationUntil.UTC().Format(time.RFC3339)
		j.FreeCancellationUntil = &until
	}
	return j
}
