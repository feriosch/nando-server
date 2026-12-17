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

const settingsID = "settings"

func NewSettings(db *mongo.Database) model.SettingsRepository {
	return settings{collection: db.Collection("settings")}
}

type settings struct {
	collection *mongo.Collection
}

// stored also reads the Gmail Digest under its first name, mailDigest (#150, #157).
type stored struct {
	model.Settings `bson:",inline"`
	MailDigest     mo.Option[model.GmailDigest] `bson:"mailDigest,omitempty"`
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
	if digest, ok := s.MailDigest.Get(); ok && s.GmailDigest.Time == "" {
		// The next save stores it under the new name.
		s.GmailDigest = digest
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
