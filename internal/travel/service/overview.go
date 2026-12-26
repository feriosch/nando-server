package service

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

// OverviewService answers the web app, which only reads Travel (ADR 0013).
type OverviewService struct {
	trips    model.TripsRepository
	verdicts model.PriceVerdictsRepository
	stats    *FaresService
	settings *SettingsService
}

func NewOverview(trips model.TripsRepository, verdicts model.PriceVerdictsRepository,
	stats *FaresService, settings *SettingsService) *OverviewService {
	return &OverviewService{trips: trips, verdicts: verdicts, stats: stats, settings: settings}
}

func (s *OverviewService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/travel/trips", s.listTrips)
	mux.HandleFunc("GET /api/travel/trips/{id}", s.tripPage)
	mux.HandleFunc("GET /api/travel/cards", s.cards)
	mux.HandleFunc("GET /api/travel/settings", s.getSettings)
}

// pageVerdicts are per Party.
const pageVerdicts = 5

var allStatuses = []model.Status{model.Watching, model.Booked, model.Dropped}

func (s *OverviewService) listTrips(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	listed := s.trips.List(ctx, allStatuses)
	if listed.IsError() {
		coreutils.ServerError(w, listed.Error())
		return
	}
	trips := listed.MustGet()
	// By name already: Watching ones first, keeping that order.
	slices.SortStableFunc(trips, func(a, b model.Trip) int {
		return boolOrder(a.Status != model.Watching, b.Status != model.Watching)
	})
	list := model.TripsJSON{Trips: make([]model.TripSummaryJSON, len(trips))}
	for i, trip := range trips {
		summary := model.TripSummaryJSON{
			ID: trip.ID, Name: trip.Name, Origins: trip.Origins, Destinations: trip.Destinations,
			Status: string(trip.Status), Parties: make([]model.PartySummaryJSON, len(trip.Parties)),
		}
		for j, party := range trip.Parties {
			partySummary := s.partySummary(ctx, trip, party)
			if partySummary.IsError() {
				coreutils.ServerError(w, partySummary.Error())
				return
			}
			summary.Parties[j] = partySummary.MustGet()
		}
		list.Trips[i] = summary
	}
	coreutils.WriteJSON(w, http.StatusOK, list)
}

func boolOrder(a, b bool) int {
	switch {
	case a == b:
		return 0
	case !a:
		return -1
	}
	return 1
}

// partySummary is a Party's line in the list of Trips.
func (s *OverviewService) partySummary(ctx context.Context, trip model.Trip, party model.Party) mo.Result[model.PartySummaryJSON] {
	found := s.stats.stats(ctx, trip, party.Key)
	if found.IsError() {
		return mo.Err[model.PartySummaryJSON](found.Error())
	}
	stats := found.MustGet()
	summary := model.PartySummaryJSON{Key: string(party.Key), Adults: party.Adults, Best: bestNow(stats), TargetFare: targetFare(trip, party.Key)}
	if stats.BestThisWeek != nil && stats.BestLastWeek != nil {
		summary.SinceLastWeek = mo.Some(stats.BestThisWeek.PerPerson - stats.BestLastWeek.PerPerson)
	}
	verdicts := s.verdicts.List(ctx, trip.ID, party.Key, 1)
	if verdicts.IsError() {
		return mo.Err[model.PartySummaryJSON](verdicts.Error())
	}
	if len(verdicts.MustGet()) > 0 {
		summary.VerdictLevel = mo.Some(verdicts.MustGet()[0].Level)
	}
	best := s.bestTripTotal(ctx, trip, party.Key)
	if best.IsError() {
		return mo.Err[model.PartySummaryJSON](best.Error())
	}
	summary.BestTripTotal = best.MustGet()
	return mo.Ok(summary)
}

func (s *OverviewService) bestTripTotal(ctx context.Context, trip model.Trip, party model.PartyKey) mo.Result[mo.Option[model.TripTotalJSON]] {
	totals := s.stats.partyTripTotals(ctx, trip, party)
	if totals.IsError() {
		return mo.Err[mo.Option[model.TripTotalJSON]](totals.Error())
	}
	return mo.Ok(mo.PointerToOption(bestTripTotalNow(totals.MustGet(), s.stats.core.Now())))
}

// bestNow is the cheapest Fare found in the last 7 days.
func bestNow(stats model.FareStatsJSON) mo.Option[model.FareJSON] {
	if len(stats.Top) > 0 {
		return mo.Some(stats.Top[0])
	}
	return mo.None[model.FareJSON]()
}

func targetFare(trip model.Trip, party model.PartyKey) mo.Option[int] {
	if i := slices.IndexFunc(trip.TargetFares, func(t model.TargetFare) bool { return t.Party == party }); i >= 0 {
		return mo.Some(trip.TargetFares[i].PerPerson)
	}
	return mo.None[int]()
}

func (s *OverviewService) tripPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	found := s.trips.Find(ctx, r.PathValue("id"))
	if errors.Is(found.Error(), coreutils.ErrNotFound) {
		http.Error(w, "no such Trip", http.StatusNotFound)
		return
	}
	if found.IsError() {
		coreutils.ServerError(w, found.Error())
		return
	}
	trip := found.MustGet()
	page := model.TripPageJSON{Trip: toTripJSON(trip), Parties: make([]model.PartyPageJSON, len(trip.Parties))}
	for i, party := range trip.Parties {
		partyPage := s.partyPage(ctx, trip, party)
		if partyPage.IsError() {
			coreutils.ServerError(w, partyPage.Error())
			return
		}
		page.Parties[i] = partyPage.MustGet()
	}
	coreutils.WriteJSON(w, http.StatusOK, page)
}

func (s *OverviewService) partyPage(ctx context.Context, trip model.Trip, party model.Party) mo.Result[model.PartyPageJSON] {
	// One read of the Fares for the stats and the history, so both agree.
	found := s.stats.faresNow(ctx, trip, party.Key)
	if found.IsError() {
		return mo.Err[model.PartyPageJSON](found.Error())
	}
	fares, loc, now := found.MustGet().Fares, found.MustGet().Loc, found.MustGet().Now
	stats := statsOf(fares, loc, now)
	totals := s.stats.partyTripTotals(ctx, trip, party.Key)
	if totals.IsError() {
		return mo.Err[model.PartyPageJSON](totals.Error())
	}
	tripTotalStats(&stats, totals.MustGet(), loc, now)
	page := model.PartyPageJSON{
		Key: string(party.Key), Adults: party.Adults, History: []model.DayFareJSON{},
		ByWeek: stats.ByWeek, Top: withStays(stats.Top, totals.MustGet()), TargetFare: targetFare(trip, party.Key),
	}
	best := map[coremodel.Day]int{}
	// fares are cheapest first, so the first of each Day is its best.
	for _, f := range fares {
		day := coremodel.DayOf(f.FoundAt, loc)
		if _, ok := best[day]; !ok {
			best[day] = f.PerPerson
		}
		if page.BestSingleTicket.IsAbsent() && !f.SeparateTickets && now.Sub(f.FoundAt) <= current {
			page.BestSingleTicket = mo.Some(toFareJSON(f))
		}
	}
	for day, perPerson := range best {
		page.History = append(page.History, model.DayFareJSON{Day: string(day), PerPerson: perPerson})
	}
	slices.SortFunc(page.History, func(a, b model.DayFareJSON) int { return strings.Compare(a.Day, b.Day) })
	verdicts := s.verdicts.List(ctx, trip.ID, party.Key, pageVerdicts)
	if verdicts.IsError() {
		return mo.Err[model.PartyPageJSON](verdicts.Error())
	}
	page.Verdicts = make([]model.PriceVerdictJSON, len(verdicts.MustGet()))
	for i, v := range verdicts.MustGet() {
		page.Verdicts[i] = toPriceVerdictJSON(v)
	}
	return mo.Ok(page)
}

func (s *OverviewService) cards(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	trips := s.trips.List(ctx, []model.Status{model.Watching})
	if trips.IsError() {
		coreutils.ServerError(w, trips.Error())
		return
	}
	cards := model.CardsJSON{Cards: make([]model.HomeCardJSON, len(trips.MustGet()))}
	for i, trip := range trips.MustGet() {
		card := model.HomeCardJSON{TripID: trip.ID, Name: trip.Name}
		for _, party := range trip.Parties {
			stats := s.stats.stats(ctx, trip, party.Key)
			if stats.IsError() {
				coreutils.ServerError(w, stats.Error())
				return
			}
			best, ok := bestNow(stats.MustGet()).Get()
			if !ok || (card.PerPerson.IsPresent() && card.PerPerson.MustGet() <= best.PerPerson) {
				continue
			}
			card.Party, card.PerPerson, card.Trend = mo.Some(best.Party), mo.Some(best.PerPerson), trend(stats.MustGet())
			bestTotal := s.bestTripTotal(ctx, trip, party.Key)
			if bestTotal.IsError() {
				coreutils.ServerError(w, bestTotal.Error())
				return
			}
			card.BestTripTotal = bestTotal.MustGet()
		}
		cards.Cards[i] = card
	}
	coreutils.WriteJSON(w, http.StatusOK, cards)
}

// trend is down, flat or up since last week, None without a best both weeks.
func trend(stats model.FareStatsJSON) mo.Option[string] {
	if stats.BestThisWeek == nil || stats.BestLastWeek == nil {
		return mo.None[string]()
	}
	switch now, then := stats.BestThisWeek.PerPerson, stats.BestLastWeek.PerPerson; {
	case now < then:
		return mo.Some("down")
	case now > then:
		return mo.Some("up")
	}
	return mo.Some("flat")
}

func (s *OverviewService) getSettings(w http.ResponseWriter, r *http.Request) {
	settings := s.settings.savedOrDefault(r.Context())
	if settings.IsError() {
		coreutils.ServerError(w, settings.Error())
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, toSettingsJSON(settings.MustGet()))
}
