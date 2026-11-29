package repository

import (
	"context"
	"errors"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/feriosch/nando-server/internal/japanese/model"
)

// NewDecks returns the DecksRepository over the decks collection in db: one
// document per Deck, keyed by its name.
func NewDecks(db *mongo.Database) model.DecksRepository {
	return decks{collection: db.Collection("decks")}
}

// decks is the decks collection.
type decks struct {
	collection *mongo.Collection
}

// deckDocument is what is stored about a Deck.
type deckDocument struct {
	ID string `bson:"_id"`
	// Undoable is the ID of the Review the Owner can undo, or "".
	Undoable string `bson:"undoable"`
}

func (r decks) GetUndoable(ctx context.Context, deck model.Deck) (string, error) {
	var doc deckDocument
	err := r.collection.FindOne(ctx, bson.D{{Key: "_id", Value: string(deck)}}).Decode(&doc)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return "", nil
	}
	return doc.Undoable, err
}

func (r decks) SetUndoable(ctx context.Context, deck model.Deck, reviewID string) error {
	_, err := r.collection.UpdateByID(ctx, string(deck),
		bson.D{{Key: "$set", Value: bson.D{{Key: "undoable", Value: reviewID}}}}, options.UpdateOne().SetUpsert(true))
	return err
}
