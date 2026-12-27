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

func NewGmailPasses(db *mongo.Database) model.GmailPassesRepository {
	return gmailPasses{collection: db.Collection("gmail_passes")}
}

type gmailPasses struct {
	collection *mongo.Collection
}

func (r gmailPasses) Start(ctx context.Context, at time.Time) mo.Result[model.GmailPass] {
	pass := model.GmailPass{ID: bson.NewObjectID(), StartedAt: at}
	if _, err := r.collection.InsertOne(ctx, pass); err != nil {
		return mo.Err[model.GmailPass](err)
	}
	return mo.Ok(pass)
}

func (r gmailPasses) Finish(ctx context.Context, id bson.ObjectID, at time.Time) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "finishedAt", Value: at}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r gmailPasses) LastFinished(ctx context.Context) mo.Result[model.GmailPass] {
	var pass model.GmailPass
	err := r.collection.FindOne(ctx, bson.D{{Key: "finishedAt", Value: bson.D{{Key: "$exists", Value: true}}}},
		options.FindOne().SetSort(bson.D{{Key: "startedAt", Value: -1}})).Decode(&pass)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.GmailPass](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.GmailPass](err)
	}
	return mo.Ok(pass)
}
