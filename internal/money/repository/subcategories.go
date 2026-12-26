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

func NewSubcategories(db *mongo.Database) model.SubcategoriesRepository {
	return subcategories{collection: db.Collection("subcategories")}
}

type subcategories struct {
	collection *mongo.Collection
}

func (r subcategories) Insert(ctx context.Context, s model.Subcategory) mo.Result[string] {
	s.ID = bson.NewObjectID().Hex()
	if _, err := r.collection.InsertOne(ctx, s); err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(s.ID)
}

func (r subcategories) Find(ctx context.Context, id string) mo.Result[model.Subcategory] {
	return r.findOne(ctx, bson.D{{Key: "_id", Value: id}})
}

func (r subcategories) Named(ctx context.Context, category, name string) mo.Result[model.Subcategory] {
	return r.findOne(ctx, bson.D{
		{Key: "category", Value: category},
		{Key: "name", Value: bson.Regex{Pattern: "^" + regexp.QuoteMeta(name) + "$", Options: "i"}},
	})
}

func (r subcategories) findOne(ctx context.Context, filter bson.D) mo.Result[model.Subcategory] {
	var s model.Subcategory
	err := r.collection.FindOne(ctx, filter).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Subcategory](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Subcategory](err)
	}
	return mo.Ok(s)
}

func (r subcategories) List(ctx context.Context) mo.Result[[]model.Subcategory] {
	byName := options.Find().
		SetSort(bson.D{{Key: "name", Value: 1}, {Key: "_id", Value: 1}}).
		SetCollation(&options.Collation{Locale: "en", Strength: 2})
	cursor, err := r.collection.Find(ctx, bson.D{}, byName)
	if err != nil {
		return mo.Err[[]model.Subcategory](err)
	}
	list := []model.Subcategory{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.Subcategory](err)
	}
	return mo.Ok(list)
}

func (r subcategories) Replace(ctx context.Context, s model.Subcategory) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: s.ID}}, s)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

// Delete succeeds even if there is none.
func (r subcategories) Delete(ctx context.Context, id string) mo.Result[bool] {
	res, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

// moveSubcategory is MoveSubcategory for a collection whose documents have one subcategoryId.
func moveSubcategory(ctx context.Context, collection *mongo.Collection, from, into, intoCategory string) mo.Result[bool] {
	res, err := collection.UpdateMany(ctx, bson.D{{Key: "subcategoryId", Value: from}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "subcategoryId", Value: into}, {Key: "category", Value: intoCategory}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
