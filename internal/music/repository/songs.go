package repository

import (
	"context"
	"errors"
	"regexp"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
)

// NewSongs returns the SongsRepository over the songs collection in db, whose
// normalized title and artist key is unique.
func NewSongs(ctx context.Context, db *mongo.Database) (model.SongsRepository, error) {
	collection := db.Collection("songs")
	_, err := collection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "key", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "progressAt", Value: -1}}},
	})
	return songs{collection: collection}, err
}

// songs is the songs collection.
type songs struct {
	collection *mongo.Collection
}

func (r songs) Insert(ctx context.Context, song model.Song) (string, error) {
	song.ID = bson.NewObjectID().Hex()
	_, err := r.collection.InsertOne(ctx, song)
	if mongo.IsDuplicateKeyError(err) {
		return "", model.ErrSongExists
	}
	return song.ID, err
}

func (r songs) Find(ctx context.Context, id string) (model.Song, error) {
	return r.findOne(ctx, bson.D{{Key: "_id", Value: id}})
}

func (r songs) FindKey(ctx context.Context, key string) (model.Song, error) {
	return r.findOne(ctx, bson.D{{Key: "key", Value: key}})
}

func (r songs) findOne(ctx context.Context, filter bson.D) (model.Song, error) {
	var song model.Song
	err := r.collection.FindOne(ctx, filter).Decode(&song)
	return song, utils.NotFound(err)
}

func (r songs) List(ctx context.Context, f model.SongFilter) ([]model.Song, error) {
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
		return nil, err
	}
	list := []model.Song{}
	return list, cursor.All(ctx, &list)
}

func (r songs) Replace(ctx context.Context, song model.Song, was model.Progress) error {
	result, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: song.ID}, {Key: "progress", Value: was}}, song)
	if mongo.IsDuplicateKeyError(err) {
		return model.ErrSongExists
	}
	if err != nil || result.MatchedCount > 0 {
		return err
	}
	// Either the Song is gone, or it moved from was.
	if _, err := r.Find(ctx, song.ID); err != nil {
		return err
	}
	return model.ErrSongChanged
}

func (r songs) MoveProgress(ctx context.Context, song model.Song, was model.Progress) (model.Song, error) {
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
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return saved, err
	}
	// Either the Song is gone, or it moved from was.
	if _, err := r.Find(ctx, song.ID); err != nil {
		return saved, err
	}
	return saved, model.ErrSongChanged
}

func (r songs) CountByProgress(ctx context.Context) (map[model.Progress]int, error) {
	cursor, err := r.collection.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$group", Value: bson.D{{Key: "_id", Value: "$progress"}, {Key: "count", Value: bson.D{{Key: "$sum", Value: 1}}}}}},
	})
	if err != nil {
		return nil, err
	}
	var groups []struct {
		Progress model.Progress `bson:"_id"`
		Count    int            `bson:"count"`
	}
	if err := cursor.All(ctx, &groups); err != nil {
		return nil, err
	}
	counts := map[model.Progress]int{}
	for _, g := range groups {
		counts[g.Progress] = g.Count
	}
	return counts, nil
}

func (r songs) MarkAsked(ctx context.Context, ids []string, at time.Time) error {
	_, err := r.collection.UpdateMany(ctx,
		bson.D{
			{Key: "_id", Value: bson.D{{Key: "$in", Value: ids}}},
			{Key: "progress", Value: model.Skipped},
			{Key: "skip.askedAt", Value: nil},
		},
		bson.D{{Key: "$set", Value: bson.D{{Key: "skip.askedAt", Value: at}}}})
	return err
}

func (r songs) Delete(ctx context.Context, id string) error {
	return utils.Deleted(r.collection.DeleteOne(ctx, bson.D{{Key: "_id", Value: id}}))
}
