package repository

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// NewSyncKeys returns the SyncKeysRepository over the sync_keys collection in
// db, first creating any indexes it lacks.
func NewSyncKeys(ctx context.Context, db *mongo.Database) mo.Result[model.SyncKeysRepository] {
	collection := db.Collection("sync_keys")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "keyHash", Value: 1}},
		Options: options.Index().SetUnique(true),
	})
	if err != nil {
		return mo.Err[model.SyncKeysRepository](err)
	}
	return mo.Ok[model.SyncKeysRepository](syncKeys{collection: collection})
}

// syncKeys is the sync_keys collection.
type syncKeys struct {
	collection *mongo.Collection
}

func (r syncKeys) Insert(ctx context.Context, key model.SyncKey) mo.Result[bool] {
	insertion, err := r.collection.InsertOne(ctx, key)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(insertion.Acknowledged)
}

func (r syncKeys) FindByKey(ctx context.Context, hash []byte) mo.Result[model.SyncKey] {
	var key model.SyncKey
	filter := bson.D{{Key: "keyHash", Value: hash}}
	err := r.collection.FindOne(ctx, filter).Decode(&key)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.SyncKey](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.SyncKey](err)
	}
	return mo.Ok(key)
}

func (r syncKeys) List(ctx context.Context) mo.Result[[]model.SyncKey] {
	cursor, err := r.collection.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return mo.Err[[]model.SyncKey](err)
	}
	list := []model.SyncKey{}
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[[]model.SyncKey](err)
	}
	return mo.Ok(list)
}

func (r syncKeys) MarkUsed(ctx context.Context, id string, at time.Time) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, id, bson.D{{Key: "$set", Value: bson.D{{Key: "lastUsedAt", Value: at}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r syncKeys) Delete(ctx context.Context, id string) mo.Result[bool] {
	deletion, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(deletion.Acknowledged)
}
