package repository

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// NewOAuthClients returns the OAuthClientsRepository over the oauth_clients
// collection in db, first creating any indexes it lacks.
func NewOAuthClients(ctx context.Context, db *mongo.Database) mo.Result[model.OAuthClientsRepository] {
	collection := db.Collection("oauth_clients")
	if _, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{utils.ExpiresAtIndex}); err != nil {
		return mo.Err[model.OAuthClientsRepository](err)
	}
	return mo.Ok[model.OAuthClientsRepository](oauthClients{collection: collection})
}

// oauthClients is the oauth_clients collection.
type oauthClients struct {
	collection *mongo.Collection
}

func (r oauthClients) Insert(ctx context.Context, client model.OAuthClient) mo.Result[bool] {
	insertion, err := r.collection.InsertOne(ctx, client)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(insertion.Acknowledged)
}

func (r oauthClients) FindByID(ctx context.Context, id string, now time.Time) mo.Result[model.OAuthClient] {
	var client model.OAuthClient
	// An approved client has no expiresAt, so it never expires.
	unexpired := bson.E{Key: "$or", Value: bson.A{
		bson.D{{Key: "expiresAt", Value: bson.D{{Key: "$exists", Value: false}}}},
		bson.D{utils.Unexpired(now)},
	}}
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}, unexpired}).Decode(&client)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.OAuthClient](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.OAuthClient](err)
	}
	return mo.Ok(client)
}

func (r oauthClients) Approve(ctx context.Context, id string) mo.Result[bool] {
	update := bson.D{{Key: "$unset", Value: bson.D{{Key: "expiresAt", Value: ""}}}}
	res, err := r.collection.UpdateByID(ctx, id, update)
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r oauthClients) Expire(ctx context.Context, id string, at time.Time) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, id, bson.D{{Key: "$set", Value: bson.D{{Key: "expiresAt", Value: at}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
