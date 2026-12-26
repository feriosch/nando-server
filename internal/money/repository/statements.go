package repository

import (
	"context"
	"errors"
	"regexp"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/money/model"
)

func NewStatements(ctx context.Context, db *mongo.Database) mo.Result[model.StatementsRepository] {
	collection := db.Collection("statements")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{{
		Keys:    bson.D{{Key: "accountId", Value: 1}, {Key: "from", Value: 1}, {Key: "to", Value: 1}},
		Options: options.Index().SetUnique(true),
	}, {
		Keys: bson.D{{Key: "transactions.id", Value: 1}},
	}})
	if err != nil {
		return mo.Err[model.StatementsRepository](err)
	}
	return mo.Ok[model.StatementsRepository](statements{collection: collection})
}

type statements struct {
	collection *mongo.Collection
}

var withoutTransactions = bson.D{{Key: "transactions", Value: 0}}

func (r statements) Save(ctx context.Context, s model.Statement) mo.Result[model.Statement] {
	period := bson.D{{Key: "accountId", Value: s.AccountID}, {Key: "from", Value: s.From}, {Key: "to", Value: s.To}}
	var old model.Statement
	err := r.collection.FindOne(ctx, period, options.FindOne().SetProjection(bson.D{{Key: "_id", Value: 1}})).Decode(&old)
	switch {
	case err == nil:
		s.ID = old.ID
	case errors.Is(err, mongo.ErrNoDocuments):
		s.ID = bson.NewObjectID().Hex()
	default:
		return mo.Err[model.Statement](err)
	}
	for i := range s.Transactions {
		s.Transactions[i].ID = bson.NewObjectID().Hex()
	}
	if _, err := r.collection.ReplaceOne(ctx, period, s, options.Replace().SetUpsert(true)); err != nil {
		return mo.Err[model.Statement](err)
	}
	return mo.Ok(s)
}

func (r statements) Find(ctx context.Context, id string) mo.Result[model.Statement] {
	var s model.Statement
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: id}}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Statement](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Statement](err)
	}
	return mo.Ok(s)
}

func (r statements) ForAccount(ctx context.Context, accountID, fromDay, toDay string) mo.Result[[]model.Statement] {
	filter := bson.D{{Key: "accountId", Value: accountID}}
	if fromDay != "" {
		filter = append(filter, bson.E{Key: "to", Value: bson.D{{Key: "$gte", Value: fromDay}}})
	}
	if toDay != "" {
		filter = append(filter, bson.E{Key: "from", Value: bson.D{{Key: "$lte", Value: toDay}}})
	}
	opts := options.Find().SetSort(bson.D{{Key: "from", Value: 1}}).SetProjection(withoutTransactions)
	cursor, err := r.collection.Find(ctx, filter, opts)
	if err != nil {
		return mo.Err[[]model.Statement](err)
	}
	list := []model.Statement{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.Statement](err)
	}
	return mo.Ok(list)
}

func (r statements) Delete(ctx context.Context, id string) mo.Result[bool] {
	res, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.DeletedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}

func (r statements) AccountHasStatements(ctx context.Context, accountID string) mo.Result[bool] {
	n, err := r.collection.CountDocuments(ctx, bson.D{{Key: "accountId", Value: accountID}}, options.Count().SetLimit(1))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(n > 0)
}

func (r statements) HasTransaction(ctx context.Context, accountID, exceptStatementID, day string, amount int64, rawText string) mo.Result[bool] {
	n, err := r.collection.CountDocuments(ctx, bson.D{
		{Key: "accountId", Value: accountID},
		{Key: "_id", Value: bson.D{{Key: "$ne", Value: exceptStatementID}}},
		{Key: "transactions", Value: bson.D{{Key: "$elemMatch", Value: bson.D{
			{Key: "day", Value: day}, {Key: "amount", Value: amount}, {Key: "rawText", Value: rawText},
			{Key: "duplicate", Value: bson.D{{Key: "$ne", Value: true}}},
		}}}},
	}, options.Count().SetLimit(1))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(n > 0)
}

func (r statements) Transactions(ctx context.Context, f model.TransactionFilter) mo.Result[[]model.FoundTransaction] {
	var match bson.D
	if f.AccountID != "" {
		match = append(match, bson.E{Key: "accountId", Value: f.AccountID})
	}
	lines := bson.D{{Key: "transaction.duplicate", Value: bson.D{{Key: "$ne", Value: true}}}}
	if f.FromMonth != "" {
		lines = append(lines, bson.E{Key: "transaction.day", Value: bson.D{{Key: "$gte", Value: f.FromMonth + "-01"}}})
	}
	if f.ToMonth != "" {
		// "~" sorts after every Day of the month.
		lines = append(lines, bson.E{Key: "transaction.day", Value: bson.D{{Key: "$lte", Value: f.ToMonth + "-~"}}})
	}
	if f.Kind != "" {
		lines = append(lines, bson.E{Key: "transaction.kind", Value: f.Kind})
	}
	for key, value := range map[string]string{
		"transaction.category": f.Category, "transaction.subcategoryId": f.SubcategoryID, "transaction.merchantId": f.MerchantID,
	} {
		if value != "" {
			lines = append(lines, bson.E{Key: key, Value: value})
		}
	}
	if unconfirmed, ok := f.Unconfirmed.Get(); ok {
		if unconfirmed {
			lines = append(lines, bson.E{Key: "transaction.unconfirmed", Value: true})
		} else {
			lines = append(lines, bson.E{Key: "transaction.unconfirmed", Value: bson.D{{Key: "$ne", Value: true}}})
		}
	}
	if oneOff, ok := f.OneOff.Get(); ok {
		if oneOff {
			lines = append(lines, bson.E{Key: "transaction.oneOff", Value: true})
		} else {
			lines = append(lines, bson.E{Key: "transaction.oneOff", Value: bson.D{{Key: "$ne", Value: true}}})
		}
	}
	if f.Text != "" {
		word := bson.Regex{Pattern: regexp.QuoteMeta(f.Text), Options: "i"}
		lines = append(lines, bson.E{Key: "$or", Value: bson.A{
			bson.D{{Key: "transaction.rawText", Value: word}}, bson.D{{Key: "transaction.note", Value: word}},
		}})
	}
	pipeline := mongo.Pipeline{}
	if len(match) > 0 {
		pipeline = append(pipeline, bson.D{{Key: "$match", Value: match}})
	}
	pipeline = append(pipeline,
		bson.D{{Key: "$unwind", Value: "$transactions"}},
		bson.D{{Key: "$project", Value: bson.D{
			{Key: "_id", Value: 0}, {Key: "transaction", Value: "$transactions"},
			{Key: "statementId", Value: "$_id"}, {Key: "accountId", Value: 1},
		}}},
	)
	pipeline = append(pipeline, bson.D{{Key: "$match", Value: lines}})
	pipeline = append(pipeline, bson.D{{Key: "$sort", Value: bson.D{{Key: "transaction.day", Value: 1}, {Key: "transaction.id", Value: 1}}}})
	if f.Limit > 0 {
		pipeline = append(pipeline, bson.D{{Key: "$limit", Value: f.Limit}})
	}
	cursor, err := r.collection.Aggregate(ctx, pipeline)
	if err != nil {
		return mo.Err[[]model.FoundTransaction](err)
	}
	list := []model.FoundTransaction{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.FoundTransaction](err)
	}
	return mo.Ok(list)
}

func (r statements) Duplicates(ctx context.Context, accountID, exceptStatementID string) mo.Result[[]model.FoundTransaction] {
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		bson.D{{Key: "$match", Value: bson.D{
			{Key: "accountId", Value: accountID},
			{Key: "_id", Value: bson.D{{Key: "$ne", Value: exceptStatementID}}},
			{Key: "transactions.duplicate", Value: true},
		}}},
		bson.D{{Key: "$unwind", Value: "$transactions"}},
		bson.D{{Key: "$match", Value: bson.D{{Key: "transactions.duplicate", Value: true}}}},
		bson.D{{Key: "$project", Value: bson.D{
			{Key: "_id", Value: 0}, {Key: "transaction", Value: "$transactions"},
			{Key: "statementId", Value: "$_id"}, {Key: "accountId", Value: 1},
		}}},
		bson.D{{Key: "$sort", Value: bson.D{{Key: "statementId", Value: 1}}}},
	})
	if err != nil {
		return mo.Err[[]model.FoundTransaction](err)
	}
	list := []model.FoundTransaction{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.FoundTransaction](err)
	}
	return mo.Ok(list)
}

func (r statements) Count(ctx context.Context, id string) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "transactions.id", Value: id}},
		bson.D{{Key: "$unset", Value: bson.D{{Key: "transactions.$.duplicate", Value: ""}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r statements) MoveSubcategory(ctx context.Context, from, into, intoCategory string) mo.Result[bool] {
	res, err := r.collection.UpdateMany(ctx, bson.D{{Key: "transactions.subcategoryId", Value: from}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "transactions.$[t].subcategoryId", Value: into}, {Key: "transactions.$[t].category", Value: intoCategory},
		}}},
		options.UpdateMany().SetArrayFilters([]any{bson.D{{Key: "t.subcategoryId", Value: from}}}))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r statements) FindTransaction(ctx context.Context, id string) mo.Result[model.FoundTransaction] {
	var s model.Statement
	err := r.collection.FindOne(ctx, bson.D{{Key: "transactions.id", Value: id}}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.FoundTransaction](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.FoundTransaction](err)
	}
	for _, t := range s.Transactions {
		if t.ID == id {
			return mo.Ok(model.FoundTransaction{Transaction: t, StatementID: s.ID, AccountID: s.AccountID})
		}
	}
	return mo.Err[model.FoundTransaction](utils.ErrNotFound)
}

func (r statements) UpdateTransaction(ctx context.Context, t model.Transaction) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "transactions.id", Value: t.ID}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "transactions.$", Value: t}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}
