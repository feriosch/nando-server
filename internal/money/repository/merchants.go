package repository

import (
	"context"
	"errors"
	"regexp"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/money/model"
)

// NewMerchants indexes the raw texts Merchants are found by.
func NewMerchants(ctx context.Context, db *mongo.Database) mo.Result[model.MerchantsRepository] {
	collection := db.Collection("merchants")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "rawTexts", Value: 1}}})
	if err != nil {
		return mo.Err[model.MerchantsRepository](err)
	}
	return mo.Ok[model.MerchantsRepository](merchants{collection: collection})
}

type merchants struct {
	collection *mongo.Collection
}

func (r merchants) Insert(ctx context.Context, m model.Merchant) mo.Result[string] {
	m.ID = bson.NewObjectID().Hex()
	if _, err := r.collection.InsertOne(ctx, m); err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(m.ID)
}

func (r merchants) Find(ctx context.Context, id string) mo.Result[model.Merchant] {
	return r.findOne(ctx, bson.D{{Key: "_id", Value: id}})
}

func (r merchants) WithRawText(ctx context.Context, rawText string) mo.Result[model.Merchant] {
	seen := r.findOne(ctx, bson.D{{Key: "rawTexts", Value: rawText}})
	if !errors.Is(seen.Error(), utils.ErrNotFound) {
		return seen
	}
	return r.findOne(ctx, bson.D{
		{Key: "name", Value: bson.Regex{Pattern: "^" + regexp.QuoteMeta(rawText) + "$", Options: "i"}},
	})
}

func (r merchants) findOne(ctx context.Context, filter bson.D) mo.Result[model.Merchant] {
	var m model.Merchant
	err := r.collection.FindOne(ctx, filter).Decode(&m)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Merchant](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Merchant](err)
	}
	return mo.Ok(m)
}

func (r merchants) List(ctx context.Context) mo.Result[[]model.Merchant] {
	byName := options.Find().
		SetSort(bson.D{{Key: "name", Value: 1}, {Key: "_id", Value: 1}}).
		SetCollation(&options.Collation{Locale: "en", Strength: 2})
	cursor, err := r.collection.Find(ctx, bson.D{}, byName)
	if err != nil {
		return mo.Err[[]model.Merchant](err)
	}
	list := []model.Merchant{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.Merchant](err)
	}
	return mo.Ok(list)
}

func (r merchants) Replace(ctx context.Context, m model.Merchant) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: m.ID}}, m)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r merchants) MoveSubcategory(ctx context.Context, from, into, intoCategory string) mo.Result[bool] {
	return moveSubcategory(ctx, r.collection, from, into, intoCategory)
}
