package tests

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheWebAppListsTheMealsAsTheQuickListDoes(t *testing.T) {
	_, phone := signedInBrowser(t, wednesday)
	curry := phone.createMeal(mealJSON{Name: "Chicken curry", Kcal: 750, Store: ptr("nosh")})
	phone.createMeal(onigiri)
	phone.archiveMeal(phone.createMeal(mealJSON{Name: "Melon pan", Kcal: 400}))
	phone.mustLogEntry("2026-10-21", map[string]any{"mealId": curry, "servings": 1})

	got := get[[]mealJSON](phone, "/api/calories/meals/quick")
	if len(got) != 2 || got[0].ID != curry || got[1].Name != onigiri.Name {
		t.Errorf("GET /api/calories/meals/quick = %+v, want the Chicken curry, most logged, then the onigiri", got)
	}
}

func TestOneTapLogsAMeal(t *testing.T) {
	_, phone := signedInBrowser(t, wednesday)
	curry := phone.createMeal(mealJSON{Name: "Chicken curry", Kcal: 750, Store: ptr("nosh")})

	rec := phone.must(http.MethodPost, "/api/calories/days/2026-10-21/entries", map[string]any{"mealId": curry, "servings": 2}, http.StatusCreated)

	var answer struct {
		Entry entryJSON      `json:"entry"`
		Day   map[string]any `json:"day"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	if answer.Entry.ID == "" || answer.Entry.Name != "Chicken curry" || answer.Entry.Kcal != 1500 {
		t.Errorf("entry = %+v, want 2 servings of the Chicken curry", answer.Entry)
	}
	if answer.Day["consumedCalories"] != float64(1500) {
		t.Errorf("day = %+v, want 1500 kcal consumed", answer.Day)
	}
	if got := phone.entries("2026-10-21"); len(got) != 1 || got[0].ID != answer.Entry.ID {
		t.Errorf("entries = %+v, want the one logged", got)
	}
}

func TestOneTapRefusesWhatOnlyTheAssistantMayLog(t *testing.T) {
	_, phone := signedInBrowser(t, wednesday)
	curry := phone.createMeal(mealJSON{Name: "Chicken curry", Kcal: 750})
	gone := phone.createMeal(mealJSON{Name: "Melon pan", Kcal: 400})
	phone.archiveMeal(gone)

	for _, c := range []struct {
		name string
		day  string
		body any
		want int
	}{
		{"a one-off", "2026-10-21", map[string]any{"name": "Sushi", "kcalPerServing": 45, "servings": 12}, http.StatusBadRequest},
		{"saving a Meal", "2026-10-21", map[string]any{"mealId": curry, "servings": 1, "saveAsMeal": true}, http.StatusBadRequest},
		{"no Servings", "2026-10-21", map[string]any{"mealId": curry}, http.StatusBadRequest},
		{"too many Servings", "2026-10-21", map[string]any{"mealId": curry, "servings": 101}, http.StatusBadRequest},
		{"a bad Day", "21-10-2026", map[string]any{"mealId": curry, "servings": 1}, http.StatusBadRequest},
		{"no such Meal", "2026-10-21", map[string]any{"mealId": "0123456789abcdef01234567", "servings": 1}, http.StatusConflict},
		{"an archived Meal", "2026-10-21", map[string]any{"mealId": gone, "servings": 1}, http.StatusConflict},
		{"before the Editable Window", "2026-10-13", map[string]any{"mealId": curry, "servings": 1}, http.StatusConflict},
		{"a future Day", "2026-10-22", map[string]any{"mealId": curry, "servings": 1}, http.StatusConflict},
	} {
		if rec := phone.do(http.MethodPost, "/api/calories/days/"+c.day+"/entries", c.body); rec.Code != c.want {
			t.Errorf("%s: status = %d, body %q; want %d", c.name, rec.Code, rec.Body, c.want)
		}
	}
	for _, day := range []string{"2026-10-13", "2026-10-21", "2026-10-22"} {
		if got := phone.entries(day); len(got) != 0 {
			t.Errorf("entries on %s = %+v, want none logged", day, got)
		}
	}
}

// A page at another origin of the same site sends the Session cookie, and needs no preflight for plain text (ADR 0024).
func TestAnotherOriginLogsNothingWithTheOwnersSession(t *testing.T) {
	_, phone := signedInBrowser(t, wednesday)
	curry := phone.createMeal(mealJSON{Name: "Chicken curry", Kcal: 750})

	req := httptest.NewRequest(http.MethodPost, "/api/calories/days/2026-10-21/entries", strings.NewReader(`{"mealId":"`+curry+`","servings":1}`))
	req.Header.Set("Origin", "https://learning.example.com")
	req.Header.Set("Content-Type", "text/plain")
	req.AddCookie(phone.session)
	rec := httptest.NewRecorder()
	phone.nando.handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusForbidden)
	}
	if got := phone.entries("2026-10-21"); len(got) != 0 {
		t.Errorf("entries = %+v, want none", got)
	}
}
