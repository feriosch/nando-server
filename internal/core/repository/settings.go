package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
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

// stored is the settings document as it may be stored: the Gmail Digest was
// first saved as mailDigest (#150), before it was renamed (#157).
type stored struct {
	model.Settings `bson:",inline"`
	MailDigest     *model.GmailDigest `bson:"mailDigest,omitempty"`
}

func (r settings) Find(ctx context.Context) mo.Result[model.Settings] {
	var s stored
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: settingsID}}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Err[model.Settings](utils.ErrNotFound)
	}
	if err != nil {
		return mo.Err[model.Settings](err)
	}
	if s.GmailDigest.Time == "" && s.MailDigest != nil {
		// Saved under its old name; Save replaces the document, so the next
		// save stores it under the new one.
		s.GmailDigest = *s.MailDigest
	}
	return mo.Ok(s.Settings)
}

func (r settings) Save(ctx context.Context, s model.Settings) mo.Result[bool] {
	res, err := r.collection.ReplaceOne(ctx, bson.D{{Key: "_id", Value: settingsID}}, s, options.Replace().SetUpsert(true))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
