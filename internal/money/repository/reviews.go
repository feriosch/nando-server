package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/money/model"
)

func NewReviews(db *mongo.Database) model.ReviewsRepository {
	return reviews{collection: db.Collection("reviews")}
}

type reviews struct {
	collection *mongo.Collection
}

func (r reviews) From(ctx context.Context, month string) mo.Result[string] {
	var doc struct {
		Month string `bson:"month"`
	}
	err := r.collection.FindOneAndUpdate(ctx, bson.D{{Key: "_id", Value: "from"}},
		bson.D{{Key: "$setOnInsert", Value: bson.D{{Key: "month", Value: month}}}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&doc)
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(doc.Month)
}

func (r reviews) Asked(ctx context.Context, month string) mo.Result[string] {
	var doc struct {
		On string `bson:"askedOn"`
	}
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: month}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Ok("")
	}
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(doc.On)
}

func (r reviews) Record(ctx context.Context, month, day string) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: month}},
		bson.D{{Key: "$setOnInsert", Value: bson.D{{Key: "askedOn", Value: day}}}}, options.UpdateOne().SetUpsert(true))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
