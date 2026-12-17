package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/calories/model"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

func NewWeighIns(db *mongo.Database) model.WeighInsRepository {
	return weighIns{collection: db.Collection("weigh_ins")}
}

type weighIns struct {
	collection *mongo.Collection
}

func (r weighIns) Save(ctx context.Context, weighIn model.WeighIn) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: weighIn.Week}}, weighIn, options.Replace().SetUpsert(true))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r weighIns) List(ctx context.Context) mo.Result[[]model.WeighIn] {
	cursor, err := r.collection.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}))
	if err != nil {
		return mo.Err[[]model.WeighIn](err)
	}
	var list []model.WeighIn
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[[]model.WeighIn](err)
	}
	return mo.Ok(list)
}

func (r weighIns) Delete(ctx context.Context, week coremodel.Day) mo.Result[bool] {
	deletion, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: week}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(deletion.Acknowledged)
}

func (r weighIns) FindLatest(ctx context.Context) mo.Result[model.WeighIn] {
	var weighIn model.WeighIn
	err := r.collection.FindOne(ctx, bson.D{}, options.FindOne().SetSort(bson.D{{Key: "_id", Value: -1}})).Decode(&weighIn)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.WeighIn](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.WeighIn](err)
	}
	return mo.Ok(weighIn)
}

func (r weighIns) Find(ctx context.Context, week coremodel.Day) mo.Result[model.WeighIn] {
	var weighIn model.WeighIn
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: week}}).Decode(&weighIn)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.WeighIn](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.WeighIn](err)
	}
	return mo.Ok(weighIn)
}
