package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// NewTalks returns the TalksRepository over the talks collection in db, first
// creating any indexes it lacks.
func NewTalks(ctx context.Context, db *mongo.Database) mo.Result[model.TalksRepository] {
	collection := db.Collection("talks")
	// Each Assistant has at most one open Talk.
	if _, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "assistant", Value: 1}},
		Options: options.Index().SetUnique(true).SetPartialFilterExpression(bson.D{{Key: "open", Value: true}}),
	}); err != nil {
		return mo.Err[model.TalksRepository](err)
	}
	updates := db.Collection("telegram_updates")
	if _, err := updates.Indexes().CreateMany(ctx, []mongo.IndexModel{utils.ExpiresAtIndex}); err != nil {
		return mo.Err[model.TalksRepository](err)
	}
	return mo.Ok[model.TalksRepository](talks{collection: collection, updates: updates})
}

// talks is the talks collection: one document per Talk, with its messages,
// and open: true on each Assistant's open one.
type talks struct {
	collection *mongo.Collection
	// updates is the telegram_updates collection: one document per update a
	// bot had, by "<assistant>:<update id>", until it expires.
	updates *mongo.Collection
}

func (r talks) Open(ctx context.Context, assistant string) mo.Result[model.Talk] {
	var talk model.Talk
	filter := bson.D{{Key: "assistant", Value: assistant}, {Key: "open", Value: true}}
	err := r.collection.FindOne(ctx, filter).Decode(&talk)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Ok(model.Talk{Assistant: assistant, Messages: []model.TalkMessage{}})
	}
	if err != nil {
		return mo.Err[model.Talk](err)
	}
	return mo.Ok(talk)
}

func (r talks) AddMessage(ctx context.Context, assistant string, m model.TalkMessage) mo.Result[bool] {
	filter := bson.D{{Key: "assistant", Value: assistant}, {Key: "open", Value: true}}
	push := func() (*mongo.UpdateResult, error) {
		return r.collection.UpdateOne(ctx, filter, bson.D{
			{Key: "$push", Value: bson.D{{Key: "messages", Value: m}}},
			{Key: "$inc", Value: bson.D{{Key: "version", Value: 1}}},
		}, options.UpdateOne().SetUpsert(true))
	}
	res, err := push()
	if mongo.IsDuplicateKeyError(err) {
		// Another message opened the Talk at the same moment: it exists now.
		res, err = push()
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r talks) Save(ctx context.Context, talk model.Talk) mo.Result[bool] {
	filter := bson.D{{Key: "_id", Value: talk.ID}, {Key: "version", Value: talk.Version}}
	if talk.Version == 0 {
		// A Talk that never had a version matches too.
		filter = bson.D{
			{Key: "_id", Value: talk.ID},
			{Key: "version", Value: bson.D{{Key: "$in", Value: bson.A{0, nil}}}},
		}
	}
	talk.Version++
	res, err := r.collection.ReplaceOne(ctx, filter, talk)
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](model.ErrTalkChanged)
	}
	return mo.Ok(res.Acknowledged)
}

func (r talks) Insert(ctx context.Context, talk model.Talk) mo.Result[bool] {
	talk.ID, talk.Open, talk.Version = bson.NewObjectID(), true, 1
	insertion, err := r.collection.InsertOne(ctx, talk)
	if mongo.IsDuplicateKeyError(err) {
		return mo.Err[bool](model.ErrTalkChanged)
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(insertion.Acknowledged)
}

func (r talks) MarkUpdate(ctx context.Context, assistant string, updateID int64, expiresAt time.Time) mo.Result[bool] {
	_, err := r.updates.InsertOne(ctx, bson.D{
		{Key: "_id", Value: fmt.Sprintf("%s:%d", assistant, updateID)},
		{Key: "expiresAt", Value: expiresAt},
	})
	if mongo.IsDuplicateKeyError(err) {
		return mo.Ok(false)
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(true)
}

func (r talks) UnmarkUpdate(ctx context.Context, assistant string, updateID int64) mo.Result[bool] {
	deletion, err := r.updates.DeleteOne(ctx, bson.D{
		{Key: "_id", Value: fmt.Sprintf("%s:%d", assistant, updateID)},
	})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(deletion.Acknowledged)
}
