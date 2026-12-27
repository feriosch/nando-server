package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/career/model"
	careerutils "github.com/feriosch/nando-server/internal/career/utils"
	"github.com/feriosch/nando-server/internal/core/utils"
)

func NewOpportunities(db *mongo.Database) model.OpportunitiesRepository {
	return opportunities{collection: db.Collection("opportunities")}
}

type opportunities struct {
	collection *mongo.Collection
}

func (r opportunities) Insert(ctx context.Context, opportunity model.Opportunity) mo.Result[model.Opportunity] {
	opportunity.ID = bson.NewObjectID()
	if _, err := r.collection.InsertOne(ctx, opportunity); err != nil {
		return mo.Err[model.Opportunity](err)
	}
	return mo.Ok(opportunity)
}

func (r opportunities) GetByID(ctx context.Context, id bson.ObjectID) mo.Result[model.Opportunity] {
	var opportunity model.Opportunity
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&opportunity)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Opportunity](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Opportunity](err)
	}
	return mo.Ok(opportunity)
}

func (r opportunities) Replace(ctx context.Context, opportunity model.Opportunity) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: opportunity.ID}}, opportunity)
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r opportunities) Delete(ctx context.Context, id bson.ObjectID) mo.Result[bool] {
	res, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.DeletedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r opportunities) ByRecruiter(ctx context.Context, recruiterID bson.ObjectID) mo.Result[[]model.Opportunity] {
	return r.find(ctx, bson.D{{Key: "recruiterId", Value: recruiterID}})
}

func (r opportunities) ByCompany(ctx context.Context, companyID bson.ObjectID) mo.Result[[]model.Opportunity] {
	return r.find(ctx, bson.D{{Key: "companyId", Value: companyID}})
}

func (r opportunities) Search(ctx context.Context, query string, companyIDs []bson.ObjectID) mo.Result[[]model.Opportunity] {
	return r.find(ctx, bson.D{{Key: "$or", Value: bson.A{
		bson.D{{Key: "role", Value: careerutils.Containing(query)}},
		bson.D{{Key: "companyId", Value: bson.D{{Key: "$in", Value: companyIDs}}}},
	}}})
}

func (r opportunities) OpenWithStepOn(ctx context.Context, date string) mo.Result[[]model.Opportunity] {
	return r.find(ctx, bson.D{
		{Key: "stage", Value: bson.D{{Key: "$ne", Value: model.StageClosed}}},
		{Key: "steps.date", Value: date},
	})
}

func (r opportunities) Open(ctx context.Context) mo.Result[[]model.Opportunity] {
	return r.find(ctx, bson.D{{Key: "stage", Value: bson.D{{Key: "$ne", Value: model.StageClosed}}}})
}

func (r opportunities) Fade(ctx context.Context, o model.Opportunity) mo.Result[bool] {
	// Only as it was read: a Tool that changed it since restarts its 30 days.
	result, err := r.collection.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: o.ID}, {Key: "stage", Value: o.Stage}, {Key: "updatedAt", Value: o.UpdatedAt}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "stage", Value: model.StageClosed},
			{Key: "outcome", Value: model.OutcomeFaded},
			{Key: "closedFrom", Value: o.Stage},
		}}},
	)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(result.ModifiedCount == 1)
}

// find is oldest first.
func (r opportunities) find(ctx context.Context, filter bson.D) mo.Result[[]model.Opportunity] {
	cursor, err := r.collection.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "createdAt", Value: 1}, {Key: "_id", Value: 1}}))
	if err != nil {
		return mo.Err[[]model.Opportunity](err)
	}
	found := []model.Opportunity{}
	if err := cursor.All(ctx, &found); err != nil {
		return mo.Err[[]model.Opportunity](err)
	}
	return mo.Ok(found)
}
