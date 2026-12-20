package repository

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/calories/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

func NewMeals(db *mongo.Database) model.MealsRepository {
	return meals{collection: db.Collection("meals")}
}

type meals struct {
	collection *mongo.Collection
}

func (r meals) Insert(ctx context.Context, meal model.Meal) mo.Result[string] {
	meal.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, meal)
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(meal.ID)
}

func (r meals) List(ctx context.Context, archived bool) mo.Result[[]model.Meal] {
	// archivedAt: null matches a missing field too.
	filter := bson.D{{Key: "archivedAt", Value: nil}}
	if archived {
		filter = bson.D{{Key: "archivedAt", Value: bson.D{{Key: "$ne", Value: nil}}}}
	}
	cursor, err := r.collection.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return mo.Err[[]model.Meal](err)
	}
	var list []model.Meal
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[[]model.Meal](err)
	}
	return mo.Ok(list)
}

func (r meals) Find(ctx context.Context, id string) mo.Result[model.Meal] {
	var meal model.Meal
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&meal)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Meal](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Meal](err)
	}
	return mo.Ok(meal)
}

func (r meals) Update(ctx context.Context, meal model.Meal) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, meal.ID, bson.D{{Key: "$set", Value: bson.D{
		{Key: "name", Value: meal.Name},
		{Key: "kcal", Value: meal.Kcal},
		{Key: "store", Value: meal.Store},
		{Key: "emoji", Value: meal.Emoji},
		{Key: "imageUrl", Value: meal.ImageURL},
		{Key: "tags", Value: meal.Tags},
		{Key: "pinned", Value: meal.Pinned},
	}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r meals) SetArchivedAt(ctx context.Context, id string, archivedAt mo.Option[time.Time]) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, id, bson.D{{Key: "$set", Value: bson.D{{Key: "archivedAt", Value: archivedAt}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}
