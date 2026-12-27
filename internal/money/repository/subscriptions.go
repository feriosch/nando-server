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

func NewSubscriptions(db *mongo.Database) model.SubscriptionsRepository {
	return subscriptions{collection: db.Collection("subscriptions")}
}

type subscriptions struct {
	collection *mongo.Collection
}

func (r subscriptions) Insert(ctx context.Context, s model.Subscription) mo.Result[string] {
	s.ID = bson.NewObjectID().Hex()
	if _, err := r.collection.InsertOne(ctx, s); err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(s.ID)
}

func (r subscriptions) Find(ctx context.Context, id string) mo.Result[model.Subscription] {
	var s model.Subscription
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Subscription](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Subscription](err)
	}
	return mo.Ok(s)
}

func (r subscriptions) List(ctx context.Context) mo.Result[[]model.Subscription] {
	order := options.Find().SetSort(bson.D{{Key: "active", Value: -1}, {Key: "lastCharged", Value: -1}, {Key: "_id", Value: 1}})
	cursor, err := r.collection.Find(ctx, bson.D{}, order)
	if err != nil {
		return mo.Err[[]model.Subscription](err)
	}
	list := []model.Subscription{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.Subscription](err)
	}
	return mo.Ok(list)
}

func (r subscriptions) Replace(ctx context.Context, s model.Subscription) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: s.ID}}, s)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r subscriptions) MoveSubcategory(ctx context.Context, from, into, intoCategory string) mo.Result[bool] {
	return moveSubcategory(ctx, r.collection, from, into, intoCategory)
}
