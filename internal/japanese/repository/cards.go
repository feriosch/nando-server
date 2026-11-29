package repository

import (
	"context"
	"errors"
	"time"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
)

// NewCards returns the CardsRepository over the cards collection in db,
// first creating any indexes it lacks.
func NewCards(ctx context.Context, db *mongo.Database) (model.CardsRepository, error) {
	collection := db.Collection("cards")
	// One Card per Word and Deck.
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "wordId", Value: 1}, {Key: "deck", Value: 1}},
		Options: options.Index().SetUnique(true).SetName("word_deck"),
	})
	if err != nil {
		return nil, err
	}
	return cards{collection: collection}, nil
}

// cards is the cards collection.
type cards struct {
	collection *mongo.Collection
}

// cardDocument is a Card as it is stored.
type cardDocument struct {
	ID             bson.ObjectID    `bson:"_id"`
	WordID         string           `bson:"wordId"`
	Deck           string           `bson:"deck"`
	Schedule       scheduleDocument `bson:"schedule"`
	FirstReviewDay string           `bson:"firstReviewDay,omitempty"`
	Leech          bool             `bson:"leech,omitempty"`
}

// scheduleDocument is a Card's FSRS state as it is stored.
type scheduleDocument struct {
	State          int       `bson:"state"`
	Due            time.Time `bson:"due"`
	Stability      float64   `bson:"stability"`
	Difficulty     float64   `bson:"difficulty"`
	ScheduledDays  uint64    `bson:"scheduledDays"`
	Reps           uint64    `bson:"reps"`
	Lapses         uint64    `bson:"lapses"`
	LastReview     time.Time `bson:"lastReview,omitempty"`
	RemainingSteps int       `bson:"remainingSteps"`
}

func toScheduleDocument(c fsrs.Card) scheduleDocument {
	return scheduleDocument{
		State: int(c.State), Due: c.Due, Stability: c.Stability, Difficulty: c.Difficulty,
		ScheduledDays: c.ScheduledDays, Reps: c.Reps, Lapses: c.Lapses, LastReview: c.LastReview,
		RemainingSteps: c.RemainingSteps,
	}
}

func (d scheduleDocument) schedule() fsrs.Card {
	return fsrs.Card{
		State: fsrs.State(d.State), Due: d.Due, Stability: d.Stability, Difficulty: d.Difficulty,
		ScheduledDays: d.ScheduledDays, Reps: d.Reps, Lapses: d.Lapses, LastReview: d.LastReview,
		RemainingSteps: d.RemainingSteps,
	}
}

func toCardDocument(card model.Card) (cardDocument, error) {
	doc := cardDocument{
		WordID: card.WordID, Deck: string(card.Deck), Schedule: toScheduleDocument(card.Schedule),
		FirstReviewDay: card.FirstReviewDay, Leech: card.Leech,
	}
	if card.ID == "" {
		doc.ID = bson.NewObjectID()
		return doc, nil
	}
	id, err := bson.ObjectIDFromHex(card.ID)
	if err != nil {
		return cardDocument{}, coreutils.ErrNotFound
	}
	doc.ID = id
	return doc, nil
}

func (d cardDocument) card() model.Card {
	return model.Card{
		ID: d.ID.Hex(), WordID: d.WordID, Deck: model.Deck(d.Deck), Schedule: d.Schedule.schedule(),
		FirstReviewDay: d.FirstReviewDay, Leech: d.Leech,
	}
}

func (r cards) GetAll(ctx context.Context) ([]model.Card, error) {
	cursor, err := r.collection.Find(ctx, bson.D{})
	if err != nil {
		return nil, err
	}
	var docs []cardDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	list := make([]model.Card, len(docs))
	for i, d := range docs {
		list[i] = d.card()
	}
	return list, nil
}

func (r cards) ClearLeech(ctx context.Context, wordID string, deck model.Deck) error {
	_, err := r.collection.UpdateOne(ctx, bson.D{{Key: "wordId", Value: wordID}, {Key: "deck", Value: string(deck)}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "leech", Value: false}}}})
	return err
}

func (r cards) GetManyByWord(ctx context.Context, wordID string) ([]model.Card, error) {
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "wordId", Value: wordID}}, options.Find().SetSort(bson.D{{Key: "deck", Value: -1}}))
	if err != nil {
		return nil, err
	}
	var docs []cardDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, err
	}
	list := make([]model.Card, len(docs))
	for i, d := range docs {
		list[i] = d.card()
	}
	return list, nil
}

func (r cards) DeleteByWord(ctx context.Context, wordID string) error {
	_, err := r.collection.DeleteMany(ctx, bson.D{{Key: "wordId", Value: wordID}})
	return err
}

func (r cards) GetOneByID(ctx context.Context, id string) (model.Card, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return model.Card{}, coreutils.ErrNotFound
	}
	var doc cardDocument
	err = r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: oid}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return model.Card{}, coreutils.ErrNotFound
	}
	if err != nil {
		return model.Card{}, err
	}
	return doc.card(), nil
}

func (r cards) InsertMany(ctx context.Context, list []model.Card) error {
	if len(list) == 0 {
		return nil
	}
	docs := make([]any, len(list))
	for i, card := range list {
		doc, err := toCardDocument(model.Card{WordID: card.WordID, Deck: card.Deck, Schedule: card.Schedule})
		if err != nil {
			return err
		}
		docs[i] = doc
	}
	_, err := r.collection.InsertMany(ctx, docs, options.InsertMany().SetOrdered(false))
	if err != nil && !onlyDuplicateKeys(err) {
		return err
	}
	return nil
}

// onlyDuplicateKeys reports whether every write err failed broke a unique
// index, as when another request inserted the same Cards first.
func onlyDuplicateKeys(err error) bool {
	var bulk mongo.BulkWriteException
	if !errors.As(err, &bulk) || bulk.WriteConcernError != nil || len(bulk.WriteErrors) == 0 {
		return false
	}
	for _, e := range bulk.WriteErrors {
		if !e.HasErrorCode(11000) {
			return false
		}
	}
	return true
}

func (r cards) Save(ctx context.Context, card model.Card) error {
	doc, err := toCardDocument(card)
	if err != nil {
		return err
	}
	set := bson.D{{Key: "schedule", Value: doc.Schedule}, {Key: "leech", Value: doc.Leech}}
	update := bson.D{{Key: "$set", Value: set}}
	if card.FirstReviewDay == "" {
		update = append(update, bson.E{Key: "$unset", Value: bson.D{{Key: "firstReviewDay", Value: ""}}})
	} else {
		set = append(set, bson.E{Key: "firstReviewDay", Value: card.FirstReviewDay})
		update[0].Value = set
	}
	result, err := r.collection.UpdateByID(ctx, doc.ID, update)
	if err != nil {
		return err
	}
	if result.MatchedCount == 0 {
		return coreutils.ErrNotFound
	}
	return nil
}
