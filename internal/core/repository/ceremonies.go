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

// NewCeremonies returns the CeremoniesRepository over the ceremonies
// collection in db, first creating any indexes it lacks.
func NewCeremonies(ctx context.Context, db *mongo.Database) mo.Result[model.CeremoniesRepository] {
	collection := db.Collection("ceremonies")
	if _, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{utils.ExpiresAtIndex}); err != nil {
		return mo.Err[model.CeremoniesRepository](err)
	}
	return mo.Ok[model.CeremoniesRepository](ceremonies{collection: collection})
}

// ceremonies is the ceremonies collection.
type ceremonies struct {
	collection *mongo.Collection
}

func (r ceremonies) Insert(ctx context.Context, ceremony model.Ceremony) mo.Result[bool] {
	insertion, err := r.collection.InsertOne(ctx, ceremony)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(insertion.Acknowledged)
}

func (r ceremonies) Take(ctx context.Context, challenge string, now time.Time) mo.Result[model.Ceremony] {
	var ceremony model.Ceremony
	err := r.collection.FindOneAndDelete(ctx, bson.D{{Key: "_id", Value: challenge}, utils.Unexpired(now)}).Decode(&ceremony)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Ceremony](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Ceremony](err)
	}
	return mo.Ok(ceremony)
}
