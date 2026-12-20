package tests

import (
	"context"
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
	"github.com/feriosch/nando-server/internal/music/repository"
	"github.com/feriosch/nando-server/internal/testmongo"
)

// A Tool's change and the Owner's tap at the same moment both read a Song,
// then save it: the second save must not undo the first's move.
func TestASongChangedFromAStaleProgressIsNotSaved(t *testing.T) {
	ctx := context.Background()
	client, err := mongo.Connect(options.Client().ApplyURI(testmongo.URI(t)))
	if err != nil {
		t.Fatalf("connect MongoDB: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	songs, err := repository.NewSongs(ctx, coreutils.WithOptions(client.Database("music"))).Get()
	if err != nil {
		t.Fatalf("NewSongs: %v", err)
	}
	song := model.Song{Key: "paperlanterns/theimaginarytides", Title: "Paper Lanterns", Artist: "The Imaginary Tides", Progress: model.Suggested}
	if song.ID, err = songs.Insert(ctx, song).Get(); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	tapped, toolChanged := song, song
	tapped.Progress = model.Learning
	toolChanged.Title = "Paper Lanterns (Live)"

	if err := songs.Replace(ctx, tapped, model.Suggested).Error(); err != nil {
		t.Fatalf("Replace from suggested: %v", err)
	}
	if err := songs.Replace(ctx, toolChanged, model.Suggested).Error(); !errors.Is(err, model.ErrSongChanged) {
		t.Errorf("Replace from suggested again = %v; want ErrSongChanged", err)
	}
	if saved, err := songs.Find(ctx, song.ID).Get(); err != nil || saved.Progress != model.Learning || saved.Title != "Paper Lanterns" {
		t.Errorf("Find = %+v, %v; want the tapped Song, at learning", saved, err)
	}
	gone := song
	gone.ID = "6650c0ffee0000000000abcd"
	if err := songs.Replace(ctx, gone, model.Suggested).Error(); !errors.Is(err, coreutils.ErrNotFound) {
		t.Errorf("Replace of no Song = %v; want ErrNotFound", err)
	}
}

// The Owner's tap moves a Song read before a Tool changed its other fields:
// the tap must keep the Tool's change, and save only the Progress.
func TestATapKeepsAToolsChangeToTheSongsOtherFields(t *testing.T) {
	ctx := context.Background()
	client, err := mongo.Connect(options.Client().ApplyURI(testmongo.URI(t)))
	if err != nil {
		t.Fatalf("connect MongoDB: %v", err)
	}
	t.Cleanup(func() { _ = client.Disconnect(context.Background()) })
	songs, err := repository.NewSongs(ctx, coreutils.WithOptions(client.Database("music"))).Get()
	if err != nil {
		t.Fatalf("NewSongs: %v", err)
	}
	song := model.Song{Key: "paperlanterns/theimaginarytides", Title: "Paper Lanterns", Artist: "The Imaginary Tides", Progress: model.Learning}
	if song.ID, err = songs.Insert(ctx, song).Get(); err != nil {
		t.Fatalf("Insert: %v", err)
	}
	tapped, toolChanged := song, song
	tapped.Progress = model.Chorus
	toolChanged.Notes.Gist = "A new gist"

	if err := songs.Replace(ctx, toolChanged, model.Learning).Error(); err != nil {
		t.Fatalf("Replace from learning: %v", err)
	}
	saved, err := songs.MoveProgress(ctx, tapped, model.Learning).Get()
	if err != nil || saved.Progress != model.Chorus || saved.Notes.Gist != "A new gist" {
		t.Errorf("MoveProgress = %+v, %v; want the Song at chorus with the Tool's gist", saved, err)
	}
	if err := songs.MoveProgress(ctx, tapped, model.Learning).Error(); !errors.Is(err, model.ErrSongChanged) {
		t.Errorf("MoveProgress from learning again = %v; want ErrSongChanged", err)
	}
	gone := song
	gone.ID = "6650c0ffee0000000000abcd"
	if err := songs.MoveProgress(ctx, gone, model.Learning).Error(); !errors.Is(err, coreutils.ErrNotFound) {
		t.Errorf("MoveProgress of no Song = %v; want ErrNotFound", err)
	}
}
