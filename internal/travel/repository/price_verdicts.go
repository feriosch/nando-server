package repository

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

func NewPriceVerdicts(ctx context.Context, db *mongo.Database) mo.Result[model.PriceVerdictsRepository] {
	collection := db.Collection("price_verdicts")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{
			{Key: "tripId", Value: 1}, {Key: "party", Value: 1},
			{Key: "departDate", Value: 1}, {Key: "returnDate", Value: 1}, {Key: "day", Value: 1},
		},
	})
	if err != nil {
		return mo.Err[model.PriceVerdictsRepository](err)
	}
	return mo.Ok[model.PriceVerdictsRepository](priceVerdicts{collection: collection})
}

type priceVerdicts struct {
	collection *mongo.Collection
}

func (r priceVerdicts) Insert(ctx context.Context, verdict model.PriceVerdict) mo.Result[bool] {
	verdict.ID = bson.NewObjectID().Hex()
	res, err := r.collection.InsertOne(ctx, verdict)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r priceVerdicts) FindOn(ctx context.Context, tripID string, party model.PartyKey, depart, back, day coremodel.Day, search string) mo.Result[model.PriceVerdict] {
	var doc model.PriceVerdict
	err := r.collection.FindOne(ctx, bson.D{
		{Key: "tripId", Value: tripID}, {Key: "party", Value: party},
		{Key: "departDate", Value: depart}, {Key: "returnDate", Value: back}, {Key: "day", Value: day},
		{Key: "search", Value: search},
	}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.PriceVerdict](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.PriceVerdict](err)
	}
	return mo.Ok(doc)
}

func (r priceVerdicts) List(ctx context.Context, tripID string, party model.PartyKey, limit int) mo.Result[[]model.PriceVerdict] {
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "tripId", Value: tripID}, {Key: "party", Value: party}},
		options.Find().SetSort(bson.D{{Key: "fetchedAt", Value: -1}, {Key: "_id", Value: -1}}).SetLimit(int64(limit)))
	if err != nil {
		return mo.Err[[]model.PriceVerdict](err)
	}
	list := []model.PriceVerdict{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.PriceVerdict](err)
	}
	return mo.Ok(list)
}

func (r priceVerdicts) DeleteTrip(ctx context.Context, tripID string) mo.Result[bool] {
	res, err := r.collection.DeleteMany(ctx, bson.D{{Key: "tripId", Value: tripID}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func NewSerpAPICalls(ctx context.Context, db *mongo.Database) mo.Result[model.SerpAPICallsRepository] {
	collection := db.Collection("serpapi_calls")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "at", Value: 1}}})
	if err != nil {
		return mo.Err[model.SerpAPICallsRepository](err)
	}
	return mo.Ok[model.SerpAPICallsRepository](serpAPICalls{collection: collection})
}

type serpAPICalls struct {
	collection *mongo.Collection
}

func (r serpAPICalls) Insert(ctx context.Context, at time.Time) mo.Result[bool] {
	res, err := r.collection.InsertOne(ctx, bson.D{{Key: "at", Value: at}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r serpAPICalls) CountSince(ctx context.Context, since time.Time) mo.Result[int] {
	n, err := r.collection.CountDocuments(ctx, bson.D{{Key: "at", Value: bson.D{{Key: "$gte", Value: since}}}})
	if err != nil {
		return mo.Err[int](err)
	}
	return mo.Ok(int(n))
}
