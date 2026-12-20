package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
)

func NewGroups(db *mongo.Database) model.GroupsRepository {
	return groups{collection: db.Collection("groups")}
}

type groups struct {
	collection *mongo.Collection
}

type groupDocument struct {
	Key      string `bson:"collection_name"`
	Name     string `bson:"printing_name"`
	ImageURL string `bson:"image_url"`
}

func (r groups) GetOneByKey(ctx context.Context, key string) mo.Result[model.Group] {
	var d groupDocument
	err := r.collection.FindOne(ctx, bson.D{{Key: "collection_name", Value: key}}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Group](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Group](err)
	}
	return mo.Ok(model.Group(d))
}
