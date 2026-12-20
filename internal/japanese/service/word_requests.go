package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
	"github.com/feriosch/nando-server/internal/japanese/utils"
)

// WordRequestsService answers the Pending strip: the Owner's Word Requests, which they create, answer, retry and
// dismiss.
type WordRequestsService struct {
	requests model.WordRequestsRepository
	words    model.WordsRepository
	// cards are those whose direction an improve can name, and whose Leeches it clears once done.
	cards model.CardsRepository
	// scheduledTask wakes Claude when a Word Request is waiting for it.
	scheduledTask *coreutils.ScheduledTask
	now           func() time.Time
}

func NewWordRequests(requests model.WordRequestsRepository, words model.WordsRepository, cards model.CardsRepository,
	scheduledTask *coreutils.ScheduledTask, now func() time.Time) *WordRequestsService {
	return &WordRequestsService{requests: requests, words: words, cards: cards, scheduledTask: scheduledTask, now: now}
}

// WordRequestsQueue is the queue the scheduled task works through, for Core's utils.NewScheduledTask.
func WordRequestsQueue(requests model.WordRequestsRepository) coreutils.Queue {
	return wordRequestsQueue{requests}
}

type wordRequestsQueue struct {
	requests model.WordRequestsRepository
}

func (q wordRequestsQueue) AnyClaimable(ctx context.Context, now time.Time) (bool, error) {
	return q.requests.AnyClaimable(ctx, now, maxClaims).Get()
}

func (q wordRequestsQueue) AnyClaimed(ctx context.Context, now time.Time) (bool, error) {
	return q.requests.AnyClaimed(ctx, now).Get()
}

// finishedListedFor is how long a Done or Failed Word Request stays in the Pending strip, unless dismissed.
const finishedListedFor = 7 * 24 * time.Hour

// pickerGroups are those the Owner can say they found a word in. Claude files the others by jisho.org's JLPT level.
var pickerGroups = []string{"literature", "gaming", "anime", "movie", "miscellaneous", "jlpt_n1"}

// badWordRequest is answered with 400.
type badWordRequest string

func (e badWordRequest) Error() string { return string(e) }

var errNoSuchWord = errors.New("there's no such Word to improve")

// newWordRequest is the pending Word Request body asks for, a badWordRequest, or errNoSuchWord.
func (s *WordRequestsService) newWordRequest(r *http.Request, body model.NewWordRequestJSON) mo.Result[model.WordRequest] {
	request := model.WordRequest{Kind: model.WordRequestKind(body.Kind), State: model.Pending}
	switch request.Kind {
	case model.AddWord:
		request.Text = strings.TrimSpace(body.Text)
		if request.Text == "" {
			return mo.Err[model.WordRequest](badWordRequest("a word to add needs its text"))
		}
		if !slices.Contains(pickerGroups, body.Group) {
			return mo.Err[model.WordRequest](badWordRequest("a word to add needs the Group it was found in, one of " + strings.Join(pickerGroups, ", ")))
		}
		request.Group = body.Group
		if body.Deck != "" || body.Leech != "" {
			return mo.Err[model.WordRequest](badWordRequest("a direction (deck) is only for an improve"))
		}
	case model.ImproveWord:
		wordRes := s.words.GetOneByID(r.Context(), body.WordID)
		if wordRes.IsError() {
			if errors.Is(wordRes.Error(), coreutils.ErrNotFound) {
				return mo.Err[model.WordRequest](errNoSuchWord)
			}
			return mo.Err[model.WordRequest](wordRes.Error())
		}
		word := wordRes.MustGet()
		request.Text = word.Word
		request.WordID = word.ID
		if body.Deck != "" && body.Leech != "" && body.Deck != body.Leech {
			return mo.Err[model.WordRequest](badWordRequest("deck and leech name different directions"))
		}
		named := cmp.Or(body.Deck, body.Leech)
		if named != "" {
			deck := model.Deck(named)
			if !slices.Contains(model.Decks, deck) {
				return mo.Err[model.WordRequest](badWordRequest(`deck must be "recognition" or "production"`))
			}
			cards := s.cards.GetManyByWord(r.Context(), word.ID)
			if cards.IsError() {
				return mo.Err[model.WordRequest](cards.Error())
			}
			if !slices.ContainsFunc(cards.MustGet(), func(c model.Card) bool { return c.Deck == deck }) {
				return mo.Err[model.WordRequest](badWordRequest("the Word has no " + named + " Card"))
			}
			request.Decks = []model.Deck{deck}
		}
	default:
		return mo.Err[model.WordRequest](badWordRequest(`kind must be "add" or "improve"`))
	}
	return mo.Ok(request)
}

func (s *WordRequestsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/japanese/word-requests", s.list)
	mux.HandleFunc("POST /api/japanese/word-requests", s.create)
	mux.HandleFunc("POST /api/japanese/word-requests/{id}/answer", s.answer)
	mux.HandleFunc("POST /api/japanese/word-requests/{id}/retry", s.retry)
	mux.HandleFunc("POST /api/japanese/word-requests/{id}/dismiss", s.dismiss)
}

func (s *WordRequestsService) create(w http.ResponseWriter, r *http.Request) {
	var body model.NewWordRequestJSON
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "the body isn't a Word Request", http.StatusBadRequest)
		return
	}
	requestRes := s.newWordRequest(r, body)
	if err := requestRes.Error(); err != nil {
		var badRequest badWordRequest
		switch {
		case errors.Is(err, errNoSuchWord):
			http.Error(w, err.Error(), http.StatusNotFound)
		case errors.As(err, &badRequest):
			http.Error(w, err.Error(), http.StatusBadRequest)
		default:
			coreutils.ServerError(w, err)
		}
		return
	}
	request := requestRes.MustGet()
	request.CreatedAt = s.now()
	request.UpdatedAt = request.CreatedAt
	storedRes := s.requests.InsertUnlessOpen(r.Context(), request)
	if storedRes.IsError() {
		coreutils.ServerError(w, storedRes.Error())
		return
	}
	stored := storedRes.MustGet().Request
	status := http.StatusOK
	if storedRes.MustGet().Created {
		status = http.StatusCreated
	} else if len(request.Decks) > 0 && !slices.Contains(stored.Decks, request.Decks[0]) {
		// An open improve takes on the direction asked now, beside any it names already.
		decks := append(slices.Clone(stored.Decks), request.Decks[0])
		updated := s.requests.Update(r.Context(), stored.ID, model.OpenStates,
			model.WordRequestChanges{Decks: mo.Some(decks), UpdatedAt: s.now()})
		if updated.IsError() {
			coreutils.ServerError(w, updated.Error())
			return
		}
		stored = updated.MustGet()
	}
	// Asking again wakes Claude too, so retrying after a failed wake works.
	s.scheduledTask.Wake(r.Context())
	coreutils.WriteJSON(w, status, wordRequestJSON(stored))
}

func (s *WordRequestsService) list(w http.ResponseWriter, r *http.Request) {
	failed := s.failUnfinished(r.Context())
	if failed.IsError() {
		coreutils.ServerError(w, failed.Error())
		return
	}
	requests := s.requests.GetListed(r.Context(), s.now().Add(-finishedListedFor))
	if requests.IsError() {
		coreutils.ServerError(w, requests.Error())
		return
	}
	list := make([]model.WordRequestJSON, len(requests.MustGet()))
	for i, request := range requests.MustGet() {
		list[i] = wordRequestJSON(request)
	}
	coreutils.WriteJSON(w, http.StatusOK, list)
}

func wordRequestJSON(request model.WordRequest) model.WordRequestJSON {
	return model.WordRequestJSON{
		ID:          request.ID,
		Text:        request.Text,
		Kind:        string(request.Kind),
		Group:       utils.OrNull(request.Group),
		WordID:      utils.OrNull(request.WordID),
		State:       string(request.State),
		Attempts:    request.Attempts,
		Answer:      utils.OrNull(request.Answer),
		Summary:     utils.OrNull(request.Summary),
		Suggestions: utils.OrEmptyList(request.Suggestions),
		Decks:       orNoDecks(request.Decks),
		Question:    utils.OrNull(request.Question),
		Choices:     utils.OrEmptyList(request.Choices),
	}
}

func (s *WordRequestsService) answer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Answer string `json:"answer"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "the body isn't an answer", http.StatusBadRequest)
		return
	}
	answer := strings.TrimSpace(body.Answer)
	if answer == "" {
		http.Error(w, "the answer is blank", http.StatusBadRequest)
		return
	}
	// The answer is new to work with, so it gets fresh claims, as a retry does.
	s.update(w, r, []model.WordRequestState{model.NeedsAnswer},
		model.WordRequestChanges{State: mo.Some(model.Pending), Answer: mo.Some(answer), Attempts: mo.Some(0)})
}

// update changes the Word Request in the path if it is in one of the states in from.
func (s *WordRequestsService) update(w http.ResponseWriter, r *http.Request, from []model.WordRequestState, changes model.WordRequestChanges) {
	changes.UpdatedAt = s.now()
	request := s.requests.Update(r.Context(), r.PathValue("id"), from, changes)
	switch err := request.Error(); {
	case errors.Is(err, coreutils.ErrNotFound):
		http.Error(w, "there's no such Word Request", http.StatusNotFound)
	case errors.Is(err, model.ErrWrongState):
		http.Error(w, err.Error(), http.StatusConflict)
	case err != nil:
		coreutils.ServerError(w, err)
	default:
		if request.MustGet().State == model.Pending {
			s.scheduledTask.Wake(r.Context())
		}
		coreutils.WriteJSON(w, http.StatusOK, wordRequestJSON(request.MustGet()))
	}
}

func (s *WordRequestsService) retry(w http.ResponseWriter, r *http.Request) {
	// A retried Word Request gets fresh claims, as a new one would.
	s.update(w, r, []model.WordRequestState{model.Failed}, model.WordRequestChanges{State: mo.Some(model.Pending), Attempts: mo.Some(0)})
}

func (s *WordRequestsService) dismiss(w http.ResponseWriter, r *http.Request) {
	s.update(w, r, []model.WordRequestState{model.Done, model.Failed}, model.WordRequestChanges{DismissedAt: mo.Some(s.now())})
}

// claimAtOnce is one, so that each claim's 15 minutes start when a run takes that word.
const claimAtOnce = 1

// maxClaims is how many runs take a Word Request without finishing it before it fails.
const maxClaims = 3

const claimFor = 15 * time.Minute

func (s *WordRequestsService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "japanese_list_word_requests",
		Description: "Claims the oldest Word Request waiting for Claude, for this run: the Owner's ask to add a word " +
			"(text as they typed it, maybe conjugated or in kana, with the Group they found it in) or to improve a stored Word (wordId). " +
			"A Word Request the Owner has answered comes back with Claude's earlier question, its choices and the Owner's answer. " +
			"Resolve it with japanese_resolve_word_request, then call this again for the next, until it answers none. " +
			"A claim lasts 15 minutes. " +
			"An improve asked from the Owner's Cards names, in decks, the directions (recognition, production) they found the Word hard in; improve what makes each hard. Resolving it done clears those Cards' Leech flags. " +
			"Answers {\"wordRequests\": [{\"id\", \"text\", \"kind\", \"group\", \"wordId\", \"question\", \"choices\", \"answer\", \"decks\"}]}, with one Word Request, or empty when none are waiting.",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listTool(ctx, arguments).Get()
		},
	}, {
		Name: "japanese_resolve_word_request",
		Description: "Records what came of a Word Request this run claimed with japanese_list_word_requests. " +
			"done: the word was added or the Word improved; wordId is that Word (for an improve, the Word asked about), summary one line for the Owner " +
			"(\"Added 食べる · 3 Word Links · 1 Hint\"), and suggestions what the Owner should do in Claude Code, " +
			"such as a merge or a Group change, which a run never does itself. " +
			"needs_answer: something only the Owner can settle (which homograph, which reading gets the kanji spelling); " +
			"question is short, and choices are 2 to 4 answers the Owner can tap. The Word Request comes back with their answer. " +
			"failed: it can't be done (no such word, even unconjugated); summary says why, for the Owner. " +
			"Answers the Word Request as the Owner now sees it.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"id":{"type":"string","description":"The Word Request's id."},` +
			`"outcome":{"type":"string","enum":["done","needs_answer","failed"]},` +
			`"summary":{"type":"string"},` +
			`"wordId":{"type":"string","description":"For done: the Word added or improved."},` +
			`"suggestions":{"type":"array","items":{"type":"string"}},` +
			`"question":{"type":"string","description":"For needs_answer."},` +
			`"choices":{"type":"array","items":{"type":"string"},"description":"For needs_answer: 2 to 4."}},` +
			`"required":["id","outcome"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.resolveTool(ctx, arguments).Get()
		},
	}}
}

func (s *WordRequestsService) resolveTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		ID          string   `json:"id"`
		Outcome     string   `json:"outcome"`
		Summary     string   `json:"summary"`
		WordID      string   `json:"wordId"`
		Suggestions []string `json:"suggestions"`
		Question    string   `json:"question"`
		Choices     []string `json:"choices"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	outcome := model.WordRequestState(args.Outcome)
	summary := strings.TrimSpace(args.Summary)
	question := strings.TrimSpace(args.Question)
	choices := trimmed(args.Choices)
	suggestions := trimmed(args.Suggestions)
	// An earlier round's question, choices and answer don't carry over.
	changes := model.WordRequestChanges{State: mo.Some(outcome), Question: mo.Some(""), Choices: mo.Some([]string{}), UpdatedAt: s.now()}
	switch outcome {
	case model.Done:
		if summary == "" {
			return mo.Err[any](errors.New("done needs a summary for the Owner, such as \"Added 食べる · 3 Word Links\""))
		}
		word := s.words.GetOneByID(ctx, args.WordID)
		if word.IsError() {
			if errors.Is(word.Error(), coreutils.ErrNotFound) {
				return mo.Err[any](errors.New("done needs wordId, the stored Word added or improved"))
			}
			return mo.Err[any](word.Error())
		}
		askedRes := s.requests.GetOneByID(ctx, args.ID)
		if askedRes.IsError() && !errors.Is(askedRes.Error(), coreutils.ErrNotFound) {
			return mo.Err[any](askedRes.Error())
		}
		asked, found := askedRes.OrEmpty(), askedRes.IsOk()
		// An improve is done for the Word the Owner asked about, so that Open word opens it.
		if found && asked.Kind == model.ImproveWord && asked.WordID != args.WordID {
			return mo.Err[any](fmt.Errorf("this Word Request improves the Word %s (%s): done names that wordId; suggest changes to other Words instead", asked.WordID, asked.Text))
		}
		// Leeches clear before the Word Request is done, so that a failure here leaves it working, to resolve again.
		if found && asked.State == model.Working && asked.Kind == model.ImproveWord {
			for _, deck := range asked.ShownDecks {
				cleared := s.cards.ClearLeech(ctx, asked.WordID, deck)
				if cleared.IsError() {
					return mo.Err[any](cleared.Error())
				}
			}
		}
		changes.Summary = mo.Some(summary)
		changes.WordID = mo.Some(args.WordID)
		changes.Suggestions = mo.Some(suggestions)
	case model.NeedsAnswer:
		if question == "" || len(choices) < 2 || len(choices) > 4 || len(choices) != len(args.Choices) {
			return mo.Err[any](errors.New("needs_answer needs a question and 2 to 4 choices the Owner can tap"))
		}
		changes.Question = mo.Some(question)
		changes.Choices = mo.Some(choices)
		changes.Answer = mo.Some("")
	case model.Failed:
		if summary == "" {
			return mo.Err[any](errors.New("failed needs a summary saying why, for the Owner"))
		}
		changes.Summary = mo.Some(summary)
	default:
		return mo.Err[any](errors.New(`outcome must be "done", "needs_answer" or "failed"`))
	}
	request := s.requests.Update(ctx, args.ID, []model.WordRequestState{model.Working}, changes)
	if request.IsError() {
		return mo.Err[any](request.Error())
	}
	s.scheduledTask.RunWorking(ctx)
	return mo.Ok[any](wordRequestJSON(request.MustGet()))
}

// trimmed leaves out blank items.
func trimmed(list []string) []string {
	out := []string{}
	for _, item := range list {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// listTool claims the Word Requests waiting for Claude.
func (s *WordRequestsService) listTool(ctx context.Context, _ json.RawMessage) mo.Result[any] {
	failed := s.failUnfinished(ctx)
	if failed.IsError() {
		return mo.Err[any](failed.Error())
	}
	claimed := []model.ClaimedWordRequestJSON{}
	for len(claimed) < claimAtOnce {
		now := s.now()
		requestRes := s.requests.ClaimNext(ctx, now, now.Add(claimFor), maxClaims)
		if requestRes.IsError() {
			if errors.Is(requestRes.Error(), coreutils.ErrNotFound) {
				break
			}
			return mo.Err[any](requestRes.Error())
		}
		request := requestRes.MustGet()
		claimed = append(claimed, model.ClaimedWordRequestJSON{
			ID:       request.ID,
			Text:     request.Text,
			Kind:     string(request.Kind),
			Group:    utils.OrNull(request.Group),
			WordID:   utils.OrNull(request.WordID),
			Question: utils.OrNull(request.Question),
			Choices:  utils.OrEmptyList(request.Choices),
			Answer:   utils.OrNull(request.Answer),
			Decks:    orNoDecks(request.Decks),
		})
	}
	if len(claimed) == 0 {
		s.scheduledTask.RunStopped(ctx)
	} else {
		s.scheduledTask.RunWorking(ctx)
	}
	return mo.Ok[any](model.ClaimedWordRequestsJSON{WordRequests: claimed})
}

// failUnfinished fails, by the clock, those whose last claim ran out after maxClaims claims. The Owner's list, a run's
// claim and the tick all start with it, so they agree on which have failed.
func (s *WordRequestsService) failUnfinished(ctx context.Context) mo.Result[bool] {
	return s.requests.FailUnfinished(ctx, s.now(), maxClaims)
}

// DueNotifications are for the Word Requests in the Pending strip waiting for an answer or failed.
func (s *WordRequestsService) DueNotifications(ctx context.Context, slot time.Time) ([]coremodel.Notification, error) {
	failed := s.failUnfinished(ctx)
	if failed.IsError() {
		return nil, failed.Error()
	}
	requests := s.requests.GetListed(ctx, s.now().Add(-finishedListedFor))
	if requests.IsError() {
		return nil, requests.Error()
	}
	var due []coremodel.Notification
	for _, request := range requests.MustGet() {
		var title, body string
		switch request.State {
		case model.NeedsAnswer:
			title, body = "Claude has a question", "「"+request.Text+"」: "+request.Question
		case model.Failed:
			title, body = "Couldn't add a word", "「"+request.Text+"」: "+request.Summary
			if request.Kind == model.ImproveWord {
				title = "Couldn't improve a word"
			}
		default:
			continue
		}
		due = append(due, coremodel.Notification{
			ID:    wordRequestNotificationID(request),
			Title: title,
			Body:  body,
		})
	}
	return due, nil
}

// wordRequestNotificationID uses when the Word Request entered its state, so that the Owner is told once per round:
// attempts can't tell rounds apart, as an answer or a retry sets them back to 0.
func wordRequestNotificationID(request model.WordRequest) string {
	return fmt.Sprintf("japanese:word-request:%s:%s:%d", request.ID, request.State, request.UpdatedAt.UnixMilli())
}

func orNoDecks(decks []model.Deck) []model.Deck {
	if decks == nil {
		return []model.Deck{}
	}
	return decks
}
