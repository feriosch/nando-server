package repository

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// NewGmailFilings returns the GmailFilingsRepository over the gmail_filings
// collection in db, creating its indexes: by Day for listing, and by when
// each entry was recorded for the tick's retention.
func NewGmailFilings(ctx context.Context, db *mongo.Database) mo.Result[model.GmailFilingsRepository] {
	collection := db.Collection("gmail_filings")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "day", Value: 1}, {Key: "at", Value: 1}}},
		{Keys: bson.D{{Key: "at", Value: 1}}},
	})
	if err != nil {
		return mo.Err[model.GmailFilingsRepository](err)
	}
	return mo.Ok[model.GmailFilingsRepository](gmailFilings{collection: collection})
}

// gmailFilings is the gmail_filings collection.
type gmailFilings struct {
	collection *mongo.Collection
}

func (r gmailFilings) Add(ctx context.Context, filings []model.GmailFiling) mo.Result[bool] {
	if len(filings) == 0 {
		return mo.Ok(true)
	}
	insertion, err := r.collection.InsertMany(ctx, filings)
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(insertion.Acknowledged)
}

func (r gmailFilings) List(ctx context.Context, filter model.GmailFilingsFilter, limit int) mo.Result[model.GmailFilingsPage] {
	query := bson.D{{Key: "day", Value: bson.D{{Key: "$gte", Value: filter.From}, {Key: "$lte", Value: filter.To}}}}
	if filter.Query != "" {
		pattern := bson.Regex{Pattern: regexp.QuoteMeta(filter.Query), Options: "i"}
		query = append(query, bson.E{Key: "$or", Value: bson.A{
			bson.D{{Key: "subject", Value: pattern}},
			bson.D{{Key: "from", Value: pattern}},
			bson.D{{Key: "reason", Value: pattern}},
		}})
	}
	// The newest limit+1, to tell whether there are more than limit.
	cursor, err := r.collection.Find(ctx, query, options.Find().
		SetSort(bson.D{{Key: "day", Value: -1}, {Key: "at", Value: -1}, {Key: "_id", Value: -1}}).
		SetLimit(int64(limit+1)))
	if err != nil {
		return mo.Err[model.GmailFilingsPage](err)
	}
	var list []model.GmailFiling
	err = cursor.All(ctx, &list)
	if err != nil {
		return mo.Err[model.GmailFilingsPage](err)
	}
	more := len(list) > limit
	if more {
		list = list[:limit]
	}
	slices.Reverse(list)
	return mo.Ok(model.GmailFilingsPage{Filings: list, More: more})
}

func (r gmailFilings) MarkUndone(ctx context.Context, id string, at time.Time) mo.Result[model.GmailFiling] {
	_, err := r.collection.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: id}, {Key: "undoneAt", Value: nil}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "undoneAt", Value: at}}}})
	if err != nil {
		return mo.Err[model.GmailFiling](err)
	}
	var filing model.GmailFiling
	err = r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&filing)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.GmailFiling](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.GmailFiling](err)
	}
	return mo.Ok(filing)
}

func (r gmailFilings) DeleteBefore(ctx context.Context, t time.Time) mo.Result[bool] {
	deletion, err := r.collection.DeleteMany(ctx, bson.D{{Key: "at", Value: bson.D{{Key: "$lt", Value: t}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(deletion.Acknowledged)
}
