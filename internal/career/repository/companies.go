package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"

	"github.com/feriosch/nando-server/internal/career/model"
	careerutils "github.com/feriosch/nando-server/internal/career/utils"
	"github.com/feriosch/nando-server/internal/core/utils"
)

func NewCompanies(db *mongo.Database) model.CompaniesRepository {
	return companies{collection: db.Collection("companies")}
}

type companies struct {
	collection *mongo.Collection
}

func (r companies) Insert(ctx context.Context, company model.Company) mo.Result[model.Company] {
	company.ID = bson.NewObjectID()
	if _, err := r.collection.InsertOne(ctx, company); err != nil {
		return mo.Err[model.Company](err)
	}
	return mo.Ok(company)
}

func (r companies) GetByID(ctx context.Context, id bson.ObjectID) mo.Result[model.Company] {
	return r.findOne(ctx, bson.D{{Key: "_id", Value: id}})
}

func (r companies) GetByName(ctx context.Context, name string) mo.Result[model.Company] {
	return r.findOne(ctx, bson.D{{Key: "name", Value: careerutils.Exactly(name)}})
}

func (r companies) findOne(ctx context.Context, filter bson.D) mo.Result[model.Company] {
	var company model.Company
	err := r.collection.FindOne(ctx, filter).Decode(&company)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Company](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Company](err)
	}
	return mo.Ok(company)
}

func (r companies) Search(ctx context.Context, query string) mo.Result[[]model.Company] {
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "name", Value: careerutils.Containing(query)}}, careerutils.ByName())
	if err != nil {
		return mo.Err[[]model.Company](err)
	}
	found := []model.Company{}
	if err := cursor.All(ctx, &found); err != nil {
		return mo.Err[[]model.Company](err)
	}
	return mo.Ok(found)
}

func (r companies) Replace(ctx context.Context, company model.Company) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: company.ID}}, company)
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}
