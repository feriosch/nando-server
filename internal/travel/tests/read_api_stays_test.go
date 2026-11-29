package tests

import (
	"net/http"
	"testing"
)

// topFareJSON is a top Fare on a Trip's page, with its best Stays: null for
// a Trip without Stays.
type topFareJSON struct {
	ID    string     `json:"id"`
	Total int        `json:"total"`
	Stays []stayJSON `json:"stays"`
}

// staysPageJSON is the part of a Trip's page about Stays.
type staysPageJSON struct {
	Trip    tripStaysJSON `json:"trip"`
	Parties []struct {
		ByWeek []struct {
			Week      string         `json:"week"`
			TripTotal *tripTotalJSON `json:"tripTotal"`
		} `json:"byWeek"`
		Top []topFareJSON `json:"top"`
	} `json:"parties"`
}

// stayNames are the names of stays' properties, in order.
func stayNames(stays []stayJSON) []string {
	names := []string{}
	for _, s := range stays {
		names = append(names, s.PropertyName)
	}
	return names
}

func TestATripsPageShowsTripTotalsByWeekAndTheBestStaysOfEachTopFare(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := tripWithStays(t, phone, map[string]any{"minStars": 4})
	fares, checkID := record(t, phone, "weekly",
		fare(trip, "owner", "2027-05-12", "2027-05-19", 100000, nil),
		fare(trip, "owner", "2027-05-18", "2027-05-25", 120000, nil))
	early, late := fares.Recorded[0].ID, fares.Recorded[1].ID
	recordStays(t, phone, checkID,
		stay(early, "2027-05-12", "2027-05-19", 300000, map[string]any{"propertyName": "C"}),
		stay(early, "2027-05-12", "2027-05-19", 200000, map[string]any{"propertyName": "A"}),
		stay(early, "2027-05-12", "2027-05-19", 250000, map[string]any{"propertyName": "B"}),
		stay(early, "2027-05-12", "2027-05-19", 350000, map[string]any{"propertyName": "D"}),
		stay(late, "2027-05-18", "2027-05-25", 150000, map[string]any{"propertyName": "E", "stars": 4.5}))

	got := get[staysPageJSON](phone, "/api/travel/trips/"+trip.ID, http.StatusOK)

	if !got.Trip.Stays || got.Trip.StayStandard.MinStars != 4 {
		t.Errorf("the page's Trip = %+v; want stays on, with its Stay Standard", got.Trip)
	}
	p := got.Parties[0]
	weeks := map[string]int{}
	for _, w := range p.ByWeek {
		if w.TripTotal != nil {
			weeks[w.Week] = w.TripTotal.Total
		}
	}
	if weeks["2027-05-10"] != 300000 || weeks["2027-05-17"] != 270000 {
		t.Errorf("byWeek's Trip Totals = %v; want 2027-05-10 at 300000 and 2027-05-17 at 270000", weeks)
	}
	if len(p.Top) != 2 || p.Top[0].ID != early || p.Top[1].ID != late {
		t.Fatalf("top = %+v; want the two Fares, cheapest first", p.Top)
	}
	if names := stayNames(p.Top[0].Stays); len(names) != 3 || names[0] != "A" || names[1] != "B" || names[2] != "C" {
		t.Errorf("the first top Fare's Stays = %v; want its best 3, A, B, C", names)
	}
	if s := p.Top[1].Stays; len(s) != 1 || s[0].TripTotal != 270000 {
		t.Errorf("the second top Fare's Stays = %+v; want E with its Trip Total 270000", s)
	}

	callTool[tripStaysJSON](t, phone.tools(), "travel_save_trip", map[string]any{"id": trip.ID, "stayStandard": map[string]any{"minStars": 4.5}})
	raised := get[staysPageJSON](phone, "/api/travel/trips/"+trip.ID, http.StatusOK).Parties[0]
	if s := raised.Top[0].Stays; len(s) != 0 || s == nil {
		t.Errorf("with the bar raised, the first top Fare's Stays = %+v; want [] (none meets it)", s)
	}
}

func TestATripWithoutStaysShowsNoStaysOrTripTotals(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := newTrip(t, phone, nil)
	record(t, phone, "weekly", fare(trip, "owner", "2027-05-12", "2027-05-19", 100000, nil))

	got := get[staysPageJSON](phone, "/api/travel/trips/"+trip.ID, http.StatusOK).Parties[0]

	if got.ByWeek[0].TripTotal != nil || got.Top[0].Stays != nil {
		t.Errorf("page = %+v; want no Trip Totals and stays null", got)
	}
}

func TestTheListOfTripsAndTheHomeCardsShowTheBestTripTotalNow(t *testing.T) {
	n, phone := signedInBrowser(t)
	trip := tripWithStays(t, phone, nil)
	plain := newTrip(t, phone, map[string]any{"name": "No stays"})
	// Over a week ago, the lowest Trip Total ever, no longer current.
	n.clock.Set(today.AddDate(0, 0, -8))
	old, oldCheck := record(t, phone, "weekly", fare(trip, "owner", "2027-05-12", "2027-05-19", 100000, nil))
	recordStays(t, phone, oldCheck, stay(old.Recorded[0].ID, "2027-05-12", "2027-05-19", 100000, nil))
	n.clock.Set(today)
	now, nowCheck := record(t, phone, "weekly",
		fare(trip, "owner", "2027-05-18", "2027-05-25", 120000, nil),
		fare(plain, "owner", "2027-05-18", "2027-05-25", 90000, nil))
	recordStays(t, phone, nowCheck,
		stay(now.Recorded[0].ID, "2027-05-18", "2027-05-25", 260000, map[string]any{"propertyName": "Dearer"}),
		stay(now.Recorded[0].ID, "2027-05-18", "2027-05-25", 230000, map[string]any{"propertyName": "Cheaper"}))

	list := get[struct {
		Trips []struct {
			ID      string `json:"id"`
			Parties []struct {
				BestTripTotal *tripTotalJSON `json:"bestTripTotal"`
			} `json:"parties"`
		} `json:"trips"`
	}](phone, "/api/travel/trips", http.StatusOK)
	cards := get[struct {
		Cards []struct {
			TripID        string         `json:"tripId"`
			BestTripTotal *tripTotalJSON `json:"bestTripTotal"`
		} `json:"cards"`
	}](phone, "/api/travel/cards", http.StatusOK)

	best := map[string]*tripTotalJSON{}
	for _, trip := range list.Trips {
		best[trip.ID] = trip.Parties[0].BestTripTotal
	}
	if b := best[trip.ID]; b == nil || b.Total != 350000 || b.Stay.PropertyName != "Cheaper" || b.Fare.ID != now.Recorded[0].ID {
		t.Errorf("the Trip's bestTripTotal = %+v; want ¥350,000, Cheaper with its Fare, found this week", b)
	}
	if b := best[plain.ID]; b != nil {
		t.Errorf("the Trip without Stays has bestTripTotal %+v; want null", b)
	}
	card := map[string]*tripTotalJSON{}
	for _, c := range cards.Cards {
		card[c.TripID] = c.BestTripTotal
	}
	if c := card[trip.ID]; c == nil || c.Total != 350000 {
		t.Errorf("the Trip's card bestTripTotal = %+v; want ¥350,000", c)
	}
	if c := card[plain.ID]; c != nil {
		t.Errorf("the card without Stays has bestTripTotal %+v; want null", c)
	}
}
