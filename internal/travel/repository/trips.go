package repository

import (
	"context"
	"errors"
	"slices"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

func NewTrips(db *mongo.Database) model.TripsRepository {
	return trips{collection: db.Collection("trips")}
}

type trips struct {
	collection *mongo.Collection
}

func (r trips) Insert(ctx context.Context, trip model.Trip) mo.Result[string] {
	trip.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, trip)
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(trip.ID)
}

func (r trips) Find(ctx context.Context, id string) mo.Result[model.Trip] {
	var doc model.Trip
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Trip](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Trip](err)
	}
	return mo.Ok(doc)
}

func (r trips) List(ctx context.Context, statuses []model.Status) mo.Result[[]model.Trip] {
	// By name as the Owner reads it: "beach" between "Alps" and "City".
	byName := options.Find().
		SetSort(bson.D{{Key: "name", Value: 1}, {Key: "_id", Value: 1}}).
		SetCollation(&options.Collation{Locale: "en", Strength: 2})
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "status", Value: bson.D{{Key: "$in", Value: statuses}}}}, byName)
	if err != nil {
		return mo.Err[[]model.Trip](err)
	}
	list := []model.Trip{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.Trip](err)
	}
	return mo.Ok(list)
}

func (r trips) Update(ctx context.Context, trip model.Trip) mo.Result[bool] {
	doc, err := bson.Marshal(trip)
	if err != nil {
		return mo.Err[bool](err)
	}
	var fields bson.D
	if err := bson.Unmarshal(doc, &fields); err != nil {
		return mo.Err[bool](err)
	}
	// Left to their own atomic updates, so a save racing one never puts the old value back.
	fields = slices.DeleteFunc(fields, func(e bson.E) bool {
		return e.Key == "_id" || e.Key == "status" || e.Key == "statusChangedOn" || e.Key == "targetFares" || e.Key == "sharing"
	})
	fields = append(fields,
		bson.E{Key: "sharing.enabled", Value: trip.Sharing.Enabled},
		bson.E{Key: "sharing.folderId", Value: trip.Sharing.FolderID},
		bson.E{Key: "sharing.rankingDocId", Value: trip.Sharing.RankingDocID})
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: trip.ID}}, bson.D{{Key: "$set", Value: fields}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r trips) SetTargetFare(ctx context.Context, id string, party model.PartyKey, target mo.Option[model.TargetFare]) mo.Result[bool] {
	// One pipeline update, so two Parties' Target Fares set at once both stay.
	added := bson.A{}
	if t, ok := target.Get(); ok {
		added = append(added, t)
	}
	others := bson.D{{Key: "$filter", Value: bson.D{
		{Key: "input", Value: bson.D{{Key: "$ifNull", Value: bson.A{"$targetFares", bson.A{}}}}},
		{Key: "cond", Value: bson.D{{Key: "$ne", Value: bson.A{"$$this.party", party}}}},
	}}}
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}}, mongo.Pipeline{
		{{Key: "$set", Value: bson.D{{Key: "targetFares", Value: bson.D{{Key: "$concatArrays", Value: bson.A{others, added}}}}}}},
	})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r trips) SetStatus(ctx context.Context, id string, status model.Status, on coremodel.Day) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}}, bson.D{{Key: "$set", Value: bson.D{{Key: "status", Value: status}, {Key: "statusChangedOn", Value: on}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r trips) AddTentativeDate(ctx context.Context, id string, date model.TentativeDate) mo.Result[bool] {
	filter := bson.D{{Key: "_id", Value: id}, {Key: "sharing.tentativeDates", Value: bson.D{{Key: "$not", Value: bson.D{{Key: "$elemMatch", Value: bson.D{
		{Key: "departDate", Value: date.DepartDate}, {Key: "returnDate", Value: date.ReturnDate},
	}}}}}}}
	// A pipeline, so a Trip saved without Tentative Dates (null) gets its first one too.
	add := mongo.Pipeline{{{Key: "$set", Value: bson.D{{Key: "sharing.tentativeDates", Value: bson.D{{Key: "$concatArrays", Value: bson.A{
		bson.D{{Key: "$ifNull", Value: bson.A{"$sharing.tentativeDates", bson.A{}}}},
		bson.D{{Key: "$literal", Value: bson.A{date}}},
	}}}}}}}}
	res, err := r.collection.UpdateOne(ctx, filter, add)
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r trips) UpdateTentativeDate(ctx context.Context, id string, depart, back coremodel.Day, docID mo.Option[string], status mo.Option[model.TentativeDateStatus]) mo.Result[bool] {
	filter := bson.D{{Key: "_id", Value: id}, {Key: "sharing.tentativeDates", Value: bson.D{{Key: "$elemMatch", Value: bson.D{
		{Key: "departDate", Value: depart}, {Key: "returnDate", Value: back},
	}}}}}
	set := bson.D{}
	if d, ok := docID.Get(); ok {
		set = append(set, bson.E{Key: "sharing.tentativeDates.$.docId", Value: d})
	}
	if s, ok := status.Get(); ok {
		set = append(set, bson.E{Key: "sharing.tentativeDates.$.status", Value: s})
	}
	res, err := r.collection.UpdateOne(ctx, filter, bson.D{{Key: "$set", Value: set}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r trips) Delete(ctx context.Context, id string) mo.Result[bool] {
	res, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.DeletedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}
