package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
)

func NewWordRequests(ctx context.Context, db *mongo.Database) mo.Result[model.WordRequestsRepository] {
	collection := db.Collection("word_requests")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "key", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("one_open_per_key").
			SetPartialFilterExpression(bson.D{{Key: "state", Value: bson.D{{Key: "$in", Value: model.OpenStates}}}}),
	})
	if err != nil {
		return mo.Err[model.WordRequestsRepository](err)
	}
	return mo.Ok[model.WordRequestsRepository](wordRequests{collection: collection})
}

// askKey names the Word to improve by its id, as its spelling may change while the Word Request is open.
func askKey(request model.WordRequest) string {
	if request.Kind == model.ImproveWord {
		return string(model.ImproveWord) + ":" + request.WordID
	}
	return string(request.Kind) + ":" + request.Text
}

type wordRequests struct {
	collection *mongo.Collection
}

type wordRequestDocument struct {
	ID bson.ObjectID `bson:"_id"`
	// Key is askKey's, unique among open Word Requests.
	Key         string   `bson:"key"`
	Text        string   `bson:"text"`
	Kind        string   `bson:"kind"`
	Group       string   `bson:"group,omitempty"`
	WordID      string   `bson:"wordId,omitempty"`
	State       string   `bson:"state"`
	Attempts    int      `bson:"attempts"`
	Answer      string   `bson:"answer,omitempty"`
	Summary     string   `bson:"summary,omitempty"`
	Suggestions []string `bson:"suggestions,omitempty"`
	Question    string   `bson:"question,omitempty"`
	Choices     []string `bson:"choices,omitempty"`
	// Decks and ShownDecks keep their names from when only Leeches could be named.
	Decks       []string             `bson:"leeches,omitempty"`
	ShownDecks  []string             `bson:"shownLeeches,omitempty"`
	CreatedAt   time.Time            `bson:"createdAt"`
	UpdatedAt   time.Time            `bson:"updatedAt"`
	DismissedAt mo.Option[time.Time] `bson:"dismissedAt,omitempty"`
}

func (d wordRequestDocument) wordRequest() model.WordRequest {
	return model.WordRequest{
		ID:          d.ID.Hex(),
		Text:        d.Text,
		Kind:        model.WordRequestKind(d.Kind),
		Group:       d.Group,
		WordID:      d.WordID,
		State:       model.WordRequestState(d.State),
		Attempts:    d.Attempts,
		Answer:      d.Answer,
		Summary:     d.Summary,
		Suggestions: d.Suggestions,
		Question:    d.Question,
		Choices:     d.Choices,
		Decks:       toDecks(d.Decks),
		ShownDecks:  toDecks(d.ShownDecks),
		CreatedAt:   d.CreatedAt,
		UpdatedAt:   d.UpdatedAt,
	}
}

func (r wordRequests) InsertUnlessOpen(ctx context.Context, request model.WordRequest) mo.Result[model.StoredWordRequest] {
	key := askKey(request)
	id := bson.NewObjectID()
	_, err := r.collection.InsertOne(ctx, wordRequestDocument{
		ID:        id,
		Key:       key,
		Text:      request.Text,
		Kind:      string(request.Kind),
		Group:     request.Group,
		WordID:    request.WordID,
		Decks:     fromDecks(request.Decks),
		State:     string(request.State),
		CreatedAt: request.CreatedAt,
		UpdatedAt: request.UpdatedAt,
	})
	if err == nil {
		request.ID = id.Hex()
		return mo.Ok(model.StoredWordRequest{Request: request, Created: true})
	}
	if !mongo.IsDuplicateKeyError(err) {
		return mo.Err[model.StoredWordRequest](err)
	}
	var open wordRequestDocument
	err = r.collection.FindOne(ctx, bson.D{
		{Key: "key", Value: key},
		{Key: "state", Value: bson.D{{Key: "$in", Value: model.OpenStates}}},
	}).Decode(&open)
	if err != nil {
		// It finished between the insert and this read: rare enough to let the Owner tap again.
		return mo.Err[model.StoredWordRequest](err)
	}
	return mo.Ok(model.StoredWordRequest{Request: open.wordRequest()})
}

func (r wordRequests) GetListed(ctx context.Context, finishedAfter time.Time) mo.Result[[]model.WordRequest] {
	filter := bson.D{
		{Key: "dismissedAt", Value: bson.D{{Key: "$exists", Value: false}}},
		{Key: "$or", Value: bson.A{
			bson.D{{Key: "state", Value: bson.D{{Key: "$in", Value: model.OpenStates}}}},
			// A finished Word Request was last updated when it finished.
			bson.D{{Key: "updatedAt", Value: bson.D{{Key: "$gt", Value: finishedAfter}}}},
		}},
	}
	cursor, err := r.collection.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "createdAt", Value: -1}, {Key: "_id", Value: -1}}))
	if err != nil {
		return mo.Err[[]model.WordRequest](err)
	}
	var docs []wordRequestDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return mo.Err[[]model.WordRequest](err)
	}
	requests := make([]model.WordRequest, len(docs))
	for i, d := range docs {
		requests[i] = d.wordRequest()
	}
	return mo.Ok(requests)
}

func (r wordRequests) GetOpenImprove(ctx context.Context, wordID string) mo.Result[model.WordRequest] {
	var doc wordRequestDocument
	err := r.collection.FindOne(ctx, bson.D{
		{Key: "key", Value: askKey(model.WordRequest{Kind: model.ImproveWord, WordID: wordID})},
		{Key: "state", Value: bson.D{{Key: "$in", Value: model.OpenStates}}},
	}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.WordRequest](coreutils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.WordRequest](err)
	}
	return mo.Ok(doc.wordRequest())
}

func (r wordRequests) Update(ctx context.Context, id string, from []model.WordRequestState, changes model.WordRequestChanges) mo.Result[model.WordRequest] {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return mo.Err[model.WordRequest](coreutils.ErrNotFound)
	}
	set := bson.D{{Key: "updatedAt", Value: changes.UpdatedAt}}
	if state, ok := changes.State.Get(); ok {
		set = append(set, bson.E{Key: "state", Value: string(state)})
	}
	if answer, ok := changes.Answer.Get(); ok {
		set = append(set, bson.E{Key: "answer", Value: answer})
	}
	if attempts, ok := changes.Attempts.Get(); ok {
		set = append(set, bson.E{Key: "attempts", Value: attempts})
	}
	if wordID, ok := changes.WordID.Get(); ok {
		set = append(set, bson.E{Key: "wordId", Value: wordID})
	}
	if summary, ok := changes.Summary.Get(); ok {
		set = append(set, bson.E{Key: "summary", Value: summary})
	}
	if suggestions, ok := changes.Suggestions.Get(); ok {
		set = append(set, bson.E{Key: "suggestions", Value: suggestions})
	}
	if question, ok := changes.Question.Get(); ok {
		set = append(set, bson.E{Key: "question", Value: question})
	}
	if choices, ok := changes.Choices.Get(); ok {
		set = append(set, bson.E{Key: "choices", Value: choices})
	}
	if dismissedAt, ok := changes.DismissedAt.Get(); ok {
		set = append(set, bson.E{Key: "dismissedAt", Value: dismissedAt})
	}
	if decks, ok := changes.Decks.Get(); ok {
		set = append(set, bson.E{Key: "leeches", Value: fromDecks(decks)})
	}
	var doc wordRequestDocument
	err = r.collection.FindOneAndUpdate(ctx,
		bson.D{{Key: "_id", Value: oid}, {Key: "state", Value: bson.D{{Key: "$in", Value: from}}}},
		bson.D{{Key: "$set", Value: set}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		// Either there's no such Word Request or it is in another state.
		count, err := r.collection.CountDocuments(ctx, bson.D{{Key: "_id", Value: oid}})
		if err != nil {
			return mo.Err[model.WordRequest](err)
		}
		if count == 0 {
			return mo.Err[model.WordRequest](coreutils.ErrNotFound)
		}
		return mo.Err[model.WordRequest](model.ErrWrongState)
	}
	if err != nil {
		return mo.Err[model.WordRequest](err)
	}
	return mo.Ok(doc.wordRequest())
}

func runOut(now time.Time) bson.D {
	return bson.D{
		{Key: "state", Value: string(model.Working)},
		{Key: "claimedUntil", Value: bson.D{{Key: "$lte", Value: now}}},
	}
}

func (r wordRequests) FailUnfinished(ctx context.Context, now time.Time, maxAttempts int) mo.Result[bool] {
	filter := append(runOut(now), bson.E{Key: "attempts", Value: bson.D{{Key: "$gte", Value: maxAttempts}}})
	res, err := r.collection.UpdateMany(ctx, filter, bson.D{{Key: "$set", Value: bson.D{
		{Key: "state", Value: string(model.Failed)},
		{Key: "summary", Value: fmt.Sprintf("No Claude run finished it in %d tries.", maxAttempts)},
		{Key: "updatedAt", Value: now},
	}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func claimable(now time.Time, maxAttempts int) bson.D {
	return bson.D{{Key: "$or", Value: bson.A{
		bson.D{{Key: "state", Value: string(model.Pending)}},
		// A run that stopped without resolving it lets it go, while it has claims left.
		append(runOut(now), bson.E{Key: "attempts", Value: bson.D{{Key: "$lt", Value: maxAttempts}}}),
	}}}
}

func (r wordRequests) ClaimNext(ctx context.Context, now, claimedUntil time.Time, maxAttempts int) mo.Result[model.WordRequest] {
	var doc wordRequestDocument
	// A pipeline, so that the Decks the run is shown are copied in the write that claims it.
	err := r.collection.FindOneAndUpdate(ctx,
		claimable(now, maxAttempts),
		mongo.Pipeline{{{Key: "$set", Value: bson.D{
			{Key: "state", Value: string(model.Working)},
			{Key: "claimedUntil", Value: claimedUntil},
			{Key: "updatedAt", Value: now},
			{Key: "attempts", Value: bson.D{{Key: "$add", Value: bson.A{bson.D{{Key: "$ifNull", Value: bson.A{"$attempts", 0}}}, 1}}}},
			{Key: "shownLeeches", Value: bson.D{{Key: "$ifNull", Value: bson.A{"$leeches", bson.A{}}}}},
		}}}},
		options.FindOneAndUpdate().
			SetSort(bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}).
			SetReturnDocument(options.After),
	).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.WordRequest](coreutils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.WordRequest](err)
	}
	return mo.Ok(doc.wordRequest())
}

func (r wordRequests) AnyClaimable(ctx context.Context, now time.Time, maxAttempts int) mo.Result[bool] {
	return r.any(ctx, claimable(now, maxAttempts))
}

func (r wordRequests) AnyClaimed(ctx context.Context, now time.Time) mo.Result[bool] {
	return r.any(ctx, bson.D{
		{Key: "state", Value: string(model.Working)},
		{Key: "claimedUntil", Value: bson.D{{Key: "$gt", Value: now}}},
	})
}

func (r wordRequests) any(ctx context.Context, filter bson.D) mo.Result[bool] {
	err := r.collection.FindOne(ctx, filter, options.FindOne().SetProjection(bson.D{{Key: "_id", Value: 1}})).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Ok(false)
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(true)
}

func (r wordRequests) GetOneByID(ctx context.Context, id string) mo.Result[model.WordRequest] {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return mo.Err[model.WordRequest](coreutils.ErrNotFound)
	}
	var doc wordRequestDocument
	err = r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: oid}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.WordRequest](coreutils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.WordRequest](err)
	}
	return mo.Ok(doc.wordRequest())
}

func toDecks(names []string) []model.Deck {
	decks := make([]model.Deck, len(names))
	for i, name := range names {
		decks[i] = model.Deck(name)
	}
	return decks
}

func fromDecks(decks []model.Deck) []string {
	names := make([]string, len(decks))
	for i, deck := range decks {
		names[i] = string(deck)
	}
	return names
}
