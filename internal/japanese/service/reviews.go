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
	"go.mongodb.org/mongo-driver/v2/bson"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
	"github.com/feriosch/nando-server/internal/japanese/utils"
)

const (
	// learnAhead is how early a learning Card is shown when nothing else is
	// left, as Anki does.
	learnAhead = 20 * time.Minute
	// recentWords is how new a Word must be for its new Cards to come first.
	recentWords = 7 * 24 * time.Hour
)

// ReviewsService serves the Review screen: each Deck's next Card, grading it
// and undoing the last grade, and the Japanese Home Card (ADR 0018). It reads
// which Words have Cards from Words, asks the SettingsService for each Deck's
// new-card limit and the desired retention, and asks Core for the time and
// the Owner Time Zone, to know the Review Day.
type ReviewsService struct {
	words model.WordsRepository
	// requests are the Word Requests, to link a Leech to the one asked for it.
	requests model.WordRequestsRepository
	cards    model.CardsRepository
	reviews  model.ReviewsRepository
	decks    model.DecksRepository
	settings *SettingsService
	core     coremodel.CoreService
}

// NewReviews returns the ReviewsService.
func NewReviews(words model.WordsRepository, requests model.WordRequestsRepository, cards model.CardsRepository,
	reviews model.ReviewsRepository, decks model.DecksRepository, settings *SettingsService, core coremodel.CoreService) *ReviewsService {
	return &ReviewsService{words: words, requests: requests, cards: cards, reviews: reviews, decks: decks, settings: settings, core: core}
}

// scheduler is FSRS with its default parameters, aiming at retention.
func scheduler(retention float64) *fsrs.FSRS {
	params := fsrs.DefaultParam()
	params.RequestRetention = retention
	return fsrs.NewFSRS(params)
}

// Routes adds the Review routes to mux.
func (s *ReviewsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/japanese/home-card", s.getHomeCard)
	mux.HandleFunc("GET /api/japanese/decks/{deck}/next", s.getNext)
	mux.HandleFunc("POST /api/japanese/cards/{id}/reviews", s.postReview)
	mux.HandleFunc("POST /api/japanese/decks/{deck}/undo", s.postUndo)
}

// deckIn is the Deck named in the path, or false.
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

// writeDeck answers the Deck as it stands now, with status.
func (s *ReviewsService) writeDeck(w http.ResponseWriter, r *http.Request, deck model.Deck, status int) {
	body, err := s.deck(r.Context(), deck)
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	coreutils.WriteJSON(w, status, body)
}

// grades are the names the API gives each FSRS rating.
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
	card, err := s.cards.GetOneByID(ctx, r.PathValue("id"))
	if errors.Is(err, coreutils.ErrNotFound) {
		http.Error(w, "no such Card", http.StatusNotFound)
		return
	}
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	if _, err := s.words.GetOneWithCards(ctx, card.WordID); errors.Is(err, coreutils.ErrNotFound) {
		http.Error(w, "no such Card: its Word isn't studied for the JLPT", http.StatusNotFound)
		return
	} else if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	day, _, err := s.reviewDay(ctx)
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	settings, err := s.settings.SavedOrDefault(ctx)
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	now := s.core.Now()
	info, err := scheduler(settings.DesiredRetention).Next(card.Schedule, now, rating)
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	graded := card
	graded.Schedule = info.Card
	// Once a Leech, a Card stays one until Claude has improved its Word.
	graded.Leech = card.Leech || model.BecomesLeech(card.Schedule.Lapses, info.Card.Lapses)
	if graded.FirstReviewDay == "" {
		graded.FirstReviewDay = day
	}
	// The Card first: if storing its Review fails after, the grade still
	// stands and only its history is lost, never the other way round.
	if err := s.cards.Save(ctx, graded); err != nil {
		coreutils.ServerError(w, err)
		return
	}
	reviewID, err := s.reviews.Insert(ctx, model.Review{
		CardID: card.ID, Deck: card.Deck, Grade: rating, At: now, ReviewDay: day, Before: card,
	})
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	if err := s.decks.SetUndoable(ctx, card.Deck, reviewID); err != nil {
		coreutils.ServerError(w, err)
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
	reviewID, err := s.decks.GetUndoable(ctx, deck)
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	day, _, err := s.reviewDay(ctx)
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	review, err := s.reviews.GetOneByID(ctx, reviewID)
	if errors.Is(err, coreutils.ErrNotFound) || (err == nil && review.ReviewDay != day) {
		http.Error(w, "nothing to undo: no grade this Review Day since the last Undo", http.StatusConflict)
		return
	}
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	// Undo can unflag the Leech the grade made, but never flags again one
	// that Claude's improve has cleared since.
	current, err := s.cards.GetOneByID(ctx, review.Before.ID)
	if err != nil && !errors.Is(err, coreutils.ErrNotFound) {
		coreutils.ServerError(w, err)
		return
	}
	if err == nil {
		review.Before.Leech = review.Before.Leech && current.Leech
	}
	if err := s.cards.Save(ctx, review.Before); err != nil {
		coreutils.ServerError(w, err)
		return
	}
	if err := s.reviews.Delete(ctx, review.ID); err != nil {
		coreutils.ServerError(w, err)
		return
	}
	if err := s.decks.SetUndoable(ctx, deck, ""); err != nil {
		coreutils.ServerError(w, err)
		return
	}
	s.writeDeck(w, r, deck, http.StatusOK)
}

// reviewDay is the current Review Day and when it ends.
func (s *ReviewsService) reviewDay(ctx context.Context) (string, time.Time, error) {
	loc, err := s.core.OwnerTimeZone(ctx)
	if err != nil {
		return "", time.Time{}, err
	}
	day, end := utils.ReviewDay(s.core.Now(), loc)
	return day, end, nil
}

// studiedCards are every Card of a Word studied for the JLPT, first giving
// each such Word that lacks one a new Card in each Deck.
func (s *ReviewsService) studiedCards(ctx context.Context) ([]model.Card, error) {
	ids, err := s.words.GetIDsWithCards(ctx)
	if err != nil {
		return nil, err
	}
	all, err := s.cards.GetAll(ctx)
	if err != nil {
		return nil, err
	}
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
		if err := s.cards.InsertMany(ctx, missing); err != nil {
			return nil, err
		}
		if all, err = s.cards.GetAll(ctx); err != nil {
			return nil, err
		}
	}
	studied := map[string]bool{}
	for _, id := range ids {
		studied[id] = true
	}
	return slices.DeleteFunc(all, func(card model.Card) bool { return !studied[card.WordID] }), nil
}

// standing is how the Review Day stands now: its date, each Deck's Cards of
// Words studied for the JLPT with their counts, and the settings.
type standing struct {
	day      string
	end      time.Time
	now      time.Time
	settings model.Settings
	decks    map[model.Deck]deckStanding
	// seen are the Words whose Recognition Card has been reviewed: a
	// Production Card is new only then.
	seen map[string]bool
}

// deckStanding is one Deck's Cards and counts in a standing.
type deckStanding struct {
	cards []model.Card
	model.HomeCardDeckJSON
}

// standing is how the Review Day stands now, for both Decks.
func (s *ReviewsService) standing(ctx context.Context) (standing, error) {
	day, end, err := s.reviewDay(ctx)
	if err != nil {
		return standing{}, err
	}
	settings, err := s.settings.SavedOrDefault(ctx)
	if err != nil {
		return standing{}, err
	}
	all, err := s.studiedCards(ctx)
	if err != nil {
		return standing{}, err
	}
	st := standing{day: day, end: end, now: s.core.Now(), settings: settings, decks: map[model.Deck]deckStanding{}, seen: map[string]bool{}}
	introduced := map[model.Deck]int{}
	for _, card := range all {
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
		// No more than the Deck's limit, nor than the new Cards it can show:
		// a Production Card is new only once its Word was seen in Recognition.
		showable := 0
		for _, card := range d.cards {
			if showableNew(card, st.seen) {
				showable++
			}
		}
		d.NewLeft = min(max(0, settings.NewCards.Of(deck)-introduced[deck]), showable)
		if d.Reviewed, err = s.reviews.CountByDay(ctx, deck, day); err != nil {
			return standing{}, err
		}
		st.decks[deck] = d
	}
	return st, nil
}

// deck is the Deck as the Review screen reads it now.
func (s *ReviewsService) deck(ctx context.Context, deck model.Deck) (model.DeckJSON, error) {
	st, err := s.standing(ctx)
	if err != nil {
		return model.DeckJSON{}, err
	}
	d := st.decks[deck]
	body := model.DeckJSON{ReviewDay: st.day, Due: d.Due, NewLeft: d.NewLeft, Reviewed: d.Reviewed}
	next, nextAt := nextCard(d.cards, st.seen, d.NewLeft > 0, st.day, st.now, st.end)
	if next == nil {
		body.NextAt = nextAt
		return body, nil
	}
	body.Card, err = s.cardJSON(ctx, *next, st.now, st.settings.DesiredRetention)
	return body, err
}

func (s *ReviewsService) getHomeCard(w http.ResponseWriter, r *http.Request) {
	st, err := s.standing(r.Context())
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	body := model.HomeCardJSON{ReviewDay: st.day, Decks: map[model.Deck]model.HomeCardDeckJSON{}}
	for _, deck := range model.Decks {
		body.Decks[deck] = st.decks[deck].HomeCardDeckJSON
	}
	coreutils.WriteJSON(w, http.StatusOK, body)
}

// nextCard is the Card to show next among a Deck's cards, or nil and when
// the next learning Card is due, if one is later this Review Day:
//  1. a learning Card due now, the earliest first;
//  2. a review Card due by end, the Review Day's, the earliest first;
//  3. a new Card, while showNew;
//  4. a learning Card due within learnAhead.
//
// seen are the Words whose Recognition Card has been reviewed: a Production
// Card is new only then.
func nextCard(cards []model.Card, seen map[string]bool, showNew bool, day string, now, end time.Time) (*model.Card, *time.Time) {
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
		return &learning[0], nil
	}
	if len(review) > 0 && review[0].Schedule.Due.Before(end) {
		return &review[0], nil
	}
	if showNew && len(fresh) > 0 {
		slices.SortFunc(fresh, newCardOrder(day, now))
		return &fresh[0], nil
	}
	if len(learning) > 0 {
		due := learning[0].Schedule.Due
		if !due.After(now.Add(learnAhead)) {
			return &learning[0], nil
		}
		if due.Before(end) {
			return nil, &due
		}
	}
	return nil, nil
}

// showableNew is whether card is a new Card its Deck can show: any new
// Recognition Card, and a new Production Card once its Word is in seen.
// standing counts newLeft and nextCard picks Cards by it, so they agree.
func showableNew(card model.Card, seen map[string]bool) bool {
	return card.Schedule.State == fsrs.New && (card.Deck == model.Recognition || seen[card.WordID])
}

// newCardOrder orders new Cards: those of Words added in the last
// recentWords first, oldest first, then the rest in a random order fixed for
// the Review Day day.
func newCardOrder(day string, now time.Time) func(a, b model.Card) int {
	added := func(card model.Card) time.Time {
		id, err := bson.ObjectIDFromHex(card.WordID)
		if err != nil {
			return time.Time{}
		}
		return id.Timestamp()
	}
	// SHA-256, not a fast hash such as FNV: Cards inserted together have ids
	// that differ only at the end, which FNV barely mixes into its high bits,
	// so they'd keep nearly the order they were added in.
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

// states are the names the API gives each FSRS state.
var states = map[fsrs.State]string{fsrs.New: "new", fsrs.Learning: "learning", fsrs.Review: "review", fsrs.Relearning: "relearning"}

// cardJSON is card as the Review screen shows it at now: its Word's sides,
// and when each grade would make it due, aiming at retention.
func (s *ReviewsService) cardJSON(ctx context.Context, card model.Card, now time.Time, retention float64) (*model.CardJSON, error) {
	word, err := s.words.GetOneWithCards(ctx, card.WordID)
	if err != nil {
		return nil, err
	}
	preview, err := scheduler(retention).Repeat(card.Schedule, now)
	if err != nil {
		return nil, err
	}
	gradesJSON := map[string]model.GradeJSON{}
	for name, rating := range grades {
		due := preview[rating].Card.Due
		gradesJSON[name] = model.GradeJSON{Due: due, Label: intervalLabel(due.Sub(now))}
	}
	front, back := cardSides(word, card.Deck)
	j := &model.CardJSON{
		ID: card.ID, WordID: card.WordID, Deck: card.Deck, State: states[card.Schedule.State],
		Grades: gradesJSON, Front: front, Back: back,
	}
	asked, err := s.requests.GetOpenImprove(ctx, card.WordID)
	if err != nil && !errors.Is(err, coreutils.ErrNotFound) {
		return nil, err
	}
	if err == nil && slices.Contains(asked.Decks, card.Deck) {
		j.WordRequest = &asked.ID
	}
	if card.Leech {
		j.Leech = &model.LeechJSON{WordRequest: j.WordRequest}
	}
	return j, nil
}

// intervalLabel writes d as Anki labels a grade's button: whole minutes,
// hours or days, then months of 30 days and years of 365 to one decimal
// ("10m", "4d", "3.2mo"). A value that rounds up to the next unit is written
// in it: 59.6 minutes is "1h", not "60m".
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

// oneDecimal is x to one decimal, without a trailing ".0".
func oneDecimal(x float64) string {
	return strconv.FormatFloat(math.Round(x*10)/10, 'f', -1, 64)
}
