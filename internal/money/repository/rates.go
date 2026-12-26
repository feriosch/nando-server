package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/money/model"
)

func NewRates(db *mongo.Database) model.RatesRepository {
	return rates{collection: db.Collection("rates")}
}

type rates struct {
	collection *mongo.Collection
}

func (r rates) Find(ctx context.Context, month string) mo.Result[model.Rate] {
	var rate model.Rate
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: month}}).Decode(&rate)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Rate](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Rate](err)
	}
	return mo.Ok(rate)
}

func (r rates) Insert(ctx context.Context, rate model.Rate) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: rate.Month}},
		bson.D{{Key: "$setOnInsert", Value: bson.D{{Key: "average", Value: rate.Average}, {Key: "monthEnd", Value: rate.MonthEnd}}}},
		options.UpdateOne().SetUpsert(true))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
