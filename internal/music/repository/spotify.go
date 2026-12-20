package repository

import (
	"context"
	"errors"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
)

// NewSpotify is over the spotify part of the settings document.
func NewSpotify(db *mongo.Database) model.SpotifyRepository {
	return spotify{collection: db.Collection("settings")}
}

type spotify struct {
	collection *mongo.Collection
}

func (r spotify) Find(ctx context.Context) mo.Result[model.Spotify] {
	var doc struct {
		Spotify model.Spotify `bson:"spotify"`
	}
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: settingsID}},
		options.FindOne().SetProjection(bson.D{{Key: "spotify", Value: 1}})).Decode(&doc)
	if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Spotify](err)
	}
	return mo.Ok(doc.Spotify)
}

// set sets fields ("spotify.<field>") in the settings document while filter matches. With no filter it creates the
// document, with the default settings, if there is none.
func (r spotify) set(ctx context.Context, filter bson.D, fields bson.D) mo.Result[*mongo.UpdateResult] {
	update := bson.D{{Key: "$set", Value: fields}}
	upsert := len(filter) == 0
	if upsert {
		update = append(update, bson.E{Key: "$setOnInsert", Value: settingsFields(model.DefaultSettings())})
	}
	res, err := r.collection.UpdateOne(ctx, append(bson.D{{Key: "_id", Value: settingsID}}, filter...), update,
		options.UpdateOne().SetUpsert(upsert))
	if err != nil {
		return mo.Err[*mongo.UpdateResult](err)
	}
	return mo.Ok(res)
}

func acknowledged(res mo.Result[*mongo.UpdateResult]) mo.Result[bool] {
	if res.IsError() {
		return mo.Err[bool](res.Error())
	}
	return mo.Ok(res.MustGet().Acknowledged)
}

func (r spotify) Connect(ctx context.Context, tokens model.SpotifyTokens, at time.Time) mo.Result[bool] {
	return acknowledged(r.set(ctx, nil, bson.D{{Key: "spotify.tokens", Value: tokens}, {Key: "spotify.connectedAt", Value: at}}))
}

func (r spotify) Refresh(ctx context.Context, was string, tokens model.SpotifyTokens) mo.Result[bool] {
	res := r.set(ctx, bson.D{{Key: "spotify.tokens.refresh", Value: was}}, bson.D{{Key: "spotify.tokens", Value: tokens}})
	if res.IsError() {
		return mo.Err[bool](res.Error())
	}
	if res.MustGet().MatchedCount == 0 {
		return mo.Err[bool](utils.ErrNotFound)
	}
	return mo.Ok(res.MustGet().Acknowledged)
}

func (r spotify) Disconnect(ctx context.Context, refresh string) mo.Result[bool] {
	filter := bson.D{{Key: "_id", Value: settingsID}}
	if refresh != "" {
		filter = append(filter, bson.E{Key: "spotify.tokens.refresh", Value: refresh})
	}
	res, err := r.collection.UpdateOne(ctx, filter, bson.D{{Key: "$set", Value: bson.D{
		{Key: "spotify.tokens", Value: nil}, {Key: "spotify.connectedAt", Value: nil},
	}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r spotify) SavePlaylists(ctx context.Context, inbox, karaoke string) mo.Result[bool] {
	return acknowledged(r.set(ctx, nil, bson.D{{Key: "spotify.inboxPlaylistId", Value: inbox}, {Key: "spotify.karaokePlaylistId", Value: karaoke}}))
}

func (r spotify) SaveSync(ctx context.Context, record model.SyncRecord, synced int64) mo.Result[bool] {
	saved := acknowledged(r.set(ctx, nil, bson.D{{Key: "spotify.lastSync", Value: record}}))
	if saved.IsError() || record.Error != "" {
		return saved
	}
	// $max, so a sync that started earlier never undoes a later one's count.
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: settingsID}},
		bson.D{{Key: "$max", Value: bson.D{{Key: "spotify.synced", Value: synced}}}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r spotify) CountChange(ctx context.Context) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: settingsID}}, bson.D{
		{Key: "$inc", Value: bson.D{{Key: "spotify.changes", Value: 1}}},
		{Key: "$setOnInsert", Value: settingsFields(model.DefaultSettings())},
	}, options.UpdateOne().SetUpsert(true))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

// NewSpotifyStates has MongoDB delete each state once it expires.
func NewSpotifyStates(ctx context.Context, db *mongo.Database) mo.Result[model.SpotifyStatesRepository] {
	collection := db.Collection("spotify_states")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0),
	})
	if err != nil {
		return mo.Err[model.SpotifyStatesRepository](err)
	}
	return mo.Ok[model.SpotifyStatesRepository](spotifyStates{collection: collection})
}

type spotifyStates struct {
	collection *mongo.Collection
}

func (r spotifyStates) Insert(ctx context.Context, hash string, expiresAt time.Time) mo.Result[bool] {
	res, err := r.collection.InsertOne(ctx, bson.D{{Key: "_id", Value: hash}, {Key: "expiresAt", Value: expiresAt}})
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func (r spotifyStates) Take(ctx context.Context, hash string, now time.Time) mo.Result[bool] {
	var state struct {
		ExpiresAt time.Time `bson:"expiresAt"`
	}
	err := r.collection.FindOneAndDelete(ctx, bson.D{{Key: "_id", Value: hash}}).Decode(&state)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Ok(false)
	}
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(now.Before(state.ExpiresAt))
}
