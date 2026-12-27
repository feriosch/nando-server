package repository

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/career/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// NewWork indexes the open Items, so a Conversation has at most one open Item of each kind.
func NewWork(ctx context.Context, db *mongo.Database) mo.Result[model.WorkRepository] {
	collection := db.Collection("work")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "conversationId", Value: 1}, {Key: "kind", Value: 1}},
		Options: options.Index().SetUnique(true).
			SetPartialFilterExpression(bson.D{{Key: "open", Value: true}}),
	})
	if err != nil {
		return mo.Err[model.WorkRepository](err)
	}
	return mo.Ok[model.WorkRepository](work{collection: collection})
}

type work struct {
	collection *mongo.Collection
}

func (r work) Add(ctx context.Context, kind string, conversationID, syncID bson.ObjectID, now time.Time) mo.Result[bool] {
	insert := bson.D{
		{Key: "state", Value: model.ItemWaiting},
		{Key: "claims", Value: 0},
		{Key: "createdAt", Value: now},
		{Key: "updatedAt", Value: now},
	}
	if !syncID.IsZero() {
		insert = append(insert, bson.E{Key: "syncId", Value: syncID})
	}
	res, err := r.collection.UpdateOne(ctx,
		bson.D{{Key: "conversationId", Value: conversationID}, {Key: "kind", Value: kind}, {Key: "open", Value: true}},
		bson.D{{Key: "$setOnInsert", Value: insert}},
		options.UpdateOne().SetUpsert(true),
	)
	// Another instance added the same Item at once.
	if mongo.IsDuplicateKeyError(err) {
		return mo.Ok(true)
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

// claimable is waiting, or claimed with the claim lapsed after fewer than maxClaims claims.
func claimable(now time.Time, maxClaims int) bson.D {
	return bson.D{{Key: "$or", Value: bson.A{
		bson.D{{Key: "state", Value: model.ItemWaiting}},
		append(lapsed(now), bson.E{Key: "claims", Value: bson.D{{Key: "$lt", Value: maxClaims}}}),
	}}}
}

func lapsed(now time.Time) bson.D {
	return bson.D{
		{Key: "state", Value: model.ItemClaimed},
		{Key: "claimedUntil", Value: bson.D{{Key: "$lte", Value: now}}},
	}
}

func (r work) ClaimNext(ctx context.Context, now, claimedUntil time.Time, maxClaims int) mo.Result[model.Item] {
	var item model.Item
	err := r.collection.FindOneAndUpdate(ctx,
		claimable(now, maxClaims),
		bson.D{
			{Key: "$set", Value: bson.D{
				{Key: "state", Value: model.ItemClaimed},
				{Key: "claimedUntil", Value: claimedUntil},
				{Key: "updatedAt", Value: now},
			}},
			{Key: "$inc", Value: bson.D{{Key: "claims", Value: 1}}},
		},
		options.FindOneAndUpdate().
			SetSort(bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}).
			SetReturnDocument(options.After),
	).Decode(&item)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Item](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Item](err)
	}
	return mo.Ok(item)
}

func (r work) FailUnfinished(ctx context.Context, now time.Time, maxClaims int) ([]model.Item, error) {
	failed := []model.Item{}
	for {
		var item model.Item
		err := r.collection.FindOneAndUpdate(ctx,
			append(lapsed(now), bson.E{Key: "claims", Value: bson.D{{Key: "$gte", Value: maxClaims}}}),
			bson.D{{Key: "$set", Value: bson.D{
				{Key: "state", Value: model.ItemFailed},
				{Key: "open", Value: false},
				{Key: "updatedAt", Value: now},
			}}},
			options.FindOneAndUpdate().SetReturnDocument(options.After),
		).Decode(&item)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return failed, nil
		}
		if err != nil {
			return failed, err
		}
		failed = append(failed, item)
	}
}

func (r work) Complete(ctx context.Context, conversationID bson.ObjectID, kinds []string, now time.Time) mo.Result[bool] {
	res, err := r.collection.UpdateMany(ctx,
		bson.D{
			{Key: "conversationId", Value: conversationID},
			{Key: "kind", Value: bson.D{{Key: "$in", Value: kinds}}},
			{Key: "open", Value: true},
		},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "state", Value: model.ItemDone},
			{Key: "open", Value: false},
			{Key: "updatedAt", Value: now},
		}}},
	)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r work) AnyClaimable(ctx context.Context, now time.Time, maxClaims int) mo.Result[bool] {
	return r.any(ctx, claimable(now, maxClaims))
}

func (r work) AnyClaimed(ctx context.Context, now time.Time) mo.Result[bool] {
	return r.any(ctx, bson.D{
		{Key: "state", Value: model.ItemClaimed},
		{Key: "claimedUntil", Value: bson.D{{Key: "$gt", Value: now}}},
	})
}

func (r work) AnyOpenFromSync(ctx context.Context, syncID bson.ObjectID) mo.Result[bool] {
	return r.any(ctx, bson.D{{Key: "syncId", Value: syncID}, {Key: "open", Value: true}})
}

func (r work) any(ctx context.Context, filter bson.D) mo.Result[bool] {
	err := r.collection.FindOne(ctx, filter, options.FindOne().SetProjection(bson.D{{Key: "_id", Value: 1}})).Err()
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Ok(false)
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(true)
}
