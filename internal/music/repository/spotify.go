package repository

import (
	"context"
	"errors"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
)

// NewSpotify returns the SpotifyRepository over the spotify part of the
// settings document in db.
func NewSpotify(db *mongo.Database) model.SpotifyRepository {
	return spotify{collection: db.Collection("settings")}
}

// spotify is the spotify field of the settings document.
type spotify struct {
	collection *mongo.Collection
}

func (r spotify) Find(ctx context.Context) (model.Spotify, error) {
	var doc struct {
		Spotify model.Spotify `bson:"spotify"`
	}
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: settingsID}},
		options.FindOne().SetProjection(bson.D{{Key: "spotify", Value: 1}})).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return doc.Spotify, nil
	}
	return doc.Spotify, err
}

// set sets fields, written as "spotify.<field>", in the settings document
// filter also matches, creating the document with the default settings if
// there is none.
func (r spotify) set(ctx context.Context, filter bson.D, fields bson.D) (*mongo.UpdateResult, error) {
	update := bson.D{{Key: "$set", Value: fields}}
	upsert := len(filter) == 0
	if upsert {
		// The settings' own fields, so the settings read as their defaults.
		update = append(update, bson.E{Key: "$setOnInsert", Value: settingsFields(model.DefaultSettings())})
	}
	return r.collection.UpdateOne(ctx, append(bson.D{{Key: "_id", Value: settingsID}}, filter...), update,
		options.UpdateOne().SetUpsert(upsert))
}

func (r spotify) Connect(ctx context.Context, tokens model.SpotifyTokens, at time.Time) error {
	_, err := r.set(ctx, nil, bson.D{{Key: "spotify.tokens", Value: tokens}, {Key: "spotify.connectedAt", Value: at}})
	return err
}

func (r spotify) Refresh(ctx context.Context, was string, tokens model.SpotifyTokens) error {
	return utils.Matched(r.set(ctx, bson.D{{Key: "spotify.tokens.refresh", Value: was}},
		bson.D{{Key: "spotify.tokens", Value: tokens}}))
}

func (r spotify) Disconnect(ctx context.Context, refresh string) error {
	filter := bson.D{{Key: "_id", Value: settingsID}}
	if refresh != "" {
		filter = append(filter, bson.E{Key: "spotify.tokens.refresh", Value: refresh})
	}
	_, err := r.collection.UpdateOne(ctx, filter, bson.D{{Key: "$set", Value: bson.D{
		{Key: "spotify.tokens", Value: nil}, {Key: "spotify.connectedAt", Value: nil},
	}}})
	return err
}

func (r spotify) SavePlaylists(ctx context.Context, inbox, karaoke string) error {
	_, err := r.set(ctx, nil, bson.D{{Key: "spotify.inboxPlaylistId", Value: inbox}, {Key: "spotify.karaokePlaylistId", Value: karaoke}})
	return err
}

func (r spotify) SaveSync(ctx context.Context, record model.SyncRecord, synced int64) error {
	if _, err := r.set(ctx, nil, bson.D{{Key: "spotify.lastSync", Value: record}}); err != nil || record.Error != "" {
		return err
	}
	// $max, so a sync that started earlier never undoes a later one's count.
	_, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: settingsID}},
		bson.D{{Key: "$max", Value: bson.D{{Key: "spotify.synced", Value: synced}}}})
	return err
}

func (r spotify) CountChange(ctx context.Context) error {
	_, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: settingsID}}, bson.D{
		{Key: "$inc", Value: bson.D{{Key: "spotify.changes", Value: 1}}},
		{Key: "$setOnInsert", Value: settingsFields(model.DefaultSettings())},
	}, options.UpdateOne().SetUpsert(true))
	return err
}

// NewSpotifyStates returns the SpotifyStatesRepository over the
// spotify_states collection in db, from which MongoDB deletes each state
// once it expires.
func NewSpotifyStates(ctx context.Context, db *mongo.Database) (model.SpotifyStatesRepository, error) {
	collection := db.Collection("spotify_states")
	_, err := collection.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "expiresAt", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0),
	})
	return spotifyStates{collection: collection}, err
}

// spotifyStates is the spotify_states collection.
type spotifyStates struct {
	collection *mongo.Collection
}

func (r spotifyStates) Insert(ctx context.Context, hash string, expiresAt time.Time) error {
	_, err := r.collection.InsertOne(ctx, bson.D{{Key: "_id", Value: hash}, {Key: "expiresAt", Value: expiresAt}})
	return err
}

func (r spotifyStates) Take(ctx context.Context, hash string, now time.Time) (bool, error) {
	var state struct {
		ExpiresAt time.Time `bson:"expiresAt"`
	}
	err := utils.NotFound(r.collection.FindOneAndDelete(ctx, bson.D{{Key: "_id", Value: hash}}).Decode(&state))
	if errors.Is(err, utils.ErrNotFound) {
		return false, nil
	}
	return err == nil && now.Before(state.ExpiresAt), err
}
