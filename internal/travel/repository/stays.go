package repository

import (
	"context"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/travel/model"
)

func NewStays(ctx context.Context, db *mongo.Database) mo.Result[model.StaysRepository] {
	collection := db.Collection("stays")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "fareId", Value: 1}}},
		{Keys: bson.D{{Key: "tripId", Value: 1}, {Key: "party", Value: 1}}},
	})
	if err != nil {
		return mo.Err[model.StaysRepository](err)
	}
	return mo.Ok[model.StaysRepository](stays{collection: collection})
}

type stays struct {
	collection *mongo.Collection
}

func (r stays) Insert(ctx context.Context, stay model.Stay) mo.Result[string] {
	stay.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, stay)
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(stay.ID)
}

func (r stays) ListFare(ctx context.Context, fareID string) mo.Result[[]model.Stay] {
	return r.list(ctx, bson.D{{Key: "fareId", Value: fareID}})
}

func (r stays) ListTrip(ctx context.Context, tripID string, party model.PartyKey) mo.Result[[]model.Stay] {
	return r.list(ctx, bson.D{{Key: "tripId", Value: tripID}, {Key: "party", Value: party}})
}

// list is cheapest first.
func (r stays) list(ctx context.Context, filter bson.D) mo.Result[[]model.Stay] {
	cheapest := options.Find().SetSort(bson.D{{Key: "estimatedTotal", Value: 1}, {Key: "foundAt", Value: -1}, {Key: "_id", Value: 1}})
	cursor, err := r.collection.Find(ctx, filter, cheapest)
	if err != nil {
		return mo.Err[[]model.Stay](err)
	}
	list := []model.Stay{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.Stay](err)
	}
	return mo.Ok(list)
}

func (r stays) DeleteTrip(ctx context.Context, tripID string) mo.Result[bool] {
	res, err := r.collection.DeleteMany(ctx, bson.D{{Key: "tripId", Value: tripID}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
