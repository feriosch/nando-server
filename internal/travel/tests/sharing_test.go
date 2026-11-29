package tests

import (
	"reflect"
	"strings"
	"testing"
)

// weeklyReviewJSON is when the Weekly Review starts and how long it lasts.
type weeklyReviewJSON struct {
	Time    string `json:"time"`
	Minutes int    `json:"minutes"`
}

// sharingSettingsJSON is the part of the Companion's settings about sharing.
type sharingSettingsJSON struct {
	Companion struct {
		Email          string           `json:"email"`
		SharedCalendar string           `json:"sharedCalendar"`
		DocsLanguage   string           `json:"docsLanguage"`
		WeeklyReview   weeklyReviewJSON `json:"weeklyReview"`
	} `json:"companion"`
}

func TestTheCompanionsSharingSettingsStartEmptyWithAnEveningReview(t *testing.T) {
	_, phone := signedInBrowser(t)

	got := callTool[sharingSettingsJSON](t, phone.tools(), "travel_get_settings", nil).Companion

	if got.Email != "" || got.SharedCalendar != "" || got.DocsLanguage != "" || got.WeeklyReview != (weeklyReviewJSON{Time: "20:00", Minutes: 60}) {
		t.Errorf("the Companion's sharing settings = %+v; want empty, with the Weekly Review at 20:00 for 60 minutes", got)
	}
}

func TestTheCompanionsSharingSettingsChangeOnlyAsSent(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()
	callTool[sharingSettingsJSON](t, session, "travel_save_settings", map[string]any{"companion": map[string]any{
		"email": " sam@example.com ", "sharedCalendar": "shared@example.com", "docsLanguage": "ja",
	}})

	got := callTool[sharingSettingsJSON](t, session, "travel_save_settings", map[string]any{"companion": map[string]any{
		"weeklyReview": map[string]any{"time": "19:30"},
	}}).Companion

	if got.Email != "sam@example.com" || got.SharedCalendar != "shared@example.com" || got.DocsLanguage != "ja" ||
		got.WeeklyReview != (weeklyReviewJSON{Time: "19:30", Minutes: 60}) {
		t.Errorf("the Companion's sharing settings = %+v; want the email, calendar and language kept, and the review at 19:30", got)
	}
}

func TestBadSharingSettingsAreRefused(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()

	for _, tc := range []struct {
		companion map[string]any
		want      string
	}{
		{map[string]any{"email": "not an email"}, "email"},
		{map[string]any{"docsLanguage": "Japanese"}, "docsLanguage"},
		{map[string]any{"docsLanguage": "en-US"}, "docsLanguage"},
		{map[string]any{"weeklyReview": map[string]any{"time": "20:15"}}, "weeklyReview.time"},
		{map[string]any{"weeklyReview": map[string]any{"minutes": 10}}, "weeklyReview.minutes"},
		{map[string]any{"weeklyReview": map[string]any{"minutes": 181}}, "weeklyReview.minutes"},
	} {
		why := toolError(t, session, "travel_save_settings", map[string]any{"companion": tc.companion})
		if !strings.Contains(why, tc.want) {
			t.Errorf("companion %v refused with %q; want it to name %s", tc.companion, why, tc.want)
		}
	}
	got := callTool[sharingSettingsJSON](t, session, "travel_get_settings", nil).Companion
	if got.Email != "" || got.WeeklyReview.Time != "20:00" {
		t.Errorf("after refusals the settings = %+v; want them unchanged", got)
	}
}

// tentativeDateJSON is a Tentative Date of a sharing Trip.
type tentativeDateJSON struct {
	DepartDate string `json:"departDate"`
	ReturnDate string `json:"returnDate"`
	DocID      string `json:"docId"`
	Status     string `json:"status"`
	AddedOn    string `json:"addedOn"`
}

// sharingJSON is a Trip's sharing with the Companion.
type sharingJSON struct {
	Enabled        bool                `json:"enabled"`
	FolderID       string              `json:"folderId"`
	RankingDocID   string              `json:"rankingDocId"`
	TentativeDates []tentativeDateJSON `json:"tentativeDates"`
}

// tripSharingJSON is the part of a Trip about sharing, as the Tools read it.
type tripSharingJSON struct {
	ID      string      `json:"id"`
	Sharing sharingJSON `json:"sharing"`
}

// sharingTrip is a new Trip for the Owner with the Companion, shared with
// them: a Companion who has an email and a shared calendar.
func sharingTrip(t *testing.T, phone *browser) tripJSON {
	t.Helper()
	callTool[sharingSettingsJSON](t, phone.tools(), "travel_save_settings", map[string]any{"companion": map[string]any{
		"name": "Sam", "email": "sam@example.com", "sharedCalendar": "shared@example.com",
	}})
	trip := newTrip(t, phone, map[string]any{"parties": []map[string]any{{"key": "with_companion", "adults": 2}}})
	callTool[tripSharingJSON](t, phone.tools(), "travel_save_trip", map[string]any{"id": trip.ID, "sharing": map[string]any{"enabled": true}})
	return trip
}

func TestATripSharesNothingUntilTheOwnerSaysSo(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := newTrip(t, phone, nil)

	got := callTool[tripSharingJSON](t, phone.tools(), "travel_get_trip", map[string]any{"id": trip.ID})

	if want := (sharingJSON{TentativeDates: []tentativeDateJSON{}}); !reflect.DeepEqual(got.Sharing, want) {
		t.Errorf("a new Trip's sharing = %+v; want %+v", got.Sharing, want)
	}
}

func TestATripsSharingChangesOnlyAsSent(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := sharingTrip(t, phone)
	session := phone.tools()
	callTool[tripSharingJSON](t, session, "travel_save_trip", map[string]any{
		"id": trip.ID, "sharing": map[string]any{"enabled": true, "folderId": "folder-1", "rankingDocId": "doc-1"},
	})

	got := callTool[tripSharingJSON](t, session, "travel_save_trip", map[string]any{"id": trip.ID, "sharing": map[string]any{"rankingDocId": "doc-2"}})

	if want := (sharingJSON{Enabled: true, FolderID: "folder-1", RankingDocID: "doc-2", TentativeDates: []tentativeDateJSON{}}); !reflect.DeepEqual(got.Sharing, want) {
		t.Errorf("sharing = %+v; want %+v", got.Sharing, want)
	}
}

func TestSharingNeedsTheCompanionsEmailASharedCalendarAndTheirParty(t *testing.T) {
	_, phone := signedInBrowser(t)
	session := phone.tools()
	alone := newTrip(t, phone, map[string]any{"name": "Alone"})
	callTool[sharingSettingsJSON](t, session, "travel_save_settings", map[string]any{"companion": map[string]any{"name": "Sam"}})
	together := newTrip(t, phone, map[string]any{"name": "Together", "parties": []map[string]any{{"key": "with_companion", "adults": 2}}})
	on := map[string]any{"enabled": true}

	if why := toolError(t, session, "travel_save_trip", map[string]any{"id": together.ID, "sharing": on}); !strings.Contains(why, "email") {
		t.Errorf("sharing without the Companion's email refused with %q; want it to name email", why)
	}
	callTool[sharingSettingsJSON](t, session, "travel_save_settings", map[string]any{"companion": map[string]any{"email": "sam@example.com"}})
	if why := toolError(t, session, "travel_save_trip", map[string]any{"id": together.ID, "sharing": on}); !strings.Contains(why, "sharedCalendar") {
		t.Errorf("sharing without a shared calendar refused with %q; want it to name sharedCalendar", why)
	}
	callTool[sharingSettingsJSON](t, session, "travel_save_settings", map[string]any{"companion": map[string]any{"sharedCalendar": "shared@example.com"}})
	if why := toolError(t, session, "travel_save_trip", map[string]any{"id": alone.ID, "sharing": on}); !strings.Contains(why, "with_companion") {
		t.Errorf("sharing a Trip without the Companion's Party refused with %q; want it to name with_companion", why)
	}
	callTool[tripSharingJSON](t, session, "travel_save_trip", map[string]any{"id": together.ID, "sharing": on})
}

func TestRemovingTheCompanionsPartyTurnsSharingOff(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := sharingTrip(t, phone)
	session := phone.tools()
	callTool[tripSharingJSON](t, session, "travel_save_trip", map[string]any{"id": trip.ID, "sharing": map[string]any{"enabled": true, "folderId": "folder-1"}})

	got := callTool[tripSharingJSON](t, session, "travel_save_trip", map[string]any{"id": trip.ID, "parties": []map[string]any{{"key": "owner", "adults": 1}}})

	if got.Sharing.Enabled || got.Sharing.FolderID != "folder-1" {
		t.Errorf("sharing after removing the Companion's Party = %+v; want it off, keeping its folder", got.Sharing)
	}
}

func TestATentativeDateIsAddedThenGetsItsDocAndIsBooked(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := sharingTrip(t, phone)
	session := phone.tools()

	added := callTool[tripSharingJSON](t, session, "travel_add_tentative_date", map[string]any{
		"tripId": trip.ID, "departDate": "2027-05-12", "returnDate": "2027-05-19",
	})
	withDoc := callTool[tripSharingJSON](t, session, "travel_update_tentative_date", map[string]any{
		"tripId": trip.ID, "departDate": "2027-05-12", "returnDate": "2027-05-19", "docId": "doc-9",
	})
	booked := callTool[tripSharingJSON](t, session, "travel_update_tentative_date", map[string]any{
		"tripId": trip.ID, "departDate": "2027-05-12", "returnDate": "2027-05-19", "status": "booked",
	})

	want := tentativeDateJSON{DepartDate: "2027-05-12", ReturnDate: "2027-05-19", Status: "open", AddedOn: "2026-11-22"}
	if !reflect.DeepEqual(added.Sharing.TentativeDates, []tentativeDateJSON{want}) {
		t.Errorf("added = %+v; want %+v", added.Sharing.TentativeDates, want)
	}
	want.DocID = "doc-9"
	if !reflect.DeepEqual(withDoc.Sharing.TentativeDates, []tentativeDateJSON{want}) {
		t.Errorf("with its Doc = %+v; want %+v", withDoc.Sharing.TentativeDates, want)
	}
	want.Status = "booked"
	if !reflect.DeepEqual(booked.Sharing.TentativeDates, []tentativeDateJSON{want}) {
		t.Errorf("booked = %+v; want %+v, its Doc kept", booked.Sharing.TentativeDates, want)
	}
}

func TestTentativeDatesAreForATripSharedWithTheCompanion(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := sharingTrip(t, phone)
	session := phone.tools()
	callTool[tripSharingJSON](t, session, "travel_save_trip", map[string]any{"id": trip.ID, "sharing": map[string]any{"enabled": false}})

	why := toolError(t, session, "travel_add_tentative_date", map[string]any{"tripId": trip.ID, "departDate": "2027-05-12", "returnDate": "2027-05-19"})

	if !strings.Contains(why, "sharing") {
		t.Errorf("a Tentative Date for a Trip that isn't shared refused with %q; want it to name sharing", why)
	}
}

func TestSavingATripKeepsItsTentativeDates(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := sharingTrip(t, phone)
	session := phone.tools()
	callTool[tripSharingJSON](t, session, "travel_add_tentative_date", map[string]any{"tripId": trip.ID, "departDate": "2027-05-12", "returnDate": "2027-05-19"})

	got := callTool[tripSharingJSON](t, session, "travel_save_trip", map[string]any{"id": trip.ID, "notes": "n", "sharing": map[string]any{"folderId": "folder-2"}})

	if len(got.Sharing.TentativeDates) != 1 || got.Sharing.FolderID != "folder-2" {
		t.Errorf("after a save, sharing = %+v; want the Tentative Date kept and the folder changed", got.Sharing)
	}
	read := callTool[tripSharingJSON](t, session, "travel_get_trip", map[string]any{"id": trip.ID})
	if len(read.Sharing.TentativeDates) != 1 || read.Sharing.FolderID != "folder-2" {
		t.Errorf("read back, sharing = %+v; want the Tentative Date kept and the folder changed", read.Sharing)
	}
}

func TestATentativeDateMustFitItsTripAndComeOnce(t *testing.T) {
	_, phone := signedInBrowser(t)
	trip := sharingTrip(t, phone)
	session := phone.tools()
	callTool[tripJSON](t, session, "travel_save_trip", map[string]any{"id": trip.ID, "avoid": []map[string]any{{"from": "2027-06-01", "to": "2027-06-03"}}})
	callTool[tripSharingJSON](t, session, "travel_add_tentative_date", map[string]any{"tripId": trip.ID, "departDate": "2027-05-12", "returnDate": "2027-05-19"})

	for _, tc := range []struct {
		depart, back, want string
	}{
		{"2027-05-12", "2027-05-19", "already"},
		{"2027-07-02", "2027-07-09", "window"},
		{"2027-05-12", "2027-05-14", "nights"},
		{"2027-05-28", "2027-06-04", "avoid"},
		{"2027-05-19", "2027-05-12", "returnDate"},
	} {
		why := toolError(t, session, "travel_add_tentative_date", map[string]any{"tripId": trip.ID, "departDate": tc.depart, "returnDate": tc.back})
		if !strings.Contains(why, tc.want) {
			t.Errorf("%s to %s refused with %q; want it to say %s", tc.depart, tc.back, why, tc.want)
		}
	}
	for _, tc := range []struct {
		args map[string]any
		want string
	}{
		{map[string]any{"departDate": "2027-05-12", "returnDate": "2027-05-19", "status": "maybe"}, "status"},
		{map[string]any{"departDate": "2027-05-13", "returnDate": "2027-05-20", "status": "dropped"}, "no Tentative Date"},
	} {
		tc.args["tripId"] = trip.ID
		if why := toolError(t, session, "travel_update_tentative_date", tc.args); !strings.Contains(why, tc.want) {
			t.Errorf("update %v refused with %q; want it to say %s", tc.args, why, tc.want)
		}
	}
}
