package repository

import (
	"context"
	"errors"
	"regexp"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
)

func NewSongs(ctx context.Context, db *mongo.Database) mo.Result[model.SongsRepository] {
	collection := db.Collection("songs")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "key", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "progressAt", Value: -1}}},
	})
	if err != nil {
		return mo.Err[model.SongsRepository](err)
	}
	return mo.Ok[model.SongsRepository](songs{collection: collection})
}

type songs struct {
	collection *mongo.Collection
}

func (r songs) Insert(ctx context.Context, song model.Song) mo.Result[string] {
	song.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, song)
	if mongo.IsDuplicateKeyError(err) {
		return mo.Err[string](model.ErrSongExists)
	}
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(song.ID)
}

func (r songs) Find(ctx context.Context, id string) mo.Result[model.Song] {
	return r.findOne(ctx, bson.D{{Key: "_id", Value: id}})
}

func (r songs) FindKey(ctx context.Context, key string) mo.Result[model.Song] {
	return r.findOne(ctx, bson.D{{Key: "key", Value: key}})
}

func (r songs) findOne(ctx context.Context, filter bson.D) mo.Result[model.Song] {
	var song model.Song
	err := r.collection.FindOne(ctx, filter).Decode(&song)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Song](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Song](err)
	}
	return mo.Ok(song)
}

func (r songs) List(ctx context.Context, f model.SongFilter) mo.Result[[]model.Song] {
	filter := bson.D{}
	if len(f.Progress) > 0 {
		filter = append(filter, bson.E{Key: "progress", Value: bson.D{{Key: "$in", Value: f.Progress}}})
	}
	if f.Language != "" {
		filter = append(filter, bson.E{Key: "language", Value: f.Language})
	}
	if f.Crowd != "" {
		filter = append(filter, bson.E{Key: "crowd", Value: f.Crowd})
	}
	if f.Kind != "" {
		filter = append(filter, bson.E{Key: "kind", Value: f.Kind})
	}
	if f.Query != "" {
		text := bson.Regex{Pattern: regexp.QuoteMeta(f.Query), Options: "i"}
		filter = append(filter, bson.E{Key: "$or", Value: bson.A{
			bson.D{{Key: "title", Value: text}},
			bson.D{{Key: "titleReading", Value: text}},
			bson.D{{Key: "artist", Value: text}},
		}})
	}
	order := -1
	if f.OldestFirst {
		order = 1
	}
	sorted := options.Find().
		SetSort(bson.D{{Key: "progressAt", Value: order}, {Key: "_id", Value: order}}).
		SetLimit(int64(f.Limit))
	cursor, err := r.collection.Find(ctx, filter, sorted)
	if err != nil {
		return mo.Err[[]model.Song](err)
	}
	list := []model.Song{}
	if err := cursor.All(ctx, &list); err != nil {
		return mo.Err[[]model.Song](err)
	}
	return mo.Ok(list)
}

func (r songs) Replace(ctx context.Context, song model.Song, was model.Progress) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: song.ID}, {Key: "progress", Value: was}}, song)
	if mongo.IsDuplicateKeyError(err) {
		return mo.Err[bool](model.ErrSongExists)
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.MatchedCount > 0 {
		return mo.Ok(res.Acknowledged)
	}
	return mo.Err[bool](r.goneOrChanged(ctx, song.ID))
}

// goneOrChanged is why a Song wasn't at the Progress a save expected.
func (r songs) goneOrChanged(ctx context.Context, id string) error {
	if found := r.Find(ctx, id); found.IsError() {
		return found.Error()
	}
	return model.ErrSongChanged
}

func (r songs) MoveProgress(ctx context.Context, song model.Song, was model.Progress) mo.Result[model.Song] {
	var saved model.Song
	err := r.collection.FindOneAndUpdate(ctx,
		bson.D{{Key: "_id", Value: song.ID}, {Key: "progress", Value: was}},
		bson.D{{Key: "$set", Value: bson.D{
			{Key: "progress", Value: song.Progress},
			{Key: "progressAt", Value: song.ProgressAt},
			{Key: "decidedAt", Value: song.DecidedAt},
			{Key: "skip", Value: song.Skip},
		}}},
		options.FindOneAndUpdate().SetReturnDocument(options.After),
	).Decode(&saved)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Song](r.goneOrChanged(ctx, song.ID))
	}
	if err != nil {
		return mo.Err[model.Song](err)
	}
	return mo.Ok(saved)
}

func (r songs) CountByProgress(ctx context.Context) mo.Result[map[model.Progress]int] {
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$progress"}, {Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	})
	if err != nil {
		return mo.Err[map[model.Progress]int](err)
	}
	var groups []struct {
		Progress model.Progress `bson:"_id"`
		Count    int            `bson:"count"`
	}
	if err := cursor.All(ctx, &groups); err != nil {
		return mo.Err[map[model.Progress]int](err)
	}
	counts := map[model.Progress]int{}
	for _, g := range groups {
		counts[g.Progress] = g.Count
	}
	return mo.Ok(counts)
}

func (r songs) MarkAsked(ctx context.Context, ids []string, at time.Time) mo.Result[bool] {
	res, err := r.collection.UpdateMany(ctx,
		bson.D{
			{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}},
			{Key: "progress", Value: model.Skipped},
			{Key: "skip.askedAt", Value: nil},
		},
		bson.D{{Key: "$set", Value: bson.D{{Key: "skip.askedAt", Value: at}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r songs) Delete(ctx context.Context, id string) mo.Result[bool] {
	res, err := r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}})
	if err != nil {
		return mo.Err[bool](err)
	}
	if res.DeletedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.Acknowledged)
}
