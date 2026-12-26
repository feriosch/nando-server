package repository

import (
	"context"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/travel/model"
)

func NewFareAlerts(db *mongo.Database) model.FareAlertsRepository {
	return fareAlerts{collection: db.Collection("fare_alerts")}
}

type fareAlerts struct {
	collection *mongo.Collection
}

func (r fareAlerts) Insert(ctx context.Context, alert model.FareAlert) mo.Result[string] {
	alert.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, alert)
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(alert.ID)
}

func (r fareAlerts) List(ctx context.Context, tripID string, party model.PartyKey, since time.Time) mo.Result[[]model.FareAlert] {
	cursor, err := r.collection.Find(ctx, bson.D{
		{Key: "tripId", Value: tripID}, {Key: "party", Value: party},
		{Key: "sentAt", Value: bson.D{{Key: "$gte", Value: since}}},
	}, options.Find().SetSort(bson.D{{Key: "sentAt", Value: -1}, {Key: "_id", Value: -1}}))
	if err != nil {
		return mo.Err[[]model.FareAlert](err)
	}
	list := []model.FareAlert{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.FareAlert](err)
	}
	return mo.Ok(list)
}

func (r fareAlerts) DeleteTrip(ctx context.Context, tripID string) mo.Result[bool] {
	res, err := r.collection.DeleteMany(ctx, bson.D{{Key: "tripId", Value: tripID}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
