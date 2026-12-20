package repository

import (
	"context"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/calories/model"
)

func NewDailyLimits(db *mongo.Database) model.DailyLimitsRepository {
	return dailyLimits{collection: db.Collection("daily_limits")}
}

type dailyLimits struct {
	collection *mongo.Collection
}

func (r dailyLimits) Save(ctx context.Context, limit model.DailyLimit) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: limit.EffectiveFrom}}, limit, options.Replace().SetUpsert(true))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r dailyLimits) List(ctx context.Context) mo.Result[model.DailyLimits] {
	cursor, err := r.collection.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return mo.Err[model.DailyLimits](err)
	}
	var list model.DailyLimits
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[model.DailyLimits](err)
	}
	return mo.Ok(list)
}
