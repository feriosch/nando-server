package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/money/model"
)

func NewAccounts(db *mongo.Database) model.AccountsRepository {
	return accounts{collection: db.Collection("accounts")}
}

type accounts struct {
	collection *mongo.Collection
}

func (r accounts) Insert(ctx context.Context, account model.Account) mo.Result[string] {
	account.ID = bson.NewObjectID().Hex()
	if _, err := r.collection.InsertOne(ctx, account); err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(account.ID)
}

func (r accounts) Find(ctx context.Context, id string) mo.Result[model.Account] {
	var account model.Account
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&account)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Account](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Account](err)
	}
	return mo.Ok(account)
}

func (r accounts) List(ctx context.Context) mo.Result[[]model.Account] {
	byName := options.Find().
		SetSort(bson.D{{Key: "name", Value: 1}, {Key: "_id", Value: 1}}).
		SetCollation(&options.Collation{Locale: "en", Strength: 2})
	cursor, err := r.collection.Find(ctx, bson.D{}, byName)
	if err != nil {
		return mo.Err[[]model.Account](err)
	}
	list := []model.Account{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.Account](err)
	}
	return mo.Ok(list)
}

func (r accounts) Replace(ctx context.Context, account model.Account) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: account.ID}}, account)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
