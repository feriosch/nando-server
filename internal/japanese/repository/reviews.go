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

// NewReviews returns the ReviewsRepository over the reviews collection in
// db, first creating any indexes it lacks.
func NewReviews(ctx context.Context, db *mongo.Database) (model.ReviewsRepository, error) {
	collection := db.Collection("reviews")
	// A Deck's Reviews are counted by Review Day.
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "deck", Value: 1}, {Key: "reviewDay", Value: 1}},
		Options: options.Index().SetName("deck_review_day"),
	})
	if err != nil {
		return nil, err
	}
	// A Card's Reviews are counted for its Word's page and deleted with it.
	_, err = collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "cardId", Value: 1}},
		Options: options.Index().SetName("card"),
	})
	if err != nil {
		return nil, err
	}
	return reviews{collection: collection}, nil
}

// reviews is the reviews collection.
type reviews struct {
	collection *mongo.Collection
}

// reviewDocument is a Review as it is stored.
type reviewDocument struct {
	ID        bson.ObjectID `bson:"_id"`
	CardID    string        `bson:"cardId"`
	Deck      string        `bson:"deck"`
	Grade     int           `bson:"grade"`
	At        time.Time     `bson:"at"`
	ReviewDay string        `bson:"reviewDay"`
	// Before is the Card's schedule and first Review Day before the grade.
	Before               scheduleDocument `bson:"before"`
	BeforeFirstReviewDay string           `bson:"beforeFirstReviewDay,omitempty"`
	BeforeLeech          bool             `bson:"beforeLeech,omitempty"`
}

func (r reviews) Insert(ctx context.Context, review model.Review) (string, error) {
	doc := reviewDocument{
		ID: bson.NewObjectID(), CardID: review.CardID, Deck: string(review.Deck), Grade: int(review.Grade),
		At: review.At, ReviewDay: review.ReviewDay, Before: toScheduleDocument(review.Before.Schedule),
		BeforeFirstReviewDay: review.Before.FirstReviewDay, BeforeLeech: review.Before.Leech,
	}
	if _, err := r.collection.InsertOne(ctx, doc); err != nil {
		return "", err
	}
	return doc.ID.Hex(), nil
}

func (r reviews) GetOneByID(ctx context.Context, id string) (model.Review, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return model.Review{}, coreutils.ErrNotFound
	}
	var doc reviewDocument
	err = r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: oid}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return model.Review{}, coreutils.ErrNotFound
	}
	if err != nil {
		return model.Review{}, err
	}
	deck := model.Deck(doc.Deck)
	return model.Review{
		ID: doc.ID.Hex(), CardID: doc.CardID, Deck: deck, Grade: fsrs.Rating(doc.Grade), At: doc.At,
		ReviewDay: doc.ReviewDay,
		Before: model.Card{
			ID: doc.CardID, Deck: deck, Schedule: doc.Before.schedule(), FirstReviewDay: doc.BeforeFirstReviewDay,
			Leech: doc.BeforeLeech,
		},
	}, nil
}

func (r reviews) Delete(ctx context.Context, id string) error {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return coreutils.ErrNotFound
	}
	_, err = r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: oid}})
	return err
}

func (r reviews) CountByCard(ctx context.Context, cardID string) (int, error) {
	n, err := r.collection.CountDocuments(ctx, bson.D{{Key: "cardId", Value: cardID}})
	return int(n), err
}

func (r reviews) DeleteByCards(ctx context.Context, cardIDs []string) error {
	if len(cardIDs) == 0 {
		return nil
	}
	_, err := r.collection.DeleteMany(ctx, bson.D{{Key: "cardId", Value: bson.D{{Key: "$in", Value: cardIDs}}}})
	return err
}

func (r reviews) CountByDay(ctx context.Context, deck model.Deck, day string) (int, error) {
	n, err := r.collection.CountDocuments(ctx, bson.D{{Key: "deck", Value: string(deck)}, {Key: "reviewDay", Value: day}})
	return int(n), err
}
