package repository

import (
	"context"
	"errors"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/japanese/model"
)

func NewDecks(db *mongo.Database) model.DecksRepository {
	return decks{collection: db.Collection("decks")}
}

type decks struct {
	collection *mongo.Collection
}

type deckDocument struct {
	ID       string `bson:"_id"`
	Undoable string `bson:"undoable"`
}

func (r decks) GetUndoable(ctx context.Context, deck model.Deck) mo.Result[string] {
	var doc deckDocument
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: string(deck)}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return mo.Ok("")
	}
	if err != nil {
		return mo.Err[string](err)
	}
	return mo.Ok(doc.Undoable)
}

func (r decks) SetUndoable(ctx context.Context, deck model.Deck, reviewID string) mo.Result[bool] {
	res, err := r.collection.UpdateByID(ctx, string(deck),
		bson.D{{Key: "$set", Value: bson.D{{Key: "undoable", Value: reviewID}}}}, options.UpdateOne().SetUpsert(true))
	if err != nil {
		return mo.Err[bool](err)
	}
	return mo.Ok(res.Acknowledged)
}
