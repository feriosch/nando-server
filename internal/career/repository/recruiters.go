package repository

import (
	"context"
	"errors"
	"strings"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/career/model"
	careerutils "github.com/feriosch/nando-server/internal/career/utils"
	"github.com/feriosch/nando-server/internal/core/utils"
)

func NewRecruiters(db *mongo.Database) model.RecruitersRepository {
	return recruiters{collection: db.Collection("recruiters")}
}

type recruiters struct {
	collection *mongo.Collection
}

func (r recruiters) Insert(ctx context.Context, recruiter model.Recruiter) mo.Result[model.Recruiter] {
	recruiter.ID = bson.NewObjectID()
	if _, err := r.collection.InsertOne(ctx, recruiter); err != nil {
		return mo.Err[model.Recruiter](err)
	}
	return mo.Ok(recruiter)
}

func (r recruiters) GetByID(ctx context.Context, id bson.ObjectID) mo.Result[model.Recruiter] {
	return recruiterFrom(r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}))
}

func (r recruiters) GiveProfileURL(ctx context.Context, id bson.ObjectID, url string) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: id}, {Key: "profileUrl", Value: bson.D{{Key: "$in", Value: bson.A{"", nil}}}}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "profileUrl", Value: url}}}},
	)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r recruiters) AddEmail(ctx context.Context, id bson.ObjectID, email string) mo.Result[bool] {
	// An address is one Recruiter's, so ByEmail never has two to choose from.
	if _, err := r.collection.UpdateMany(ctx,
		bson.D{{Key: "_id", Value: bson.D{{Key: "$ne", Value: id}}}, {Key: "emails", Value: email}},
		bson.D{{Key: "$pull", Value: bson.D{{Key: "emails", Value: email}}}}); err != nil {
		return mo.Err[bool](err)
	}
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$addToSet", Value: bson.D{{Key: "emails", Value: email}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r recruiters) RemoveEmail(ctx context.Context, id bson.ObjectID, email string) mo.Result[model.Recruiter] {
	return recruiterFrom(r.collection.FindOneAndUpdate(ctx, bson.D{{Key: "_id", Value: id}},
		bson.D{{Key: "$pull", Value: bson.D{{Key: "emails", Value: email}}}},
		options.FindOneAndUpdate().SetReturnDocument(options.After)))
}

func (r recruiters) ByEmail(ctx context.Context, email string) mo.Result[model.Recruiter] {
	return recruiterFrom(r.collection.FindOne(ctx, bson.D{{Key: "emails", Value: email}}))
}

func recruiterFrom(found *mongo.SingleResult) mo.Result[model.Recruiter] {
	var recruiter model.Recruiter
	err := found.Decode(&recruiter)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Recruiter](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Recruiter](err)
	}
	return mo.Ok(recruiter)
}

func (r recruiters) Search(ctx context.Context, query string) mo.Result[[]model.Recruiter] {
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "$or", Value: bson.A{
		bson.D{{Key: "name", Value: careerutils.Containing(query)}},
		bson.D{{Key: "organisation", Value: careerutils.Containing(query)}},
		bson.D{{Key: "profileUrl", Value: query}},
		bson.D{{Key: "emails", Value: strings.ToLower(query)}},
	}}}, careerutils.ByName())
	if err != nil {
		return mo.Err[[]model.Recruiter](err)
	}
	found := []model.Recruiter{}
	if err := cursor.All(ctx, &found); err != nil {
		return mo.Err[[]model.Recruiter](err)
	}
	return mo.Ok(found)
}
