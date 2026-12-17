package tests

import (
	"bytes"
	"testing"
	"time"

	"github.com/samber/mo"
	"go.mongodb.org/mongo-driver/v2/bson"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// Data saved when these were pointers must still be read, and saved the same.
func TestAnOptionIsStoredAsAPointerIs(t *testing.T) {
	type nested struct {
		Name string `bson:"name"`
	}
	type pointers struct {
		At     *time.Time `bson:"at,omitempty"`
		Count  *int       `bson:"count"`
		Day    *model.Day `bson:"day"`
		Nested *nested    `bson:"nested"`
		None   *int       `bson:"none"`
		Left   *time.Time `bson:"left,omitempty"`
	}
	type options struct {
		At     mo.Option[time.Time] `bson:"at,omitempty"`
		Count  mo.Option[int]       `bson:"count"`
		Day    mo.Option[model.Day] `bson:"day"`
		Nested mo.Option[nested]    `bson:"nested"`
		None   mo.Option[int]       `bson:"none"`
		Left   mo.Option[time.Time] `bson:"left,omitempty"`
	}
	at, count, day := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC), 0, model.Day("2026-12-17")
	want, err := bson.Marshal(pointers{At: &at, Count: &count, Day: &day, Nested: &nested{"a"}})
	if err != nil {
		t.Fatal(err)
	}

	decoder := bson.NewDecoder(bson.NewDocumentReader(bytes.NewReader(want)))
	decoder.SetRegistry(utils.OptionRegistry())
	read := options{None: mo.Some(1)}
	if err := decoder.Decode(&read); err != nil {
		t.Fatalf("read what pointers stored: %v", err)
	}
	if got, ok := read.At.Get(); !ok || !got.Equal(at) {
		t.Errorf("at = %v, %v; want %v", got, ok, at)
	}
	if read.Count != mo.Some(0) || read.Day != mo.Some(day) || read.Nested != mo.Some(nested{"a"}) {
		t.Errorf("read = %+v, want count 0, day %s and nested a", read, day)
	}
	if read.None.IsPresent() || read.Left.IsPresent() {
		t.Errorf("none = %v, left = %v; want neither", read.None, read.Left)
	}

	var got bytes.Buffer
	encoder := bson.NewEncoder(bson.NewDocumentWriter(&got))
	encoder.SetRegistry(utils.OptionRegistry())
	if err := encoder.Encode(read); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		t.Errorf("stored %s, want %s", bson.Raw(got.Bytes()), bson.Raw(want))
	}
}
