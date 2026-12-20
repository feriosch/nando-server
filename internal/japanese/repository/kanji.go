package repository

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/japanese/model"
	"github.com/feriosch/nando-server/internal/japanese/utils"
)

func NewKanji(ctx context.Context, db *mongo.Database) mo.Result[model.KanjiRepository] {
	collection := db.Collection("kanji")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "kanji", Value: 1}},
		Options: options.Index().SetName("kanji"),
	})
	// benkyo's dump may have brought the same index under another name.
	var conflict mongo.CommandError
	if err != nil && !(errors.As(err, &conflict) && conflict.Code == indexOptionsConflict) {
		return mo.Err[model.KanjiRepository](err)
	}
	return mo.Ok[model.KanjiRepository](kanji{collection: collection})
}

// indexOptionsConflict is MongoDB's code for an index that exists under another name.
const indexOptionsConflict = 85

type kanji struct {
	collection *mongo.Collection
}

type kanjiDocument struct {
	ID         bson.ObjectID `bson:"_id"`
	Kanji      string        `bson:"kanji"`
	Spanish    string        `bson:"spanish"`
	On         string        `bson:"on"`
	Kun        string        `bson:"kun"`
	V1         int           `bson:"v1"`
	V2         int           `bson:"v2"`
	Story      string        `bson:"story"`
	Components []string      `bson:"components"`
}

func (d kanjiDocument) toKanji() model.Kanji {
	return model.Kanji{
		ID:         d.ID.Hex(),
		Kanji:      d.Kanji,
		Spanish:    d.Spanish,
		On:         d.On,
		Kun:        d.Kun,
		V1:         d.V1,
		V2:         d.V2,
		Story:      d.Story,
		Components: d.Components,
	}
}

var kanjiRowFields = bson.D{{Key: "kanji", Value: 1}, {Key: "spanish", Value: 1}}

var kanjiRowWithV1Fields = bson.D{{Key: "kanji", Value: 1}, {Key: "spanish", Value: 1}, {Key: "v1", Value: 1}}

func (r kanji) GetManyBySearch(ctx context.Context, q string, limit int) mo.Result[[]model.Kanji] {
	pattern := utils.SearchPattern(q)
	characters := strings.Split(q, "")
	// A Kanji whose character is in q matches it exactly.
	inQ := bson.D{{Key: "$in", Value: bson.A{"$kanji", literal(characters)}}}
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{{Key: "$or", Value: bson.A{
			bson.D{{Key: "kanji", Value: bson.D{{Key: "$in", Value: characters}}}},
			utils.MatchesAny(pattern, "spanish"),
		}}}}},
		{{Key: "$addFields", Value: bson.D{
			{Key: "_exact", Value: bson.D{{Key: "$or", Value: bson.A{inQ, utils.IsExact(pattern, "spanish")}}}},
			{Key: "_length", Value: bson.D{{Key: "$cond", Value: bson.A{inQ, 1, utils.MatchedLength(pattern, "spanish")}}}},
			// The Kanji of a Word come in the order it is spelled.
			{Key: "_position", Value: positionIn(q)},
		}}},
		{{Key: "$sort", Value: bson.D{{Key: "_exact", Value: -1}, {Key: "_length", Value: 1}, {Key: "_position", Value: 1}, {Key: "v1", Value: 1}, {Key: "_id", Value: 1}}}},
		{{Key: "$limit", Value: limit}},
		{{Key: "$project", Value: kanjiRowFields}},
	})
	if err != nil {
		return mo.Err[[]model.Kanji](err)
	}
	return toKanji(ctx, cursor)
}

func (r kanji) GetManyBySpelling(ctx context.Context, spelling string) mo.Result[[]model.Kanji] {
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.D{{Key: "kanji", Value: bson.D{{Key: "$in", Value: strings.Split(spelling, "")}}}}}},
		{{Key: "$addFields", Value: bson.D{{Key: "_position", Value: positionIn(spelling)}}}},
		{{Key: "$sort", Value: bson.D{{Key: "_position", Value: 1}, {Key: "_id", Value: 1}}}},
		{{Key: "$project", Value: kanjiRowWithV1Fields}},
	})
	if err != nil {
		return mo.Err[[]model.Kanji](err)
	}
	found := toKanji(ctx, cursor)
	if found.IsError() {
		return found
	}
	// A character benkyo stored twice comes back once: the first stored.
	seen := map[string]bool{}
	return mo.Ok(slices.DeleteFunc(found.MustGet(), func(k model.Kanji) bool {
		duplicate := seen[k.Kanji]
		seen[k.Kanji] = true
		return duplicate
	}))
}

func (r kanji) GetOneByID(ctx context.Context, id string) mo.Result[model.Kanji] {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return mo.Err[model.Kanji](coreutils.ErrNotFound)
	}
	var d kanjiDocument
	err = r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: oid}}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Kanji](coreutils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Kanji](err)
	}
	return mo.Ok(d.toKanji())
}

func (r kanji) GetOneByCharacter(ctx context.Context, character string) mo.Result[model.Kanji] {
	var d kanjiDocument
	err := r.collection.FindOne(ctx, bson.D{{Key: "kanji", Value: character}}).Decode(&d)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Kanji](coreutils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Kanji](err)
	}
	return mo.Ok(d.toKanji())
}

func (r kanji) GetManyByKeywords(ctx context.Context, keywords []string) mo.Result[[]model.Kanji] {
	cursor, err := r.collection.Find(ctx, bson.D{{Key: "spanish", Value: bson.D{{Key: "$in", Value: keywords}}}}, options.Find().SetProjection(kanjiRowFields))
	if err != nil {
		return mo.Err[[]model.Kanji](err)
	}
	return toKanji(ctx, cursor)
}

// positionIn is where the Kanji's character first appears in text, or -1.
func positionIn(text string) bson.D {
	return bson.D{{Key: "$indexOfCP", Value: bson.A{literal(text), "$kanji"}}}
}

// literal keeps MongoDB from reading text the Owner typed that starts with "$" as a field path.
func literal(v any) bson.D {
	return bson.D{{Key: "$literal", Value: v}}
}

func toKanji(ctx context.Context, cursor *mongo.Cursor) mo.Result[[]model.Kanji] {
	var docs []kanjiDocument
	if err := cursor.All(ctx, &docs); err != nil {
		return mo.Err[[]model.Kanji](err)
	}
	list := make([]model.Kanji, len(docs))
	for i, d := range docs {
		list[i] = d.toKanji()
	}
	return mo.Ok(list)
}
