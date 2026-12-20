package repository

import (
	"context"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/feriosch/nando-server/internal/japanese/model"
)

func NewIrregularComponents(db *mongo.Database) model.IrregularComponentsRepository {
	return irregularComponents{collection: db.Collection("irregular_components")}
}

type irregularComponents struct {
	collection *mongo.Collection
}

func (r irregularComponents) GetManyByKeywords(ctx context.Context, keywords []string) mo.Result[[]string] {
	var stored []string
	err := r.collection.Distinct(ctx, "component", bson.D{{Key: "component", Value: bson.D{{Key: "$in", Value: keywords}}}}).Decode(&stored)
	if err != nil {
		return mo.Err[[]string](err)
	}
	return mo.Ok(stored)
}
