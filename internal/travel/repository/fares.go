package repository

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

func NewFares(ctx context.Context, db *mongo.Database) mo.Result[model.FaresRepository] {
	collection := db.Collection("fares")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "tripId", Value: 1}, {Key: "party", Value: 1}, {Key: "perPerson", Value: 1}},
	})
	if err != nil {
		return mo.Err[model.FaresRepository](err)
	}
	return mo.Ok[model.FaresRepository](fares{collection: collection})
}

type fares struct {
	collection *mongo.Collection
}

func (r fares) Insert(ctx context.Context, fare model.Fare) mo.Result[string] {
	fare.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, fare)
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(fare.ID)
}

func (r fares) List(ctx context.Context, tripID string, party model.PartyKey, since time.Time) mo.Result[[]model.Fare] {
	filter := bson.D{
		{Key: "tripId", Value: tripID}, {Key: "party", Value: party},
		{Key: "foundAt", Value: bson.D{{Key: "$gte", Value: since}}},
	}
	cheapest := options.Find().SetSort(bson.D{{Key: "perPerson", Value: 1}, {Key: "foundAt", Value: -1}, {Key: "_id", Value: 1}})
	cursor, err := r.collection.Find(ctx, filter, cheapest)
	if err != nil {
		return mo.Err[[]model.Fare](err)
	}
	list := []model.Fare{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.Fare](err)
	}
	return mo.Ok(list)
}

func (r fares) Find(ctx context.Context, id string) mo.Result[model.Fare] {
	var doc model.Fare
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Fare](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Fare](err)
	}
	return mo.Ok(doc)
}

func (r fares) DeleteTrip(ctx context.Context, tripID string) mo.Result[bool] {
	res, err := r.collection.DeleteMany(ctx, bson.D{{Key: "tripId", Value: tripID}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
