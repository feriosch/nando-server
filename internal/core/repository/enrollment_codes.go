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

// NewEnrollmentCodes returns the EnrollmentCodesRepository over the
// enrollment_codes collection in db, first creating any indexes it lacks.
func NewEnrollmentCodes(ctx context.Context, db *mongo.Database) mo.Result[model.EnrollmentCodesRepository] {
	collection := db.Collection("enrollment_codes")
	if _, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{utils.ExpiresAtIndex}); err != nil {
		return mo.Err[model.EnrollmentCodesRepository](err)
	}
	return mo.Ok[model.EnrollmentCodesRepository](enrollmentCodes{collection: collection})
}

// enrollmentCodes is the enrollment_codes collection.
type enrollmentCodes struct {
	collection *mongo.Collection
}

func (r enrollmentCodes) Insert(ctx context.Context, code model.EnrollmentCode) mo.Result[bool] {
	insertion, err := r.collection.InsertOne(ctx, code)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(insertion.Acknowledged)
}

func (r enrollmentCodes) Find(ctx context.Context, hash []byte, now time.Time) mo.Result[model.EnrollmentCode] {
	var code model.EnrollmentCode
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: hash}, utils.Unexpired(now)}).Decode(&code)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.EnrollmentCode](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.EnrollmentCode](err)
	}
	return mo.Ok(code)
}

func (r enrollmentCodes) Use(ctx context.Context, hash []byte, now time.Time) mo.Result[bool] {
	deletion, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: hash}, utils.Unexpired(now)})
	if err != nil {
		return mo.Err[bool](err)
	}
	if deletion.DeletedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(deletion.Acknowledged)
}
