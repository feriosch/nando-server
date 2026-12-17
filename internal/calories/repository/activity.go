package repository

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/calories/model"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

func NewHealthSyncs(ctx context.Context, db *mongo.Database) mo.Result[model.HealthSyncsRepository] {
	collection := db.Collection("health_syncs")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "syncedAt", Value: -1}}})
	if err != nil {
		return mo.Err[model.HealthSyncsRepository](err)
	}
	return mo.Ok[model.HealthSyncsRepository](healthSyncs{collection: collection})
}

type healthSyncs struct {
	collection *mongo.Collection
}

func (r healthSyncs) Save(ctx context.Context, sync model.HealthSync) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: sync.Day}}, sync, options.Replace().SetUpsert(true))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r healthSyncs) ListBetween(ctx context.Context, from, to coremodel.Day) mo.Result[[]model.HealthSync] {
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "_id", Value: bson.D{{Key: "$gte", Value: from}, {Key: "$lte", Value: to}}}})
	if err != nil {
		return mo.Err[[]model.HealthSync](err)
	}
	var list []model.HealthSync
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[[]model.HealthSync](err)
	}
	return mo.Ok(list)
}

func (r healthSyncs) LastSyncedAt(ctx context.Context) mo.Result[time.Time] {
	var sync model.HealthSync
	err := r.collection.FindOne(ctx, bson.D{{Key: "corrected", Value: bson.D{{Key: "$ne", Value: true}}}},
		options.FindOne().SetSort(bson.D{{Key: "syncedAt", Value: -1}})).Decode(&sync)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[time.Time](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[time.Time](err)
	}
	return mo.Ok(sync.SyncedAt)
}

func NewTreadmillWalks(ctx context.Context, db *mongo.Database) mo.Result[model.TreadmillWalksRepository] {
	collection := db.Collection("treadmill_walks")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "day", Value: 1}, {Key: "loggedAt", Value: 1}}})
	if err != nil {
		return mo.Err[model.TreadmillWalksRepository](err)
	}
	return mo.Ok[model.TreadmillWalksRepository](treadmillWalks{collection: collection})
}

type treadmillWalks struct {
	collection *mongo.Collection
}

func (r treadmillWalks) Insert(ctx context.Context, walk model.TreadmillWalk) mo.Result[string] {
	walk.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, walk)
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(walk.ID)
}

func (r treadmillWalks) Find(ctx context.Context, id string) mo.Result[model.TreadmillWalk] {
	var walk model.TreadmillWalk
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&walk)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.TreadmillWalk](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.TreadmillWalk](err)
	}
	return mo.Ok(walk)
}

func (r treadmillWalks) Update(ctx context.Context, walk model.TreadmillWalk) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, walk.ID, bson.D{{Key: "$set", Value: bson.D{
		{Key: "km", Value: walk.Km},
		{Key: "steps", Value: walk.Steps},
		{Key: "kcal", Value: walk.Kcal},
		{Key: "kcalEstimated", Value: walk.KcalEstimated},
	}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r treadmillWalks) Delete(ctx context.Context, id string) mo.Result[bool] {
	deletion, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(deletion.Acknowledged)
}

func (r treadmillWalks) ListBetween(ctx context.Context, from, to coremodel.Day) mo.Result[[]model.TreadmillWalk] {
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "day", Value: bson.D{{Key: "$gte", Value: from}, {Key: "$lte", Value: to}}}},
		options.Find().SetSort(bson.D{{Key: "day", Value: 1}, {Key: "loggedAt", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return mo.Err[[]model.TreadmillWalk](err)
	}
	var list []model.TreadmillWalk
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[[]model.TreadmillWalk](err)
	}
	return mo.Ok(list)
}
