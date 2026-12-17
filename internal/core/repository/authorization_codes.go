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

// NewAuthorizationCodes returns the AuthorizationCodesRepository over the
// authorization_codes collection in db, first creating any indexes it lacks.
func NewAuthorizationCodes(ctx context.Context, db *mongo.Database) mo.Result[model.AuthorizationCodesRepository] {
	collection := db.Collection("authorization_codes")
	if _, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{utils.ExpiresAtIndex}); err != nil {
		return mo.Err[model.AuthorizationCodesRepository](err)
	}
	return mo.Ok[model.AuthorizationCodesRepository](authorizationCodes{collection: collection})
}

// authorizationCodes is the authorization_codes collection.
type authorizationCodes struct {
	collection *mongo.Collection
}

func (r authorizationCodes) Insert(ctx context.Context, code model.AuthorizationCode) mo.Result[bool] {
	insertion, err := r.collection.InsertOne(ctx, code)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(insertion.Acknowledged)
}

func (r authorizationCodes) Use(ctx context.Context, hash []byte, now time.Time) mo.Result[model.AuthorizationCode] {
	var code model.AuthorizationCode
	filter := bson.D{{Key: "_id", Value: hash}, utils.Unexpired(now)}
	// Only the first use sets usedAt, so the answer shows whether it is a reuse.
	update := bson.D{{Key: "$min", Value: bson.D{{Key: "usedAt", Value: now}}}}
	err := r.collection.FindOneAndUpdate(ctx, filter, update).Decode(&code)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.AuthorizationCode](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.AuthorizationCode](err)
	}
	return mo.Ok(code)
}
