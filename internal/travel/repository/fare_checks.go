package repository

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

func NewFareChecks(db *mongo.Database) model.FareChecksRepository {
	return fareChecks{collection: db.Collection("fare_checks")}
}

type fareChecks struct {
	collection *mongo.Collection
}

func (r fareChecks) Insert(ctx context.Context, check model.FareCheck) mo.Result[string] {
	check.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, check)
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(check.ID)
}

func (r fareChecks) Find(ctx context.Context, id string) mo.Result[model.FareCheck] {
	var doc model.FareCheck
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.FareCheck](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.FareCheck](err)
	}
	return mo.Ok(doc)
}

func (r fareChecks) Finish(ctx context.Context, id string, at time.Time, sources []string, summary string, errs []string) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}, {Key: "finishedAt", Value: nil}}, bson.D{{Key: "$set", Value: bson.D{
		{Key: "finishedAt", Value: at}, {Key: "sources", Value: sources},
		{Key: "summary", Value: summary}, {Key: "errors", Value: errs},
	}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r fareChecks) LastFinished(ctx context.Context, kind model.FareCheckKind) mo.Result[mo.Option[time.Time]] {
	var check model.FareCheck
	err := r.collection.FindOne(ctx,
		bson.D{{Key: "kind", Value: kind}, {Key: "finishedAt", Value: bson.D{{Key: "$ne", Value: nil}}}},
		options.FindOne().SetSort(bson.D{{Key: "finishedAt", Value: -1}})).Decode(&check)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Ok(mo.None[time.Time]())
	}
	if err != nil {
		return mo.Err[mo.Option[time.Time]](err)
	}
	return mo.Ok(check.FinishedAt)
}
