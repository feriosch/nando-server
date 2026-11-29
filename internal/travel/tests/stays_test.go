package tests

import (
	"reflect"
	"strings"
	"testing"
)

// stayStandardJSON is the bar a Trip's Stays must meet.
type stayStandardJSON struct {
	MinStars         float64  `json:"minStars"`
	MinScore         float64  `json:"minScore"`
	MinReviews       int      `json:"minReviews"`
	FreeCancellation bool     `json:"freeCancellation"`
	Areas            string   `json:"areas"`
	PropertyTypes    string   `json:"propertyTypes"`
	MustHaves        []string `json:"mustHaves"`
	NiceToHaves      []string `json:"niceToHaves"`
}

// tripStaysJSON is the part of a Trip about Stays, as the Tools read it.
type tripStaysJSON struct {
	ID           string           `json:"id"`
	Stays        bool             `json:"stays"`
	StayStandard stayStandardJSON `json:"stayStandard"`
}

func TestATripNeedsNoStaysUntilTheOwnerSaysSo(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := newTrip(t, phone, nil)

	got := callTool[tripStaysJSON](t, phone.tools(), "travel_get_trip", map[string]any{"id": trip.ID})

	want := tripStaysJSON{ID: trip.ID, StayStandard: stayStandardJSON{MustHaves: []string{}, NiceToHaves: []string{}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("a new Trip = %+v; want %+v", got, want)
	}
}

func TestTheStayStandardChangesOnlyTheFieldsSent(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := newTrip(t, phone, nil)
	session := phone.tools()
	callTool[tripStaysJSON](t, session, "travel_save_trip", map[string]any{
		"id": trip.ID, "stays": true,
		"stayStandard": map[string]any{
			"minStars": 4, "minScore": 8.2, "minReviews": 1000, "freeCancellation": true,
			"areas": "by the beach", "propertyTypes": "hotels", "mustHaves": []string{"pool"}, "niceToHaves": []string{"sea view"},
		},
	})

	got := callTool[tripStaysJSON](t, session, "travel_save_trip", map[string]any{
		"id": trip.ID, "stayStandard": map[string]any{"minStars": 3.5, "niceToHaves": []string{"sea view", "breakfast"}},
	})

	want := tripStaysJSON{ID: trip.ID, Stays: true, StayStandard: stayStandardJSON{
		MinStars: 3.5, MinScore: 8.2, MinReviews: 1000, FreeCancellation: true,
		Areas: "by the beach", PropertyTypes: "hotels", MustHaves: []string{"pool"}, NiceToHaves: []string{"sea view", "breakfast"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("travel_save_trip = %+v; want %+v", got, want)
	}
	if read := callTool[tripStaysJSON](t, session, "travel_get_trip", map[string]any{"id": trip.ID}); !reflect.DeepEqual(read, want) {
		t.Errorf("travel_get_trip = %+v; want %+v", read, want)
	}
}

func TestAStayStandardOutOfRangeIsRefused(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := newTrip(t, phone, nil)
	session := phone.tools()

	for _, tc := range []struct {
		standard map[string]any
		want     string
	}{
		{map[string]any{"minStars": 5.5}, "minStars"},
		{map[string]any{"minStars": 3.7}, "minStars"},
		{map[string]any{"minScore": 10.5}, "minScore"},
		{map[string]any{"minScore": 8.25}, "minScore"},
		{map[string]any{"minScore": -1}, "minScore"},
		{map[string]any{"minReviews": -1}, "minReviews"},
	} {
		why := toolError(t, session, "travel_save_trip", map[string]any{"id": trip.ID, "stayStandard": tc.standard})
		if !strings.Contains(why, tc.want) {
			t.Errorf("stayStandard %v refused with %q; want it to name %s", tc.standard, why, tc.want)
		}
	}
	got := callTool[tripStaysJSON](t, session, "travel_get_trip", map[string]any{"id": trip.ID})
	if got.StayStandard.MinStars != 0 || got.StayStandard.MinScore != 0 {
		t.Errorf("after refusals the Stay Standard = %+v; want it unchanged", got.StayStandard)
	}
}

// stayJSON is a Stay as the Tools answer it.
type stayJSON struct {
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
	TripTotal             int      `json:"tripTotal"`
}

// staysJSON is what travel_list_stays answers.
type staysJSON struct {
	Stays []stayJSON `json:"stays"`
}

// tripWithStays is a new Trip that needs Stays, with the fields of standard
// as its Stay Standard.
func tripWithStays(t *testing.T, phone *browser, standard map[string]any) tripJSON {
	t.Helper()
	return newTrip(t, phone, map[string]any{"stays": true, "stayStandard": standard})
}

// stay is a made-up Stay for the Fare fareID, leaving depart and back back,
// at estimated in all, with the fields of more over it.
func stay(fareID, depart, back string, estimated int, more map[string]any) map[string]any {
	s := map[string]any{
		"fareId": fareID, "source": "slicktrip", "propertyId": "p1", "propertyName": "Hotel One", "area": "by the beach",
		"stars": 4, "score": 8.5, "reviews": 2000, "roomType": "Standard King", "breakfastIncluded": false,
		"freeCancellationUntil": "2027-05-05T23:59:00Z", "extras": []string{},
		"checkIn": depart, "checkOut": back, "sourceTotal": estimated, "sourceIncludes": "yes", "estimatedTotal": estimated,
		"bookingUrl": "https://stays.example.com/1",
	}
	for k, v := range more {
		s[k] = v
	}
	return s
}

// recordStays records stays in the Fare Check checkID.
func recordStays(t *testing.T, phone *browser, checkID string, stays ...map[string]any) recordedJSON {
	t.Helper()
	return callTool[recordedJSON](t, phone.tools(), "travel_record_stays", map[string]any{"checkId": checkID, "stays": stays})
}

// staysOf is travel_list_stays for the Fare fareID.
func staysOf(t *testing.T, phone *browser, fareID string) []stayJSON {
	t.Helper()
	return callTool[staysJSON](t, phone.tools(), "travel_list_stays", map[string]any{"fareId": fareID}).Stays
}

func TestAStayIsRecordedForAFaresDatesAndMakesItsTripTotal(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := tripWithStays(t, phone, map[string]any{"minStars": 4, "minScore": 8, "minReviews": 500, "freeCancellation": true})
	fares, checkID := record(t, phone, "weekly", fare(trip, "owner", "2027-05-12", "2027-05-19", 112000, nil))
	fareID := fares.Recorded[0].ID

	got := recordStays(t, phone, checkID, stay(fareID, "2027-05-12", "2027-05-19", 0, map[string]any{
		"sourceTotal": 200000, "sourceIncludes": "no", "estimatedTotal": 260000, "taxes": 37000, "resortFee": 23000,
		"extras": []string{"sea view"},
	}))

	if len(got.Recorded) != 1 || len(got.Refused) != 0 {
		t.Fatalf("travel_record_stays = %+v; want the one Stay recorded", got)
	}
	taxes, fee, until := 37000, 23000, "2027-05-05T23:59:00Z"
	want := []stayJSON{{
		ID: got.Recorded[0].ID, FareID: fareID, TripID: trip.ID, Party: "owner", CheckID: checkID,
		FoundAt: "2026-11-22T12:00:00Z", Source: "slicktrip", PropertyID: "p1", PropertyName: "Hotel One", Area: "by the beach",
		Stars: 4, Score: 8.5, Reviews: 2000, RoomType: "Standard King", FreeCancellationUntil: &until, Extras: []string{"sea view"},
		CheckIn: "2027-05-12", CheckOut: "2027-05-19", Nights: 7, Currency: "JPY",
		SourceTotal: 200000, SourceIncludes: "no", EstimatedTotal: 260000, Taxes: &taxes, ResortFee: &fee, Estimated: true,
		BookingURL: "https://stays.example.com/1", TripTotal: 372000,
	}}
	if list := staysOf(t, phone, fareID); !reflect.DeepEqual(list, want) {
		t.Errorf("travel_list_stays = %+v; want %+v", list, want)
	}
}

func TestEachStayThatDoesntFitItsFareOrStayStandardIsRefusedWithWhyAndTheRestAreKept(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := tripWithStays(t, phone, map[string]any{"minStars": 4, "minScore": 8.2, "minReviews": 1000, "freeCancellation": true})
	plain := newTrip(t, phone, map[string]any{"name": "No stays"})
	fares, checkID := record(t, phone, "weekly",
		fare(trip, "owner", "2027-05-12", "2027-05-19", 112000, nil),
		fare(plain, "owner", "2027-05-12", "2027-05-19", 112000, nil))
	fareID, plainFareID := fares.Recorded[0].ID, fares.Recorded[1].ID
	ok := func(more map[string]any) map[string]any {
		return stay(fareID, "2027-05-12", "2027-05-19", 250000, more)
	}

	cases := []struct {
		stay map[string]any
		want string
	}{
		{stay(plainFareID, "2027-05-12", "2027-05-19", 250000, nil), "doesn't need Stays"},
		{ok(map[string]any{"fareId": "no-such-fare"}), "no Fare"},
		{ok(map[string]any{"checkOut": "2027-05-18"}), "checkOut"},
		{ok(map[string]any{"checkIn": "2027-05-14"}), "checkIn"},
		{ok(map[string]any{"checkIn": "2027-05-10"}), "checkIn"},
		{ok(map[string]any{"stars": 3.5}), "stars"},
		{ok(map[string]any{"score": 8.1}), "score"},
		{ok(map[string]any{"reviews": 999}), "reviews"},
		{ok(map[string]any{"freeCancellationUntil": nil}), "free cancellation"},
		{ok(map[string]any{"estimatedTotal": 240000}), "estimatedTotal"},
		{ok(map[string]any{"sourceTotal": 0, "estimatedTotal": 0}), "sourceTotal"},
		{ok(map[string]any{"source": "airbnb"}), "source"},
		{ok(map[string]any{"sourceIncludes": "maybe"}), "sourceIncludes"},
		{ok(map[string]any{"bookingUrl": "http://stays.example.com/1"}), "bookingUrl"},
		{ok(map[string]any{"propertyName": " "}), "propertyName"},
		{ok(map[string]any{"taxes": -1}), "taxes"},
	}
	stays := []map[string]any{ok(nil), ok(map[string]any{"checkIn": "2027-05-11"}), ok(map[string]any{"checkIn": "2027-05-13"})}
	for _, c := range cases {
		stays = append(stays, c.stay)
	}

	got := recordStays(t, phone, checkID, stays...)

	if len(got.Recorded) != 3 {
		t.Errorf("recorded %+v; want the first three Stays, which fit", got.Recorded)
	}
	if len(got.Refused) != len(cases) {
		t.Fatalf("refused %+v; want each of the %d that don't fit", got.Refused, len(cases))
	}
	for i, r := range got.Refused {
		if r.Index != i+3 || !strings.Contains(r.Reason, cases[i].want) {
			t.Errorf("refused %d: %q; want Stay %d refused naming %q", r.Index, r.Reason, i+3, cases[i].want)
		}
	}
	if list := staysOf(t, phone, fareID); len(list) != 3 {
		t.Errorf("travel_list_stays has %d Stays; want the 3 recorded", len(list))
	}
}

func TestAStayWithoutFreeCancellationIsKeptWhenTheStayStandardDoesntRequireIt(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := tripWithStays(t, phone, map[string]any{"minStars": 4})
	fares, checkID := record(t, phone, "weekly", fare(trip, "owner", "2027-05-12", "2027-05-19", 112000, nil))

	got := recordStays(t, phone, checkID, stay(fares.Recorded[0].ID, "2027-05-12", "2027-05-19", 250000, map[string]any{"freeCancellationUntil": nil}))

	if len(got.Recorded) != 1 {
		t.Errorf("travel_record_stays = %+v; want the Stay kept", got)
	}
}

func TestAStayLeavesTheListOnceItNoLongerFitsUntilItFitsAgain(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := tripWithStays(t, phone, map[string]any{"minStars": 4})
	fares, checkID := record(t, phone, "weekly", fare(trip, "owner", "2027-05-12", "2027-05-19", 112000, nil))
	fareID := fares.Recorded[0].ID
	recordStays(t, phone, checkID,
		stay(fareID, "2027-05-12", "2027-05-19", 250000, map[string]any{"stars": 4, "propertyName": "Four"}),
		stay(fareID, "2027-05-12", "2027-05-19", 300000, map[string]any{"stars": 4.5, "propertyName": "Four and a half"}))
	session := phone.tools()
	names := func() []string {
		var got []string
		for _, s := range staysOf(t, phone, fareID) {
			got = append(got, s.PropertyName)
		}
		return got
	}
	check := func(when string, want ...string) {
		t.Helper()
		if got := names(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: travel_list_stays = %v; want %v", when, got, want)
		}
	}

	check("at first", "Four", "Four and a half")
	callTool[tripStaysJSON](t, session, "travel_save_trip", map[string]any{"id": trip.ID, "stayStandard": map[string]any{"minStars": 4.5}})
	check("with the bar raised", "Four and a half")
	callTool[tripStaysJSON](t, session, "travel_save_trip", map[string]any{"id": trip.ID, "stays": false})
	check("with stays off")
	byTrip := callTool[staysJSON](t, session, "travel_list_stays", map[string]any{"tripId": trip.ID, "party": "owner"}).Stays
	if len(byTrip) != 0 {
		t.Errorf("with stays off, the Trip's Stays = %+v; want none", byTrip)
	}
	callTool[tripStaysJSON](t, session, "travel_save_trip", map[string]any{"id": trip.ID, "stays": true, "stayStandard": map[string]any{"minStars": 4}})
	check("back as it was", "Four", "Four and a half")
	callTool[tripJSON](t, session, "travel_save_trip", map[string]any{"id": trip.ID, "nights": map[string]any{"min": 8, "max": 9}})
	check("once its Fare no longer fits")
}

// tripTotalJSON is a Trip Total as travel_fare_stats answers it.
type tripTotalJSON struct {
	Total int      `json:"total"`
	Fare  fareJSON `json:"fare"`
	Stay  stayJSON `json:"stay"`
}

// tripTotalStatsJSON is the part of travel_fare_stats about Trip Totals.
type tripTotalStatsJSON struct {
	LowestTripTotal   *tripTotalJSON `json:"lowestTripTotal"`
	TripTotalThisWeek *tripTotalJSON `json:"tripTotalThisWeek"`
	TripTotalLastWeek *tripTotalJSON `json:"tripTotalLastWeek"`
	ByWeek            []struct {
		Week      string         `json:"week"`
		Fare      fareJSON       `json:"fare"`
		TripTotal *tripTotalJSON `json:"tripTotal"`
	} `json:"byWeek"`
}

func TestFareStatsSayTheLowestTripTotalTheBestOfEachWeekAndPerDepartureWeek(t *testing.T) {
	n, phone := signedInBrowser(t)
	trip := tripWithStays(t, phone, nil)
	// Last week: a cheap Fare with a dear Stay, departing the week of 10 May.
	n.clock.Set(today.AddDate(0, 0, -7))
	early, earlyCheck := record(t, phone, "weekly", fare(trip, "owner", "2027-05-12", "2027-05-19", 100000, nil))
	recordStays(t, phone, earlyCheck, stay(early.Recorded[0].ID, "2027-05-12", "2027-05-19", 300000, map[string]any{"propertyName": "Dear"}))
	// This week: a dearer Fare with a cheap Stay, departing the week of 17
	// May, which makes the lowest Trip Total, and the cheap Fare again with
	// no Stay.
	n.clock.Set(today)
	late, lateCheck := record(t, phone, "weekly",
		fare(trip, "owner", "2027-05-18", "2027-05-25", 150000, nil),
		fare(trip, "owner", "2027-05-13", "2027-05-20", 90000, nil))
	recordStays(t, phone, lateCheck,
		stay(late.Recorded[0].ID, "2027-05-18", "2027-05-25", 200000, map[string]any{"propertyName": "Cheap"}),
		stay(late.Recorded[0].ID, "2027-05-18", "2027-05-25", 260000, map[string]any{"propertyName": "Middle"}))

	got := callTool[tripTotalStatsJSON](t, phone.tools(), "travel_fare_stats", map[string]any{"tripId": trip.ID, "party": "owner"})

	if got.LowestTripTotal == nil || got.LowestTripTotal.Total != 350000 || got.LowestTripTotal.Stay.PropertyName != "Cheap" ||
		got.LowestTripTotal.Fare.ID != late.Recorded[0].ID {
		t.Errorf("lowestTripTotal = %+v; want ¥350,000 with Cheap and its Fare", got.LowestTripTotal)
	}
	if got.TripTotalThisWeek == nil || got.TripTotalThisWeek.Total != 350000 {
		t.Errorf("tripTotalThisWeek = %+v; want ¥350,000", got.TripTotalThisWeek)
	}
	if got.TripTotalLastWeek == nil || got.TripTotalLastWeek.Total != 400000 {
		t.Errorf("tripTotalLastWeek = %+v; want ¥400,000", got.TripTotalLastWeek)
	}
	weeks := map[string]int{}
	for _, w := range got.ByWeek {
		if w.TripTotal != nil {
			weeks[w.Week] = w.TripTotal.Total
		}
	}
	if want := map[string]int{"2027-05-10": 400000, "2027-05-17": 350000}; !reflect.DeepEqual(weeks, want) {
		t.Errorf("byWeek's Trip Totals = %v; want %v", weeks, want)
	}
}

func TestATripWithoutStaysHasNoTripTotals(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := newTrip(t, phone, nil)
	record(t, phone, "weekly", fare(trip, "owner", "2027-05-12", "2027-05-19", 100000, nil))

	got := callTool[tripTotalStatsJSON](t, phone.tools(), "travel_fare_stats", map[string]any{"tripId": trip.ID, "party": "owner"})

	if got.LowestTripTotal != nil || got.TripTotalThisWeek != nil || got.TripTotalLastWeek != nil || got.ByWeek[0].TripTotal != nil {
		t.Errorf("travel_fare_stats = %+v; want no Trip Totals", got)
	}
}

func TestTheLowestTripTotalIsAReasonForAFareAlertOnlyWhereItCanHold(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := tripWithStays(t, phone, nil)
	plain := newTrip(t, phone, map[string]any{"name": "No stays"})
	fares, checkID := record(t, phone, "daily",
		fare(trip, "owner", "2027-05-12", "2027-05-19", 100000, nil),
		fare(trip, "owner", "2027-05-13", "2027-05-20", 100000, nil),
		fare(plain, "owner", "2027-05-12", "2027-05-19", 100000, nil))
	withStay, withoutStay, noStays := fares.Recorded[0].ID, fares.Recorded[1].ID, fares.Recorded[2].ID
	recordStays(t, phone, checkID, stay(withStay, "2027-05-12", "2027-05-19", 250000, nil))
	session := phone.tools()
	reasons := []string{"lowest_seen", "lowest_trip_total"}

	got := callTool[fareAlertJSON](t, session, "travel_record_fare_alert", map[string]any{"fareId": withStay, "reasons": reasons})

	if !reflect.DeepEqual(got.Reasons, reasons) {
		t.Errorf("the alert's reasons = %v; want %v", got.Reasons, reasons)
	}
	for _, fareID := range []string{withoutStay, noStays} {
		if why := toolError(t, session, "travel_record_fare_alert", map[string]any{"fareId": fareID, "reasons": reasons}); !strings.Contains(why, "lowest_trip_total") {
			t.Errorf("lowest_trip_total for a Fare without a Stay refused with %q; want it to name the reason", why)
		}
	}
}

func TestATripsStaysAreListedForOneOfItsPartiesCheapestTripTotalFirst(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := tripWithStays(t, phone, nil)
	fares, checkID := record(t, phone, "weekly",
		fare(trip, "owner", "2027-05-12", "2027-05-19", 150000, nil),
		fare(trip, "owner", "2027-05-18", "2027-05-25", 90000, nil))
	recordStays(t, phone, checkID,
		stay(fares.Recorded[0].ID, "2027-05-12", "2027-05-19", 200000, map[string]any{"propertyName": "Cheaper stay, dearer Fare"}),
		stay(fares.Recorded[1].ID, "2027-05-18", "2027-05-25", 230000, map[string]any{"propertyName": "Dearer stay, cheaper Fare"}))
	session := phone.tools()

	got := callTool[staysJSON](t, session, "travel_list_stays", map[string]any{"tripId": trip.ID, "party": "owner"}).Stays

	if len(got) != 2 || got[0].TripTotal != 320000 || got[1].TripTotal != 350000 {
		t.Errorf("travel_list_stays = %+v; want ¥320,000 then ¥350,000", got)
	}
	for _, party := range []any{"with_companion", nil} {
		args := map[string]any{"tripId": trip.ID}
		if party != nil {
			args["party"] = party
		}
		if why := toolError(t, session, "travel_list_stays", args); !strings.Contains(why, "Party") {
			t.Errorf("party %v refused with %q; want it to name the Party", party, why)
		}
	}
}

func TestAStayOfNoNightsIsRefused(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := tripWithStays(t, phone, nil)
	callTool[tripJSON](t, phone.tools(), "travel_save_trip", map[string]any{"id": trip.ID, "nights": map[string]any{"min": 1, "max": 9}})
	fares, checkID := record(t, phone, "weekly", fare(trip, "owner", "2027-05-12", "2027-05-13", 100000, nil))

	got := recordStays(t, phone, checkID, stay(fares.Recorded[0].ID, "2027-05-13", "2027-05-13", 30000, nil))

	if len(got.Refused) != 1 || !strings.Contains(got.Refused[0].Reason, "checkIn") {
		t.Errorf("travel_record_stays = %+v; want the Stay of no nights refused naming checkIn", got)
	}
}
