package repository

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/travel/model"
)

// NewStays returns the StaysRepository over the stays collection in db, with
// its indexes: a Fare's Stays, and a Trip's Party's.
func NewStays(ctx context.Context, db *mongo.Database) (model.StaysRepository, error) {
	collection := db.Collection("stays")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "fareId", Value: 1}}},
		{Keys: bson.D{{Key: "tripId", Value: 1}, {Key: "party", Value: 1}}},
	})
	return stays{collection: collection}, err
}

// stays is the stays collection.
type stays struct {
	collection *mongo.Collection
}

func (r stays) Insert(ctx context.Context, stay model.Stay) (string, error) {
	stay.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, stay)
	return stay.ID, err
}

func (r stays) ListFare(ctx context.Context, fareID string) ([]model.Stay, error) {
	return r.list(ctx, bson.D{{Key: "fareId", Value: fareID}})
}

func (r stays) ListTrip(ctx context.Context, tripID string, party model.PartyKey) ([]model.Stay, error) {
	return r.list(ctx, bson.D{{Key: "tripId", Value: tripID}, {Key: "party", Value: party}})
}

// list returns the Stays filter matches, cheapest first.
func (r stays) list(ctx context.Context, filter bson.D) ([]model.Stay, error) {
	cheapest := options.Find().SetSort(bson.D{{Key: "estimatedTotal", Value: 1}, {Key: "foundAt", Value: -1}, {Key: "_id", Value: 1}})
	cursor, err := r.collection.Find(ctx, filter, cheapest)
	if err != nil {
		return nil, err
	}
	list := []model.Stay{}
	return list, cursor.All(ctx, &list)
}

func (r stays) DeleteTrip(ctx context.Context, tripID string) error {
	_, err := r.collection.DeleteMany(ctx, bson.D{{Key: "tripId", Value: tripID}})
	return err
}
