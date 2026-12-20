package repository

import (
	"context"
	"errors"
	"time"

	fsrs "github.com/open-spaced-repetition/go-fsrs/v4"
	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
)

func NewReviews(ctx context.Context, db *mongo.Database) mo.Result[model.ReviewsRepository] {
	collection := db.Collection("reviews")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "deck", Value: 1}, {Key: "reviewDay", Value: 1}},
		Options: options.Index().SetName("deck_review_day"),
	})
	if err != nil {
		return mo.Err[model.ReviewsRepository](err)
	}
	_, err = collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "cardId", Value: 1}},
		Options: options.Index().SetName("card"),
	})
	if err != nil {
		return mo.Err[model.ReviewsRepository](err)
	}
	return mo.Ok[model.ReviewsRepository](reviews{collection: collection})
}

type reviews struct {
	collection *mongo.Collection
}

type reviewDocument struct {
	ID        bson.ObjectID `bson:"_id"`
	CardID    string        `bson:"cardId"`
	Deck      string        `bson:"deck"`
	Grade     int           `bson:"grade"`
	At        time.Time     `bson:"at"`
	ReviewDay string        `bson:"reviewDay"`
	// Before and the two after it are the Card before the grade.
	Before               scheduleDocument `bson:"before"`
	BeforeFirstReviewDay string           `bson:"beforeFirstReviewDay,omitempty"`
	BeforeLeech          bool             `bson:"beforeLeech,omitempty"`
}

func (r reviews) Insert(ctx context.Context, review model.Review) mo.Result[string] {
	doc := reviewDocument{
		ID: bson.NewObjectID(), CardID: review.CardID, Deck: string(review.Deck), Grade: int(review.Grade),
		At: review.At, ReviewDay: review.ReviewDay, Before: toScheduleDocument(review.Before.Schedule),
		BeforeFirstReviewDay: review.Before.FirstReviewDay, BeforeLeech: review.Before.Leech,
	}
	if _, err := r.collection.InsertOne(ctx, doc); err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(doc.ID.Hex())
}

func (r reviews) GetOneByID(ctx context.Context, id string) mo.Result[model.Review] {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return mo.Err[model.Review](coreutils.ErrNotFound)
	}
	var doc reviewDocument
	err = r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: oid}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Review](coreutils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Review](err)
	}
	deck := model.Deck(doc.Deck)
	return mo.Ok(model.Review{
		ID: doc.ID.Hex(), CardID: doc.CardID, Deck: deck, Grade: fsrs.Rating(doc.Grade), At: doc.At,
		ReviewDay: doc.ReviewDay,
		Before: model.Card{
			ID: doc.CardID, Deck: deck, Schedule: doc.Before.schedule(), FirstReviewDay: doc.BeforeFirstReviewDay,
			Leech: doc.BeforeLeech,
		},
	})
}

func (r reviews) Delete(ctx context.Context, id string) mo.Result[bool] {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return mo.Err[bool](coreutils.ErrNotFound)
	}
	res, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: oid}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r reviews) CountByCard(ctx context.Context, cardID string) mo.Result[int] {
	n, err := r.collection.CountDocuments(ctx, bson.D{{Key: "cardId", Value: cardID}})
	if err != nil {
		return mo.Err[int](err)
	}
	return mo.Ok(int(n))
}

func (r reviews) DeleteByCards(ctx context.Context, cardIDs []string) mo.Result[bool] {
	if len(cardIDs) == 0 {
		return mo.Ok(true)
	}
	res, err := r.collection.DeleteMany(ctx, bson.D{{Key: "cardId", Value: bson.D{{Key: "$in", Value: cardIDs}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r reviews) CountByDay(ctx context.Context, deck model.Deck, day string) mo.Result[int] {
	n, err := r.collection.CountDocuments(ctx, bson.D{{Key: "deck", Value: string(deck)}, {Key: "reviewDay", Value: day}})
	if err != nil {
		return mo.Err[int](err)
	}
	return mo.Ok(int(n))
}
