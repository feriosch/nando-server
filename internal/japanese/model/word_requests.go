package model

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
)

// WordRequestKind is what the Owner asked Claude to do.
type WordRequestKind string

const (
	// AddWord asks Claude to add the word the Owner typed.
	AddWord WordRequestKind = "add"
	// ImproveWord asks Claude to improve a stored Word.
	ImproveWord WordRequestKind = "improve"
)

type WordRequestState string

const (
	// Pending waits for a Claude run to take it.
	Pending WordRequestState = "pending"
	// Working is taken by a Claude run.
	Working WordRequestState = "working"
	// Done has been added or improved.
	Done WordRequestState = "done"
	// NeedsAnswer waits for the Owner to answer Claude's question.
	NeedsAnswer WordRequestState = "needs_answer"
	// Failed was given up on.
	Failed WordRequestState = "failed"
)

// OpenStates still wait on Claude or on the Owner.
var OpenStates = []WordRequestState{Pending, Working, NeedsAnswer}

// WordRequest is the Owner's ask for Claude to add a word or improve a stored Word, and what came of it.
type WordRequest struct {
	ID   string
	Text string
	Kind WordRequestKind
	// Group is where the Owner found the word, for AddWord.
	Group string
	// WordID is the Word to improve, for ImproveWord, or the Word Claude added or improved once Done.
	WordID      string
	State       WordRequestState
	Attempts    int
	Answer      string
	Summary     string
	Suggestions []string
	Question    string
	Choices     []string
	// Decks are the directions the Owner found the Word hard in, for an ImproveWord asked from its Cards.
	Decks []Deck
	// ShownDecks are the Decks the last Claude run to claim it was shown: done clears the Leeches among only these.
	ShownDecks []Deck
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// WordRequestJSON is a Word Request as the API and japanese_resolve_word_request write it.
type WordRequestJSON struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Kind string `json:"kind"`
	// Pointers, as a mo.Option would write "&" as & in a Tool's answer.
	Group       *string  `json:"group"`
	WordID      *string  `json:"wordId"`
	State       string   `json:"state"`
	Attempts    int      `json:"attempts"`
	Answer      *string  `json:"answer"`
	Summary     *string  `json:"summary"`
	Suggestions []string `json:"suggestions"`
	Question    *string  `json:"question"`
	Choices     []string `json:"choices"`
	Decks       []Deck   `json:"decks"`
}

// ClaimedWordRequestsJSON is what japanese_list_word_requests answers: the Word Requests a Claude run has just
// claimed.
type ClaimedWordRequestsJSON struct {
	WordRequests []ClaimedWordRequestJSON `json:"wordRequests"`
}

type ClaimedWordRequestJSON struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Kind string `json:"kind"`
	// Pointers, as a mo.Option would write "&" as & in a Tool's answer.
	Group    *string  `json:"group"`
	WordID   *string  `json:"wordId"`
	Question *string  `json:"question"`
	Choices  []string `json:"choices"`
	// Answer is the Owner's answer to an earlier question.
	Answer *string `json:"answer"`
	Decks  []Deck  `json:"decks"`
}

type NewWordRequestJSON struct {
	Text   string `json:"text"`
	Kind   string `json:"kind"`
	Group  string `json:"group"`
	WordID string `json:"wordId"`
	// Deck names, for an improve, the direction the Owner found hard.
	Deck string `json:"deck"`
	// Leech is Deck's older name.
	Leech string `json:"leech"`
}

// WordRequestChanges leave a None field as it is. UpdatedAt is always set.
type WordRequestChanges struct {
	State       mo.Option[WordRequestState]
	Answer      mo.Option[string]
	Attempts    mo.Option[int]
	WordID      mo.Option[string]
	Summary     mo.Option[string]
	Suggestions mo.Option[[]string]
	Question    mo.Option[string]
	Choices     mo.Option[[]string]
	DismissedAt mo.Option[time.Time]
	Decks       mo.Option[[]Deck]
	UpdatedAt   time.Time
}

// ErrWrongState is an update to a Word Request that isn't in a state the update applies to.
var ErrWrongState = errors.New("the Word Request isn't in a state this applies to")

// StoredWordRequest is the Word Request InsertUnlessOpen stored, or the open one that asks for the same.
type StoredWordRequest struct {
	Request WordRequest
	Created bool
}

type WordRequestsRepository interface {
	// InsertUnlessOpen stores request unless an open one asks for the same: the same text to add, or the same Word
	// to improve. A unique index decides, so it holds when the Owner taps twice at once.
	InsertUnlessOpen(ctx context.Context, request WordRequest) mo.Result[StoredWordRequest]
	// Update changes the Word Request only if it is in one of the states in from when written, or returns
	// ErrWrongState. It returns the Word Request as it is after.
	Update(ctx context.Context, id string, from []WordRequestState, changes WordRequestChanges) mo.Result[WordRequest]
	// FailUnfinished fails those Working with their claim run out after maxAttempts claims.
	FailUnfinished(ctx context.Context, now time.Time, maxAttempts int) mo.Result[bool]
	// ClaimNext makes the oldest claimable Word Request Working until claimedUntil, with one more attempt, in one
	// write: one Pending, or Working with its claim run out and fewer than maxAttempts claims.
	ClaimNext(ctx context.Context, now, claimedUntil time.Time, maxAttempts int) mo.Result[WordRequest]
	AnyClaimable(ctx context.Context, now time.Time, maxAttempts int) mo.Result[bool]
	// AnyClaimed is whether one is Working with its claim not run out.
	AnyClaimed(ctx context.Context, now time.Time) mo.Result[bool]
	GetOneByID(ctx context.Context, id string) mo.Result[WordRequest]
	GetOpenImprove(ctx context.Context, wordID string) mo.Result[WordRequest]
	// GetListed returns, newest first, those the Owner hasn't dismissed that are open or finished after
	// finishedAfter.
	GetListed(ctx context.Context, finishedAfter time.Time) mo.Result[[]WordRequest]
}
