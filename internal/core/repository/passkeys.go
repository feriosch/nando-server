package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// NewPasskeys returns the PasskeysRepository over the passkeys collection in db.
func NewPasskeys(db *mongo.Database) model.PasskeysRepository {
	return passkeys{collection: db.Collection("passkeys")}
}

// passkeys is the passkeys collection.
type passkeys struct {
	collection *mongo.Collection
}

func (r passkeys) Insert(ctx context.Context, passkey model.Passkey) mo.Result[bool] {
	insertion, err := r.collection.InsertOne(ctx, passkey)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(insertion.Acknowledged)
}

func (r passkeys) FindByID(ctx context.Context, id []byte) mo.Result[model.Passkey] {
	var passkey model.Passkey
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&passkey)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Passkey](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Passkey](err)
	}
	return mo.Ok(passkey)
}

func (r passkeys) List(ctx context.Context) mo.Result[[]model.Passkey] {
	cursor, err := r.collection.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}}))
	if err != nil {
		return mo.Err[[]model.Passkey](err)
	}
	var list []model.Passkey
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[[]model.Passkey](err)
	}
	return mo.Ok(list)
}

func (r passkeys) Update(ctx context.Context, id []byte, old, credential []byte) mo.Result[bool] {
	filter := bson.D{{Key: "_id", Value: id}, {Key: "credential", Value: old}}
	update := bson.D{{Key: "$set", Value: bson.D{{Key: "credential", Value: credential}}}}
	res, err := r.collection.UpdateOne(ctx, filter, update)
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r passkeys) Delete(ctx context.Context, id []byte) mo.Result[bool] {
	deletion, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(deletion.Acknowledged)
}
