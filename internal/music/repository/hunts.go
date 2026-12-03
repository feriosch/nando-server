package repository

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
)

// NewHunts returns the HuntsRepository over the song_hunts collection in db,
// in which at most one Hunt is open.
func NewHunts(ctx context.Context, db *mongo.Database) (model.HuntsRepository, error) {
	collection := db.Collection("song_hunts")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "open", Value: 1}}, Options: options.Index().SetUnique(true).
			SetPartialFilterExpression(bson.D{{Key: "open", Value: true}})},
		{Keys: bson.D{{Key: "startedAt", Value: -1}}},
		{Keys: bson.D{{Key: "finishedAt", Value: -1}}},
	})
	return hunts{collection: collection}, err
}

// hunts is the song_hunts collection.
type hunts struct {
	collection *mongo.Collection
}

func (r hunts) Insert(ctx context.Context, hunt model.Hunt) (string, error) {
	hunt.ID = bson.NewObjectID().Hex()
	hunt.Open, hunt.FinishedAt = true, nil
	_, err := r.collection.InsertOne(ctx, hunt)
	if mongo.IsDuplicateKeyError(err) {
		return "", model.ErrHuntOpen
	}
	return hunt.ID, err
}

func (r hunts) Find(ctx context.Context, id string) (model.Hunt, error) {
	return r.findOne(ctx, bson.D{{Key: "_id", Value: id}})
}

func (r hunts) FindOpen(ctx context.Context) (model.Hunt, error) {
	return r.findOne(ctx, bson.D{{Key: "open", Value: true}})
}

func (r hunts) findOne(ctx context.Context, filter bson.D, opts ...options.Lister[options.FindOneOptions]) (model.Hunt, error) {
	var hunt model.Hunt
	err := r.collection.FindOne(ctx, filter, opts...).Decode(&hunt)
	return hunt, utils.NotFound(err)
}

// open is the filter of the open Hunt with id.
func open(id string) bson.D {
	return bson.D{{Key: "_id", Value: id}, {Key: "open", Value: true}}
}

func (r hunts) AddSong(ctx context.Context, id, songID string) error {
	return utils.Matched(r.collection.UpdateOne(ctx, open(id),
		bson.D{{Key: "$addToSet", Value: bson.D{{Key: "songIds", Value: songID}}}}))
}

func (r hunts) Finish(ctx context.Context, id string, at time.Time, summary string, errs, askedOther []string) error {
	return utils.Matched(r.collection.UpdateOne(ctx, open(id),
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "open", Value: false}, {Key: "finishedAt", Value: at},
			{Key: "summary", Value: summary}, {Key: "errors", Value: errs}, {Key: "askedOther", Value: askedOther},
		}}}))
}

func (r hunts) Fail(ctx context.Context, id string, at time.Time, why string) error {
	return utils.Matched(r.collection.UpdateOne(ctx, open(id),
		bson.D{
			{Key: "$set", Value: bson.D{{Key: "open", Value: false}, {Key: "finishedAt", Value: at}, {Key: "failed", Value: true}}},
			{Key: "$push", Value: bson.D{{Key: "errors", Value: why}}},
		}))
}

func (r hunts) LastFinished(ctx context.Context, withSongs bool) (model.Hunt, error) {
	filter := bson.D{{Key: "finishedAt", Value: bson.D{{Key: "$ne", Value: nil}}}, {Key: "failed", Value: false}}
	if withSongs {
		filter = append(filter, bson.E{Key: "songIds.0", Value: bson.D{{Key: "$exists", Value: true}}})
	}
	return r.findOne(ctx, filter, options.FindOne().SetSort(bson.D{{Key: "finishedAt", Value: -1}}))
}

func (r hunts) List(ctx context.Context, limit int) ([]model.Hunt, error) {
	cursor, err := r.collection.Find(ctx, bson.D{},
		options.Find().SetSort(bson.D{{Key: "startedAt", Value: -1}, {Key: "_id", Value: -1}}).SetLimit(int64(limit)))
	if err != nil {
		return nil, err
	}
	list := []model.Hunt{}
	return list, cursor.All(ctx, &list)
}
