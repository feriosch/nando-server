package repository

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
)

// settingsID is the _id of the only settings document.
const settingsID = "settings"

// NewSettings returns the SettingsRepository over the settings collection in db.
func NewSettings(db *mongo.Database) model.SettingsRepository {
	return settings{collection: db.Collection("settings")}
}

// settings is the settings collection.
type settings struct {
	collection *mongo.Collection
}

// Find starts from the defaults, so a setting added after the document was
// saved, such as songHunt, reads as its default.
func (r settings) Find(ctx context.Context) (model.Settings, error) {
	s := model.DefaultSettings()
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: settingsID}}).Decode(&s)
	return s, utils.NotFound(err)
}

// Save writes only the settings' own fields, so the spotify part of the
// document (spotify.go) is kept.
func (r settings) Save(ctx context.Context, s model.Settings) error {
	_, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: settingsID}},
		bson.D{{Key: "$set", Value: settingsFields(s)}}, options.UpdateOne().SetUpsert(true))
	return err
}

// settingsFields are the settings' own fields in their document.
func settingsFields(s model.Settings) bson.D {
	return bson.D{
		{Key: "learningLimit", Value: s.LearningLimit},
		{Key: "mixTargets", Value: s.MixTargets},
		{Key: "tasteProfile", Value: s.TasteProfile},
		{Key: "songHunt", Value: s.SongHunt},
	}
}
