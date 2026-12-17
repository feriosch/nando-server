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

// NewConnectors returns the ConnectorsRepository over the connectors
// collection in db, first creating any indexes it lacks.
func NewConnectors(ctx context.Context, db *mongo.Database) mo.Result[model.ConnectorsRepository] {
	collection := db.Collection("connectors")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "accessTokenHash", Value: 1}}},
		{Keys: bson.D{{Key: "refreshTokenHash", Value: 1}}},
		{Keys: bson.D{{Key: "retiredRefreshTokenHashes", Value: 1}}},
		{Keys: bson.D{{Key: "clientId", Value: 1}}},
	})
	if err != nil {
		return mo.Err[model.ConnectorsRepository](err)
	}
	return mo.Ok[model.ConnectorsRepository](connectors{collection: collection})
}

// maxRetiredRefreshTokens is how many replaced refresh tokens a Connector
// remembers, to recognise one used again.
const maxRetiredRefreshTokens = 100

// connectors is the connectors collection.
type connectors struct {
	collection *mongo.Collection
}

func (r connectors) Insert(ctx context.Context, connector model.Connector) mo.Result[bool] {
	insertion, err := r.collection.InsertOne(ctx, connector)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok[bool](insertion.Acknowledged)
}

func (r connectors) SetTokens(ctx context.Context, id string, tokens model.ConnectorTokens) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, id, bson.D{{Key: "$set", Value: tokens}})
	if err == nil && res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok[bool](res.Acknowledged)
}

func (r connectors) FindByAccessToken(ctx context.Context, hash []byte, now time.Time) mo.Result[model.Connector] {
	var connector model.Connector
	filter := bson.D{
		{Key: "accessTokenHash", Value: hash},
		{Key: "accessExpiresAt", Value: bson.D{{Key: "$gt", Value: now}}},
	}
	err := r.collection.FindOne(ctx, filter).Decode(&connector)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Connector](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Connector](err)
	}
	return mo.Ok(connector)
}

func (r connectors) FindByRefreshToken(ctx context.Context, hash []byte) mo.Result[model.Connector] {
	var connector model.Connector
	filter := bson.D{
		{Key: "refreshTokenHash", Value: hash},
	}
	err := r.collection.FindOne(ctx, filter).Decode(&connector)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Connector](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Connector](err)
	}
	return mo.Ok(connector)
}

func (r connectors) FindByRetiredRefreshToken(ctx context.Context, hash []byte) mo.Result[model.Connector] {
	var connector model.Connector
	filter := bson.D{{Key: "retiredRefreshTokenHashes", Value: hash}}
	err := r.collection.FindOne(ctx, filter).Decode(&connector)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Connector](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Connector](err)
	}
	return mo.Ok(connector)
}

func (r connectors) FindByID(ctx context.Context, id string) mo.Result[model.Connector] {
	var connector model.Connector
	filter := bson.D{{Key: "_id", Value: id}}
	err := r.collection.FindOne(ctx, filter).Decode(&connector)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Connector](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Connector](err)
	}
	return mo.Ok(connector)
}

func (r connectors) Rotate(ctx context.Context, id string, oldHash []byte, tokens model.ConnectorTokens) mo.Result[bool] {
	filter := bson.D{{Key: "_id", Value: id}, {Key: "refreshTokenHash", Value: oldHash}}
	update := bson.D{
		{Key: "$set", Value: tokens},
		{Key: "$push", Value: bson.D{{Key: "retiredRefreshTokenHashes", Value: bson.D{
			{Key: "$each", Value: bson.A{oldHash}},
			{Key: "$slice", Value: -maxRetiredRefreshTokens},
		}}}},
	}
	res, err := r.collection.UpdateOne(ctx, filter, update)
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(true)
}

func (r connectors) Delete(ctx context.Context, id string) mo.Result[bool] {
	deletion, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(deletion.Acknowledged)
}

func (r connectors) List(ctx context.Context) mo.Result[[]model.Connector] {
	cursor, err := r.collection.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "approvedAt", Value: 1}}))
	if err != nil {
		return mo.Err[[]model.Connector](err)
	}
	var list []model.Connector
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[[]model.Connector](err)
	}
	return mo.Ok(list)
}

func (r connectors) MarkUsed(ctx context.Context, id string, at time.Time) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, id, bson.D{{Key: "$set", Value: bson.D{{Key: "lastUsedAt", Value: at}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r connectors) CountForClient(ctx context.Context, clientID string) mo.Result[int64] {
	count, err := r.collection.CountDocuments(ctx, bson.D{{Key: "clientId", Value: clientID}})
	if err != nil {
		return mo.Err[int64](err)
	}
	return mo.Ok(count)
}
