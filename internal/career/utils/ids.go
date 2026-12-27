package utils

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
)

// ID is the id hex names in a Tool's arguments, or NoSuch(what, hex).
func ID(what, hex string) mo.Result[bson.ObjectID] {
	id, err := bson.ObjectIDFromHex(hex)
	if err != nil {
		return mo.Err[bson.ObjectID](NoSuch(what, hex))
	}
	return mo.Ok(id)
}

func NoSuch(what, hex string) error {
	return fmt.Errorf("no %s has the id %q", what, hex)
}

// Found is err, but NoSuch(what, hex) for Core's utils.ErrNotFound.
func Found(err error, what, hex string) error {
	if errors.Is(err, coreutils.ErrNotFound) {
		return NoSuch(what, hex)
	}
	return err
}

// FromPath is what get finds for the id in r's path, or false once it answered 404 or 500.
func FromPath[T any](w http.ResponseWriter, r *http.Request, what string, get func(context.Context, bson.ObjectID) mo.Result[T]) (T, bool) {
	var none T
	id, err := bson.ObjectIDFromHex(r.PathValue("id"))
	if err != nil {
		http.Error(w, "there's no such "+what, http.StatusNotFound)
		return none, false
	}
	found := get(r.Context(), id)
	switch {
	case errors.Is(found.Error(), coreutils.ErrNotFound):
		http.Error(w, "there's no such "+what, http.StatusNotFound)
		return none, false
	case found.IsError():
		coreutils.ServerError(w, found.Error())
		return none, false
	}
	return found.MustGet(), true
}
