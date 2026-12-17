package model

import (
	"context"
	"time"

	"github.com/samber/mo"
)

// Meal is something the Owner eats repeatedly, saved to log it in one go.
type Meal struct {
	ID         string               `bson:"_id"`
	Name       string               `bson:"name"`
	Kcal       int                  `bson:"kcal"`     // per serving
	Store      string               `bson:"store"`    // "" if not set
	Emoji      string               `bson:"emoji"`    // "" if not set
	ImageURL   string               `bson:"imageUrl"` // "" if not set
	Tags       []string             `bson:"tags"`
	Pinned     bool                 `bson:"pinned"`
	ArchivedAt mo.Option[time.Time] `bson:"archivedAt"` // None while in use
	CreatedAt  time.Time            `bson:"createdAt"`
}

type MealsRepository interface {
	// Insert returns the Meal's new ID.
	Insert(ctx context.Context, meal Meal) mo.Result[string]
	// List returns the archived Meals or those in use, by name.
	List(ctx context.Context, archived bool) mo.Result[[]Meal]
	Find(ctx context.Context, id string) mo.Result[Meal]
	// Update changes what the Owner can edit, not whether the Meal is archived.
	Update(ctx context.Context, meal Meal) mo.Result[bool]
	// SetArchivedAt restores the Meal if archivedAt is None.
	SetArchivedAt(ctx context.Context, id string, archivedAt mo.Option[time.Time]) mo.Result[bool]
}

type MealJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kcal int    `json:"kcal"`
	// Pointers, as a mo.Option would write "&" as \u0026 in a Tool's answer.
	Store    *string  `json:"store"`
	Emoji    *string  `json:"emoji"`
	ImageURL *string  `json:"imageUrl"`
	Tags     []string `json:"tags"`
	Pinned   bool     `json:"pinned"`
	Archived bool     `json:"archived"`
}

// MealBody is what the Owner can set of a Meal.
type MealBody struct {
	Name     string            `json:"name"`
	Kcal     mo.Option[int]    `json:"kcal"`
	Store    mo.Option[string] `json:"store"`
	Emoji    mo.Option[string] `json:"emoji"`
	ImageURL mo.Option[string] `json:"imageUrl"`
	Tags     []string          `json:"tags"`
	Pinned   bool              `json:"pinned"`
}
