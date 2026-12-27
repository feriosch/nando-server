package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/career/model"
)

const profileID = "profile"

func NewProfile(db *mongo.Database) model.ProfileRepository {
	return profile{collection: db.Collection("profile")}
}

type profile struct {
	collection *mongo.Collection
}

func (r profile) Find(ctx context.Context) mo.Result[string] {
	var doc struct {
		Markdown string `bson:"markdown"`
	}
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: profileID}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Ok("")
	}
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(doc.Markdown)
}

func (r profile) Save(ctx context.Context, markdown string) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: profileID}},
		bson.D{{Key: "markdown", Value: markdown}}, options.Replace().SetUpsert(true))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
