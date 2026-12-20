package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
)

// settingsID is the _id of the only settings document.
const settingsID = "settings"

func NewSettings(db *mongo.Database) model.SettingsRepository {
	return settings{collection: db.Collection("settings")}
}

type settings struct {
	collection *mongo.Collection
}

// Find starts from the defaults, so a setting added later reads as its default.
func (r settings) Find(ctx context.Context) mo.Result[model.Settings] {
	s := model.DefaultSettings()
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: settingsID}}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Settings](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Settings](err)
	}
	return mo.Ok(s)
}

// Save writes only the settings' own fields, keeping the spotify part.
func (r settings) Save(ctx context.Context, s model.Settings) mo.Result[bool] {
	res, err := r.collection.UpdateOne(ctx, bson.D{{Key: "_id", Value: settingsID}},
		bson.D{{Key: "$set", Value: settingsFields(s)}}, options.UpdateOne().SetUpsert(true))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}

func settingsFields(s model.Settings) bson.D {
	return bson.D{
		{Key: "learningLimit", Value: s.LearningLimit},
		{Key: "mixTargets", Value: s.MixTargets},
		{Key: "tasteProfile", Value: s.TasteProfile},
		{Key: "songHunt", Value: s.SongHunt},
	}
}
