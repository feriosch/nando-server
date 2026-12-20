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
	"github.com/feriosch/nando-server/internal/music/model"
)

func NewHunts(ctx context.Context, db *mongo.Database) mo.Result[model.HuntsRepository] {
	collection := db.Collection("song_hunts")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "open", Value: 1}}, Options: options.Index().SetUnique(true).
			SetPartialFilterExpression(bson.D{{Key: "open", Value: true}})},
		{Keys: bson.D{{Key: "startedAt", Value: -1}}},
		{Keys: bson.D{{Key: "finishedAt", Value: -1}}},
	})
	if err != nil {
		return mo.Err[model.HuntsRepository](err)
	}
	return mo.Ok[model.HuntsRepository](hunts{collection: collection})
}

type hunts struct {
	collection *mongo.Collection
}

func (r hunts) Insert(ctx context.Context, hunt model.Hunt) mo.Result[string] {
	hunt.ID = bson.NewObjectID().Hex()
	hunt.Open, hunt.FinishedAt = true, mo.None[time.Time]()
	_, err := r.collection.InsertOne(ctx, hunt)
	if mongo.IsDuplicateKeyError(err) {
		return mo.Err[string](model.ErrHuntOpen)
	}
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(hunt.ID)
}

func (r hunts) Find(ctx context.Context, id string) mo.Result[model.Hunt] {
	return r.findOne(ctx, bson.D{{Key: "_id", Value: id}})
}

func (r hunts) FindOpen(ctx context.Context) mo.Result[model.Hunt] {
	return r.findOne(ctx, bson.D{{Key: "open", Value: true}})
}

func (r hunts) findOne(ctx context.Context, filter bson.D, opts ...options.Lister[options.FindOneOptions]) mo.Result[model.Hunt] {
	var hunt model.Hunt
	err := r.collection.FindOne(ctx, filter, opts...).Decode(&hunt)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Hunt](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Hunt](err)
	}
	return mo.Ok(hunt)
}

// updateOpen changes the open Hunt with id.
func (r hunts) updateOpen(ctx context.Context, id string, update bson.D) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}, {Key: "open", Value: true}}, update)
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r hunts) AddSong(ctx context.Context, id, songID string) mo.Result[bool] {
	return r.updateOpen(ctx, id, bson.D{{Key: "$addToSet", Value: bson.D{{Key: "songIds", Value: songID}}}})
}

func (r hunts) Finish(ctx context.Context, id string, at time.Time, summary string, errs, askedOther []string) mo.Result[bool] {
	return r.updateOpen(ctx, id, bson.D{{Key: "$set", Value: bson.D{
		{Key: "open", Value: false}, {Key: "finishedAt", Value: at},
		{Key: "summary", Value: summary}, {Key: "errors", Value: errs}, {Key: "askedOther", Value: askedOther},
	}}})
}

func (r hunts) Fail(ctx context.Context, id string, at time.Time, why string) mo.Result[bool] {
	return r.updateOpen(ctx, id, bson.D{
		{Key: "$set", Value: bson.D{{Key: "open", Value: false}, {Key: "finishedAt", Value: at}, {Key: "failed", Value: true}}},
		{Key: "$push", Value: bson.D{{Key: "errors", Value: why}}},
	})
}

func (r hunts) LastFinished(ctx context.Context, withSongs bool) mo.Result[model.Hunt] {
	filter := bson.D{{Key: "finishedAt", Value: bson.D{{Key: "$ne", Value: nil}}}, {Key: "failed", Value: false}}
	if withSongs {
		filter = append(filter, bson.E{Key: "songIds.0", Value: bson.D{{Key: "$exists", Value: true}}})
	}
	return r.findOne(ctx, filter, options.FindOne().SetSort(bson.D{{Key: "finishedAt", Value: -1}}))
}

func (r hunts) List(ctx context.Context, limit int) mo.Result[[]model.Hunt] {
	cursor, err := r.collection.Find(ctx, bson.D{},
		options.Find().SetSort(bson.D{{Key: "startedAt", Value: -1}, {Key: "_id", Value: -1}}).SetLimit(int64(limit)))
	if err != nil {
		return mo.Err[[]model.Hunt](err)
	}
	list := []model.Hunt{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.Hunt](err)
	}
	return mo.Ok(list)
}
