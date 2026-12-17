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

// NewAuthorizationRequests returns the AuthorizationRequestsRepository over
// the authorization_requests collection in db, first creating any indexes it
// lacks.
func NewAuthorizationRequests(ctx context.Context, db *mongo.Database) mo.Result[model.AuthorizationRequestsRepository] {
	collection := db.Collection("authorization_requests")
	if _, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{utils.ExpiresAtIndex}); err != nil {
		return mo.Err[model.AuthorizationRequestsRepository](err)
	}
	return mo.Ok[model.AuthorizationRequestsRepository](authorizationRequests{collection: collection})
}

// authorizationRequests is the authorization_requests collection.
type authorizationRequests struct {
	collection *mongo.Collection
}

func (r authorizationRequests) Insert(ctx context.Context, request model.AuthorizationRequest) mo.Result[bool] {
	insertion, err := r.collection.InsertOne(ctx, request)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(insertion.Acknowledged)
}

func (r authorizationRequests) FindByID(ctx context.Context, id string, now time.Time) mo.Result[model.AuthorizationRequest] {
	var request model.AuthorizationRequest
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}, utils.Unexpired(now)}).Decode(&request)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.AuthorizationRequest](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.AuthorizationRequest](err)
	}
	return mo.Ok(request)
}

func (r authorizationRequests) Take(ctx context.Context, id string, now time.Time) mo.Result[model.AuthorizationRequest] {
	var request model.AuthorizationRequest
	err := r.collection.FindOneAndDelete(ctx, bson.D{{Key: "_id", Value: id}, utils.Unexpired(now)}).Decode(&request)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.AuthorizationRequest](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.AuthorizationRequest](err)
	}
	return mo.Ok(request)
}
