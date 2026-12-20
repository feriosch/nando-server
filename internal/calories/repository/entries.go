package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/calories/model"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

func NewEntries(ctx context.Context, db *mongo.Database) mo.Result[model.EntriesRepository] {
	collection := db.Collection("entries")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "day", Value: 1}, {Key: "loggedAt", Value: 1}}},
	})
	if err != nil {
		return mo.Err[model.EntriesRepository](err)
	}
	return mo.Ok[model.EntriesRepository](entries{collection: collection})
}

type entries struct {
	collection *mongo.Collection
}

func (r entries) Insert(ctx context.Context, entry model.Entry) mo.Result[string] {
	entry.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, entry)
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(entry.ID)
}

func (r entries) ListOnDay(ctx context.Context, day coremodel.Day) mo.Result[[]model.Entry] {
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "day", Value: day}},
		options.Find().SetSort(bson.D{{Key: "loggedAt", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return mo.Err[[]model.Entry](err)
	}
	var list []model.Entry
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[[]model.Entry](err)
	}
	return mo.Ok(list)
}

func (r entries) Find(ctx context.Context, id string) mo.Result[model.Entry] {
	var entry model.Entry
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&entry)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Entry](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Entry](err)
	}
	return mo.Ok(entry)
}

func (r entries) Update(ctx context.Context, entry model.Entry) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, entry.ID, bson.D{{Key: "$set", Value: bson.D{
		{Key: "name", Value: entry.Name},
		{Key: "kcalPerServing", Value: entry.KcalPerServing},
		{Key: "servings", Value: entry.Servings},
	}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r entries) Delete(ctx context.Context, id string) mo.Result[bool] {
	deletion, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(deletion.Acknowledged)
}

func (r entries) CountByMeal(ctx context.Context, first, last coremodel.Day) mo.Result[map[string]int] {
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{
			{Key: "day", Value: bson.D{{Key: "$gte", Value: first}, {Key: "$lte", Value: last}}},
			{Key: "mealId", Value: bson.D{{Key: "$ne", Value: ""}}},
		}}},
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$mealId"}, {Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	})
	if err != nil {
		return mo.Err[map[string]int](err)
	}
	var rows []struct {
		MealID string `bson:"_id"`
		Count  int    `bson:"count"`
	}
	err = cursor.All(ctx, &rows)
	if err != nil {
		return mo.Err[map[string]int](err)
	}
	counts := make(map[string]int, len(rows))
	for _, row := range rows {
		counts[row.MealID] = row.Count
	}
	return mo.Ok(counts)
}

func (r entries) ConsumedByDay(ctx context.Context, first, last coremodel.Day) mo.Result[map[coremodel.Day]int] {
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{
			{Key: "day", Value: bson.D{{Key: "$gte", Value: first}, {Key: "$lte", Value: last}}},
		}}},
		{{Key: "$group", Value: bson.D{
			{Key: "_id", Value: "$day"},
			{Key: "kcal", Value: bson.D{{Key: "$sum", Value: bson.D{{Key: "$multiply", Value: bson.A{"$kcalPerServing", "$servings"}}}}}},
		}}},
	})
	if err != nil {
		return mo.Err[map[coremodel.Day]int](err)
	}
	var rows []struct {
		Day  coremodel.Day `bson:"_id"`
		Kcal int           `bson:"kcal"`
	}
	err = cursor.All(ctx, &rows)
	if err != nil {
		return mo.Err[map[coremodel.Day]int](err)
	}
	consumed := make(map[coremodel.Day]int, len(rows))
	for _, row := range rows {
		consumed[row.Day] = row.Kcal
	}
	return mo.Ok(consumed)
}
