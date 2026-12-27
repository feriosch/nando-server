package repository

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/career/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

func NewSyncs(db *mongo.Database) model.SyncsRepository {
	return syncs{collection: db.Collection("syncs")}
}

type syncs struct {
	collection *mongo.Collection
}

// read matches the Syncs that read LinkedIn: those with no problem.
var read = bson.E{Key: "problem", Value: bson.D{{Key: "$exists", Value: false}}}

func (r syncs) Insert(ctx context.Context, sync model.Sync) mo.Result[bool] {
	res, err := r.collection.InsertOne(ctx, sync)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r syncs) Read(ctx context.Context, id bson.ObjectID) mo.Result[model.Sync] {
	return r.findOne(ctx, bson.D{{Key: "_id", Value: id}, read}, options.FindOne())
}

func (r syncs) AddThreads(ctx context.Context, id bson.ObjectID, n int) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, id, bson.D{{Key: "$inc", Value: bson.D{{Key: "threads", Value: n}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r syncs) LatestRead(ctx context.Context, n int64) mo.Result[[]model.Sync] {
	return r.find(ctx, bson.D{read}, options.Find().SetSort(bson.D{{Key: "at", Value: -1}}).SetLimit(n))
}

func (r syncs) AllReadSince(ctx context.Context, since time.Time) mo.Result[[]model.Sync] {
	return r.find(ctx, bson.D{read, {Key: "at", Value: bson.D{{Key: "$gte", Value: since}}}},
		options.Find().SetSort(bson.D{{Key: "at", Value: 1}}))
}

func (r syncs) FirstProblemAfter(ctx context.Context, kind string, after time.Time) mo.Result[model.Sync] {
	return r.findOne(ctx,
		bson.D{{Key: "problem.kind", Value: kind}, {Key: "at", Value: bson.D{{Key: "$gt", Value: after}}}},
		options.FindOne().SetSort(bson.D{{Key: "at", Value: 1}}))
}

func (r syncs) FirstRead(ctx context.Context) mo.Result[model.Sync] {
	return r.findOne(ctx, bson.D{read}, options.FindOne().SetSort(bson.D{{Key: "at", Value: 1}}))
}

func (r syncs) findOne(ctx context.Context, filter bson.D, opts *options.FindOneOptionsBuilder) mo.Result[model.Sync] {
	var sync model.Sync
	err := r.collection.FindOne(ctx, filter, opts).Decode(&sync)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Sync](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Sync](err)
	}
	return mo.Ok(sync)
}

func (r syncs) find(ctx context.Context, filter bson.D, opts *options.FindOptionsBuilder) mo.Result[[]model.Sync] {
	cursor, err := r.collection.Find(ctx, filter, opts)
	if err != nil {
		return mo.Err[[]model.Sync](err)
	}
	found := []model.Sync{}
	if err := cursor.All(ctx, &found); err != nil {
		return mo.Err[[]model.Sync](err)
	}
	return mo.Ok(found)
}
