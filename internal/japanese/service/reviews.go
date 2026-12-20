package service

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
	"github.com/feriosch/nando-server/internal/japanese/utils"
)

const (
	// learnAhead is how early a learning Card is shown when nothing else is left, as Anki does.
	learnAhead = 20 * time.Minute
	// recentWords is how new a Word must be for its new Cards to come first.
	recentWords = 7 * 24 * time.Hour
)

// ReviewsService serves the Review screen and the Japanese Home Card (ADR 0018).
type ReviewsService struct {
	words model.WordsRepository
	// requests link a Leech to the Word Request asked for it.
	requests model.WordRequestsRepository
	cards    model.CardsRepository
	reviews  model.ReviewsRepository
	decks    model.DecksRepository
	settings *SettingsService
	core     coremodel.CoreService
}

func NewReviews(words model.WordsRepository, requests model.WordRequestsRepository, cards model.CardsRepository,
	reviews model.ReviewsRepository, decks model.DecksRepository, settings *SettingsService, core coremodel.CoreService) *ReviewsService {
	return &ReviewsService{words: words, requests: requests, cards: cards, reviews: reviews, decks: decks, settings: settings, core: core}
}

// scheduler is FSRS with its default parameters.
func scheduler(retention float64) *fsrs.FSRS {
	params := fsrs.DefaultParam()
	params.RequestRetention = retention
	return fsrs.NewFSRS(params)
}

func (s *ReviewsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/japanese/home-card", s.getHomeCard)
	mux.HandleFunc("GET /api/japanese/decks/{deck}/next", s.getNext)
	mux.HandleFunc("POST /api/japanese/cards/{id}/reviews", s.postReview)
	mux.HandleFunc("POST /api/japanese/decks/{deck}/undo", s.postUndo)
}

func deckIn(r *http.Request) (model.Deck, bool) {
	deck := model.Deck(r.PathValue("deck"))
	return deck, slices.Contains(model.Decks, deck)
}

func (s *ReviewsService) getNext(w http.ResponseWriter, r *http.Request) {
	deck, ok := deckIn(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.writeDeck(w, r, deck, http.StatusOK)
}

func (s *ReviewsService) writeDeck(w http.ResponseWriter, r *http.Request, deck model.Deck, status int) {
	body := s.deck(r.Context(), deck)
	if body.IsError() {
		coreutils.ServerError(w, body.Error())
		return
	}
	coreutils.WriteJSON(w, status, body.MustGet())
}

var grades = map[string]fsrs.Rating{"again": fsrs.Again, "hard": fsrs.Hard, "good": fsrs.Good, "easy": fsrs.Easy}

func (s *ReviewsService) postReview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Grade string `json:"grade"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "the body isn't a grade", http.StatusBadRequest)
		return
	}
	rating, ok := grades[body.Grade]
	if !ok {
		http.Error(w, `grade must be "again", "hard", "good" or "easy"`, http.StatusBadRequest)
		return
	}
	cardRes := s.cards.GetOneByID(ctx, r.PathValue("id"))
	if cardRes.IsError() {
		if errors.Is(cardRes.Error(), coreutils.ErrNotFound) {
			http.Error(w, "no such Card", http.StatusNotFound)
			return
		}
		coreutils.ServerError(w, cardRes.Error())
		return
	}
	card := cardRes.MustGet()
	word := s.words.GetOneWithCards(ctx, card.WordID)
	if word.IsError() {
		if errors.Is(word.Error(), coreutils.ErrNotFound) {
			http.Error(w, "no such Card: its Word isn't studied for the JLPT", http.StatusNotFound)
			return
		}
		coreutils.ServerError(w, word.Error())
		return
	}
	today := s.currentDay(ctx)
	if today.IsError() {
		coreutils.ServerError(w, today.Error())
		return
	}
	settings := s.settings.SavedOrDefault(ctx)
	if settings.IsError() {
		coreutils.ServerError(w, settings.Error())
		return
	}
	now := s.core.Now()
	info, err := scheduler(settings.MustGet().DesiredRetention).Next(card.Schedule, now, rating)
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	day := today.MustGet().day
	graded := card
	graded.Schedule = info.Card
	graded.Leech = card.Leech || model.BecomesLeech(card.Schedule.Lapses, info.Card.Lapses)
	if graded.FirstReviewDay == "" {
		graded.FirstReviewDay = day
	}
	// The Card first: if its Review fails after, only the history is lost, never the grade.
	saveRes := s.cards.Save(ctx, graded)
	if saveRes.IsError() {
		coreutils.ServerError(w, saveRes.Error())
		return
	}
	reviewID := s.reviews.Insert(ctx, model.Review{
		CardID: card.ID, Deck: card.Deck, Grade: rating, At: now, ReviewDay: day, Before: card,
	})
	if reviewID.IsError() {
		coreutils.ServerError(w, reviewID.Error())
		return
	}
	undoable := s.decks.SetUndoable(ctx, card.Deck, reviewID.MustGet())
	if undoable.IsError() {
		coreutils.ServerError(w, undoable.Error())
		return
	}
	s.writeDeck(w, r, card.Deck, http.StatusCreated)
}

func (s *ReviewsService) postUndo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	deck, ok := deckIn(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	reviewID := s.decks.GetUndoable(ctx, deck)
	if reviewID.IsError() {
		coreutils.ServerError(w, reviewID.Error())
		return
	}
	today := s.currentDay(ctx)
	if today.IsError() {
		coreutils.ServerError(w, today.Error())
		return
	}
	reviewRes := s.reviews.GetOneByID(ctx, reviewID.MustGet())
	if errors.Is(reviewRes.Error(), coreutils.ErrNotFound) || (reviewRes.IsOk() && reviewRes.MustGet().ReviewDay != today.MustGet().day) {
		http.Error(w, "nothing to undo: no grade this Review Day since the last Undo", http.StatusConflict)
		return
	}
	if reviewRes.IsError() {
		coreutils.ServerError(w, reviewRes.Error())
		return
	}
	review := reviewRes.MustGet()
	// Undo can unflag the Leech the grade made, but never flags again one Claude's improve has cleared since.
	current := s.cards.GetOneByID(ctx, review.Before.ID)
	if current.IsError() && !errors.Is(current.Error(), coreutils.ErrNotFound) {
		coreutils.ServerError(w, current.Error())
		return
	}
	if current.IsOk() {
		review.Before.Leech = review.Before.Leech && current.MustGet().Leech
	}
	saveRes := s.cards.Save(ctx, review.Before)
	if saveRes.IsError() {
		coreutils.ServerError(w, saveRes.Error())
		return
	}
	deletion := s.reviews.Delete(ctx, review.ID)
	if deletion.IsError() {
		coreutils.ServerError(w, deletion.Error())
		return
	}
	undoable := s.decks.SetUndoable(ctx, deck, "")
	if undoable.IsError() {
		coreutils.ServerError(w, undoable.Error())
		return
	}
	s.writeDeck(w, r, deck, http.StatusOK)
}

// reviewDay is a Review Day, "YYYY-MM-DD", and when it ends.
type reviewDay struct {
	day string
	end time.Time
}

func (s *ReviewsService) currentDay(ctx context.Context) mo.Result[reviewDay] {
	loc, err := s.core.OwnerTimeZone(ctx)
	if err != nil {
		return mo.Err[reviewDay](err)
	}
	day, end := utils.ReviewDay(s.core.Now(), loc)
	return mo.Ok(reviewDay{day: day, end: end})
}

// studiedCards first gives each Word studied for the JLPT that lacks one a new Card in each Deck.
func (s *ReviewsService) studiedCards(ctx context.Context) mo.Result[[]model.Card] {
	idsRes := s.words.GetIDsWithCards(ctx)
	if idsRes.IsError() {
		return mo.Err[[]model.Card](idsRes.Error())
	}
	allRes := s.cards.GetAll(ctx)
	if allRes.IsError() {
		return allRes
	}
	ids, all := idsRes.MustGet(), allRes.MustGet()
	type key struct {
		word string
		deck model.Deck
	}
	have := map[key]bool{}
	for _, card := range all {
		have[key{card.WordID, card.Deck}] = true
	}
	var missing []model.Card
	for _, id := range ids {
		for _, deck := range model.Decks {
			if !have[key{id, deck}] {
				missing = append(missing, model.Card{WordID: id, Deck: deck, Schedule: fsrs.NewCard(s.core.Now())})
			}
		}
	}
	if len(missing) > 0 {
		insertion := s.cards.InsertMany(ctx, missing)
		if insertion.IsError() {
			return mo.Err[[]model.Card](insertion.Error())
		}
		allRes = s.cards.GetAll(ctx)
		if allRes.IsError() {
			return allRes
		}
		all = allRes.MustGet()
	}
	studied := map[string]bool{}
	for _, id := range ids {
		studied[id] = true
	}
	return mo.Ok(slices.DeleteFunc(all, func(card model.Card) bool { return !studied[card.WordID] }))
}

// standing is how the Review Day stands now, for both Decks.
type standing struct {
	day      string
	end      time.Time
	now      time.Time
	settings model.Settings
	decks    map[model.Deck]deckStanding
	// seen are the Words whose Recognition Card has been reviewed: a Production Card is new only then.
	seen map[string]bool
}

type deckStanding struct {
	cards []model.Card
	model.HomeCardDeckJSON
}

func (s *ReviewsService) standing(ctx context.Context) mo.Result[standing] {
	today := s.currentDay(ctx)
	if today.IsError() {
		return mo.Err[standing](today.Error())
	}
	settingsRes := s.settings.SavedOrDefault(ctx)
	if settingsRes.IsError() {
		return mo.Err[standing](settingsRes.Error())
	}
	all := s.studiedCards(ctx)
	if all.IsError() {
		return mo.Err[standing](all.Error())
	}
	day, end, settings := today.MustGet().day, today.MustGet().end, settingsRes.MustGet()
	st := standing{day: day, end: end, now: s.core.Now(), settings: settings, decks: map[model.Deck]deckStanding{}, seen: map[string]bool{}}
	introduced := map[model.Deck]int{}
	for _, card := range all.MustGet() {
		if card.Deck == model.Recognition && card.Schedule.State != fsrs.New {
			st.seen[card.WordID] = true
		}
		d := st.decks[card.Deck]
		d.cards = append(d.cards, card)
		if card.FirstReviewDay == day {
			introduced[card.Deck]++
		}
		if card.Schedule.State != fsrs.New && card.Schedule.Due.Before(end) {
			d.Due++
		}
		st.decks[card.Deck] = d
	}
	for _, deck := range model.Decks {
		d := st.decks[deck]
		// No more than the Deck's limit, nor than the new Cards it can show.
		showable := 0
		for _, card := range d.cards {
			if showableNew(card, st.seen) {
				showable++
			}
		}
		d.NewLeft = min(max(0, settings.NewCards.Of(deck)-introduced[deck]), showable)
		reviewed := s.reviews.CountByDay(ctx, deck, day)
		if reviewed.IsError() {
			return mo.Err[standing](reviewed.Error())
		}
		d.Reviewed = reviewed.MustGet()
		st.decks[deck] = d
	}
	return mo.Ok(st)
}

func (s *ReviewsService) deck(ctx context.Context, deck model.Deck) mo.Result[model.DeckJSON] {
	stRes := s.standing(ctx)
	if stRes.IsError() {
		return mo.Err[model.DeckJSON](stRes.Error())
	}
	st := stRes.MustGet()
	d := st.decks[deck]
	body := model.DeckJSON{ReviewDay: st.day, Due: d.Due, NewLeft: d.NewLeft, Reviewed: d.Reviewed}
	next, nextAt := nextCard(d.cards, st.seen, d.NewLeft > 0, st.day, st.now, st.end)
	card, ok := next.Get()
	if !ok {
		body.NextAt = nextAt
		return mo.Ok(body)
	}
	j := s.cardJSON(ctx, card, st.now, st.settings.DesiredRetention)
	if j.IsError() {
		return mo.Err[model.DeckJSON](j.Error())
	}
	body.Card = mo.Some(j.MustGet())
	return mo.Ok(body)
}

func (s *ReviewsService) getHomeCard(w http.ResponseWriter, r *http.Request) {
	stRes := s.standing(r.Context())
	if stRes.IsError() {
		coreutils.ServerError(w, stRes.Error())
		return
	}
	st := stRes.MustGet()
	body := model.HomeCardJSON{ReviewDay: st.day, Decks: map[model.Deck]model.HomeCardDeckJSON{}}
	for _, deck := range model.Decks {
		body.Decks[deck] = st.decks[deck].HomeCardDeckJSON
	}
	coreutils.WriteJSON(w, http.StatusOK, body)
}

// nextCard is, in order: a learning Card due now, a review Card due this Review Day, a new Card while showNew, or a
// learning Card due within learnAhead. With none, nextAt is when the next learning Card is due, if later this Review
// Day.
func nextCard(cards []model.Card, seen map[string]bool, showNew bool, day string, now, end time.Time) (next mo.Option[model.Card], nextAt mo.Option[time.Time]) {
	var learning, review, fresh []model.Card
	for _, card := range cards {
		switch card.Schedule.State {
		case fsrs.Learning, fsrs.Relearning:
			learning = append(learning, card)
		case fsrs.Review:
			review = append(review, card)
		case fsrs.New:
			if showableNew(card, seen) {
				fresh = append(fresh, card)
			}
		}
	}
	byDue := func(a, b model.Card) int { return a.Schedule.Due.Compare(b.Schedule.Due) }
	slices.SortFunc(learning, byDue)
	slices.SortFunc(review, byDue)
	if len(learning) > 0 && !learning[0].Schedule.Due.After(now) {
		return mo.Some(learning[0]), nextAt
	}
	if len(review) > 0 && review[0].Schedule.Due.Before(end) {
		return mo.Some(review[0]), nextAt
	}
	if showNew && len(fresh) > 0 {
		slices.SortFunc(fresh, newCardOrder(day, now))
		return mo.Some(fresh[0]), nextAt
	}
	if len(learning) > 0 {
		due := learning[0].Schedule.Due
		if !due.After(now.Add(learnAhead)) {
			return mo.Some(learning[0]), nextAt
		}
		if due.Before(end) {
			return next, mo.Some(due)
		}
	}
	return next, nextAt
}

// showableNew is shared by standing's count and nextCard's pick, so that they agree.
func showableNew(card model.Card, seen map[string]bool) bool {
	return card.Schedule.State == fsrs.New && (card.Deck == model.Recognition || seen[card.WordID])
}

// newCardOrder puts the new Cards of recent Words first, oldest first, then the rest in a random order fixed for the
// Review Day.
func newCardOrder(day string, now time.Time) func(a, b model.Card) int {
	added := func(card model.Card) time.Time {
		id, err := bson.ObjectIDFromHex(card.WordID)
		if err != nil {
			return time.Time{}
		}
		return id.Timestamp()
	}
	// Not FNV: Cards inserted together have ids that differ only at the end, which it barely mixes into its high bits.
	shuffled := func(card model.Card) uint64 {
		sum := sha256.Sum256([]byte(day + "/" + card.ID))
		return binary.BigEndian.Uint64(sum[:8])
	}
	recent := func(card model.Card) bool { return now.Sub(added(card)) <= recentWords }
	return func(a, b model.Card) int {
		ra, rb := recent(a), recent(b)
		switch {
		case ra && rb:
			return cmp.Or(added(a).Compare(added(b)), strings.Compare(a.ID, b.ID))
		case ra:
			return -1
		case rb:
			return 1
		}
		return cmp.Or(cmp.Compare(shuffled(a), shuffled(b)), strings.Compare(a.ID, b.ID))
	}
}

var states = map[fsrs.State]string{fsrs.New: "new", fsrs.Learning: "learning", fsrs.Review: "review", fsrs.Relearning: "relearning"}

func (s *ReviewsService) cardJSON(ctx context.Context, card model.Card, now time.Time, retention float64) mo.Result[model.CardJSON] {
	word := s.words.GetOneWithCards(ctx, card.WordID)
	if word.IsError() {
		return mo.Err[model.CardJSON](word.Error())
	}
	preview, err := scheduler(retention).Repeat(card.Schedule, now)
	if err != nil {
		return mo.Err[model.CardJSON](err)
	}
	gradesJSON := map[string]model.GradeJSON{}
	for name, rating := range grades {
		due := preview[rating].Card.Due
		gradesJSON[name] = model.GradeJSON{Due: due, Label: intervalLabel(due.Sub(now))}
	}
	front, back := cardSides(word.MustGet(), card.Deck)
	j := model.CardJSON{
		ID: card.ID, WordID: card.WordID, Deck: card.Deck, State: states[card.Schedule.State],
		Grades: gradesJSON, Front: front, Back: back,
	}
	asked := s.requests.GetOpenImprove(ctx, card.WordID)
	if asked.IsError() && !errors.Is(asked.Error(), coreutils.ErrNotFound) {
		return mo.Err[model.CardJSON](asked.Error())
	}
	if asked.IsOk() && slices.Contains(asked.MustGet().Decks, card.Deck) {
		j.WordRequest = mo.Some(asked.MustGet().ID)
	}
	if card.Leech {
		j.Leech = mo.Some(model.LeechJSON{WordRequest: j.WordRequest})
	}
	return mo.Ok(j)
}

// intervalLabel is as Anki labels a grade's button: minutes, hours or days, then months of 30 days and years of 365
// to one decimal. A value that rounds up to the next unit is written in it: 59.6 minutes is "1h", not "60m".
func intervalLabel(d time.Duration) string {
	minutes := math.Round(d.Minutes())
	if minutes < 60 {
		return fmt.Sprintf("%dm", max(1, int(minutes)))
	}
	if hours := math.Round(d.Hours()); hours < 24 {
		return fmt.Sprintf("%dh", int(hours))
	}
	days := d.Hours() / 24
	if math.Round(days) < 30 {
		return fmt.Sprintf("%dd", int(math.Round(days)))
	}
	if months := math.Round(days/30*10) / 10; months < 12 && days < 365 {
		return oneDecimal(days/30) + "mo"
	}
	return oneDecimal(days/365) + "y"
}

// oneDecimal leaves out a trailing ".0".
func oneDecimal(x float64) string {
	return strconv.FormatFloat(math.Round(x*10)/10, 'f', -1, 64)
}
