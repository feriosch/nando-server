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

// NewSessions returns the SessionsRepository over the sessions collection in
// db, first creating any indexes it lacks.
func NewSessions(ctx context.Context, db *mongo.Database) mo.Result[model.SessionsRepository] {
	collection := db.Collection("sessions")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		utils.ExpiresAtIndex,
		{Keys: bson.D{{Key: "tokenHash", Value: 1}}, Options: options.Index().SetUnique(true)},
	})
	if err != nil {
		return mo.Err[model.SessionsRepository](err)
	}
	return mo.Ok[model.SessionsRepository](sessions{collection: collection})
}

// sessions is the sessions collection.
type sessions struct {
	collection *mongo.Collection
}

func (r sessions) Insert(ctx context.Context, session model.Session) mo.Result[bool] {
	insertion, err := r.collection.InsertOne(ctx, session)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(insertion.Acknowledged)
}

func (r sessions) Find(ctx context.Context, tokenHash []byte, now time.Time) mo.Result[model.Session] {
	var session model.Session
	filter := bson.D{{Key: "tokenHash", Value: tokenHash}, utils.Unexpired(now)}
	err := r.collection.FindOne(ctx, filter).Decode(&session)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Session](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Session](err)
	}
	return mo.Ok(session)
}

func (r sessions) List(ctx context.Context, now time.Time) mo.Result[[]model.Session] {
	filter := bson.D{utils.Unexpired(now)}
	findOptions := options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}})
	cursor, err := r.collection.Find(ctx, filter, findOptions)
	if err != nil {
		return mo.Err[[]model.Session](err)
	}
	var list []model.Session
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[[]model.Session](err)
	}
	return mo.Ok(list)
}

func (r sessions) Renew(ctx context.Context, id string, renewedAt, expiresAt time.Time) mo.Result[bool] {
	update := bson.D{
		{
			Key: "$set", Value: bson.D{
				{Key: "renewedAt", Value: renewedAt},
				{Key: "expiresAt", Value: expiresAt},
			},
		},
	}
	res, err := r.collection.UpdateByID(ctx, id, update)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r sessions) Delete(ctx context.Context, id string) mo.Result[bool] {
	deletion, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(deletion.Acknowledged)
}
