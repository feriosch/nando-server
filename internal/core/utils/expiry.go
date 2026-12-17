package utils

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ExpiresAtIndex deletes documents up to about a minute late, so queries must match only Unexpired ones.
var ExpiresAtIndex = mongo.IndexModel{
	Keys:    bson.D{{Key: "expiresAt", Value: 1}},
	Options: options.Index().SetExpireAfterSeconds(0),
}

// Unexpired matches documents whose expiresAt is after now.
func Unexpired(now time.Time) bson.E {
	return bson.E{Key: "expiresAt", Value: bson.D{{Key: "$gt", Value: now}}}
}
