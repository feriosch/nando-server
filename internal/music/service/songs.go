package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
	"github.com/feriosch/nando-server/internal/music/utils"
	"github.com/samber/mo"
)

// SongsService makes every change to a Song, and tells spotify of each, to keep the playlists matching.
type SongsService struct {
	songs   model.SongsRepository
	hunts   *HuntsService
	core    coremodel.CoreService
	spotify *SpotifyService
}

func NewSongs(songs model.SongsRepository, hunts *HuntsService, core coremodel.CoreService, spotify *SpotifyService) *SongsService {
	return &SongsService{songs: songs, hunts: hunts, core: core, spotify: spotify}
}

func (s *SongsService) Tools() []coremodel.Tool {
	id := `{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`
	return []coremodel.Tool{{
		Name: "music_add_song",
		Description: "Adds a Song, with your Song Notes about it: never its lyrics. progress is suggested (the default), " +
			"for a Song you suggest, or learning, for one the Owner asked for themselves. A Suggested Song in en or ja " +
			"must be on DAM or JOYSOUND. A Song Nando has already, matched by title and artist whatever their case, width " +
			"or punctuation, is refused with its id and Progress. huntId, the Song Hunt you suggest it in, from " +
			"music_start_hunt: the Song joins that Hunt. Answers the Song.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` + songFieldsSchema + `,` +
			`"progress":{"type":"string","enum":["suggested","learning"]},` +
			`"huntId":{"type":"string","description":"The unfinished Song Hunt that suggests the Song; only with progress suggested."}},` +
			`"required":["title","artist","language","kind","crowd","notes"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.addSongTool(ctx, arguments).Get()
		},
	}, {
		Name:        "music_get_song",
		Description: "The Song with id, with its Song Notes.",
		InputSchema: json.RawMessage(id),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			song := s.find(ctx, arguments)
			if song.IsError() {
				return nil, song.Error()
			}
			return toSongJSON(song.MustGet(), true), nil
		},
	}, {
		Name: "music_update_song",
		Description: "Changes the fields given of the Song with id: within karaoke and links only those given, a link set " +
			"to \"\" taken out; notes are replaced whole. progress changes only when the Owner asks for it in the chat: " +
			"moving to skipped takes skip.reason, and moving away from skipped clears skip. skip.note keeps what the Owner " +
			"said about an other Skip. Answers the Song.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},` + songFieldsSchema + `,` +
			`"progress":` + progressSchema + `,` +
			`"skip":{"type":"object","properties":{` +
			`"reason":{"type":"string","enum":["not_my_vibe","too_hard","nobody_sings","other"]},` +
			`"note":{"type":"string","description":"What the Owner said put them off; \"\" takes it out."}}}},` +
			`"required":["id"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.updateSongTool(ctx, arguments).Get()
		},
	}, {
		Name: "music_list_songs",
		Description: "Summaries of the Songs, without their Song Notes, newest Progress first, as {songs: [...]}: " +
			"all of them, or those at any of progress, in language, for crowd, of kind, and with query in the title, " +
			"its reading or the artist. At most limit, 50 by default.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` +
			`"progress":{"type":"array","items":` + progressSchema + `},` +
			`"language":` + languageSchema + `,"crowd":` + crowdSchema + `,"kind":` + kindSchema + `,` +
			`"query":{"type":"string"},"limit":{"type":"integer","description":"1 to 200; 50 by default."}}}`),
		ReadOnly: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.listSongsTool(ctx, arguments).Get()
		},
	}, {
		Name: "music_delete_song",
		Description: "Deletes the Song with id for good. Only to undo a mistake, such as the wrong song, and only on the " +
			"Owner's yes in a later message: a Song they don't want is skipped instead.",
		InputSchema: json.RawMessage(id),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			song := s.find(ctx, arguments)
			if song.IsError() {
				return nil, song.Error()
			}
			if deleted := s.delete(ctx, song.MustGet()); deleted.IsError() {
				return nil, deleted.Error()
			}
			return map[string]string{"deleted": song.MustGet().ID}, nil
		},
	}}
}

// songFieldsSchema is the properties music_add_song and music_update_song share.
const songFieldsSchema = `"title":{"type":"string"},` +
	`"titleReading":{"type":"string","description":"The kana or romaji reading of a Japanese title."},` +
	`"artist":{"type":"string"},` +
	`"language":` + languageSchema + `,"kind":` + kindSchema + `,"crowd":` + crowdSchema + `,` +
	`"karaoke":{"type":"object","description":"Whether the Song is on DAM and on JOYSOUND; null if unchecked.",` +
	`"properties":{"dam":{"type":["boolean","null"]},"joysound":{"type":["boolean","null"]}}},` +
	`"links":{"type":"object","properties":{` +
	`"spotifyTrackId":{"type":"string","description":"The track's 22-character ID, spotify:track: URI or open.spotify.com/track/ URL; Nando keeps the ID."},` +
	`"youtubeUrl":{"type":"string","description":"An https URL on youtube.com or youtu.be."},` +
	`"geniusUrl":{"type":"string","description":"An https URL on genius.com."}}},` +
	`"notes":{"type":"object","description":"Your Song Notes, in English and your own words: never the lyrics.",` +
	`"properties":{"gist":{"type":"string","description":"What the Song is about, and why everyone knows it; at most 1500 characters."},` +
	`"chorus":{"type":"array","minItems":1,"maxItems":12,"items":` + quoteSchema + `,` +
	`"description":"What each chorus line means, 1 to 12 of them."},` +
	`"verse":` + quoteSchema + `,` +
	`"japanese":{"type":"string","description":"Only for a ja Song: the chorus's readings and grammar; at most 1500 characters."}},` +
	`"required":["gist","chorus"]}`

const quoteSchema = `{"type":"object","properties":{` +
	`"quote":{"type":"string","description":"A few words pointing to the line, at most 40 characters: never the line in full when it is longer."},` +
	`"meaning":{"type":"string"}},"required":["quote","meaning"]}`

var (
	languages  = []model.Language{model.English, model.Japanese, model.Spanish}
	kinds      = []model.Kind{model.Classic, model.Trending}
	crowds     = []model.Crowd{model.JapaneseCrowd, model.InternationalCrowd, model.Both}
	progresses = []model.Progress{model.Suggested, model.Learning, model.Chorus, model.Full, model.Skipped}
)

const (
	languageSchema = `{"type":"string","enum":["en","ja","es"]}`
	kindSchema     = `{"type":"string","enum":["classic","trending"]}`
	crowdSchema    = `{"type":"string","enum":["japanese","international","both"]}`
	progressSchema = `{"type":"string","enum":["suggested","learning","chorus","full","skipped"]}`
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
)

func (s *SongsService) listSongsTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args struct {
		Progress []model.Progress `json:"progress"`
		Language model.Language   `json:"language"`
		Crowd    model.Crowd      `json:"crowd"`
		Kind     model.Kind       `json:"kind"`
		Query    string           `json:"query"`
		Limit    mo.Option[int]   `json:"limit"`
	}
	if err := decode(arguments, &args, "music_list_songs"); err != nil {
		return mo.Err[any](err)
	}
	filter := model.SongFilter{Progress: args.Progress, Language: args.Language, Crowd: args.Crowd, Kind: args.Kind,
		Query: strings.TrimSpace(args.Query), Limit: defaultListLimit}
	for _, p := range args.Progress {
		if !slices.Contains(progresses, p) {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("progress %q isn't suggested, learning, chorus, full or skipped", p)})
		}
	}
	switch {
	case args.Language != "" && !slices.Contains(languages, args.Language):
		return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("language must be en, ja or es, not %q", args.Language)})
	case args.Crowd != "" && !slices.Contains(crowds, args.Crowd):
		return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("crowd must be japanese, international or both, not %q", args.Crowd)})
	case args.Kind != "" && !slices.Contains(kinds, args.Kind):
		return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("kind must be classic or trending, not %q", args.Kind)})
	}
	if l, ok := args.Limit.Get(); ok {
		if l < 1 || l > maxListLimit {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("limit must be 1 to %d", maxListLimit)})
		}
		filter.Limit = l
	}
	list := s.songs.List(ctx, filter)
	if list.IsError() {
		return mo.Err[any](list.Error())
	}
	songs := []model.SongJSON{}
	for _, song := range list.MustGet() {
		songs = append(songs, toSongJSON(song, false))
	}
	return mo.Ok[any](map[string]any{"songs": songs})
}

// now is truncated as MongoDB keeps it, so an answer reads as a later get does.
func (s *SongsService) now() time.Time {
	return s.core.Now().UTC().Truncate(time.Millisecond)
}

// find is the Song whose id the arguments give.
func (s *SongsService) find(ctx context.Context, arguments json.RawMessage) mo.Result[model.Song] {
	var args struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil || args.ID == "" {
		return mo.Err[model.Song](utils.Refusal{Message: "give the Song's id"})
	}
	song := s.songs.Find(ctx, args.ID)
	if errors.Is(song.Error(), coreutils.ErrNotFound) {
		return mo.Err[model.Song](utils.Refusal{Message: "there is no Song " + args.ID})
	}
	return song
}

// decode reads a Tool's arguments into v, refusing any field v hasn't.
func decode(arguments json.RawMessage, v any, tool string) error {
	decoder := json.NewDecoder(bytes.NewReader(arguments))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(v); err != nil {
		if field, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
			return utils.Refusal{Message: fmt.Sprintf("%s isn't a field %s takes", field, tool)}
		}
		return utils.Refusal{Message: tool + "'s arguments don't fit its schema: " + err.Error()}
	}
	return nil
}

// addSongArgs and updateSongArgs shadow the nested objects with pointers: a mo.Option decodes its value without
// decode's refusal of unknown fields.
type addSongArgs struct {
	model.AddSongJSON
	Links *model.LinksJSON `json:"links"`
	Notes *model.NotesJSON `json:"notes"`
}

type updateSongArgs struct {
	model.UpdateSongJSON
	Links *model.LinksJSON      `json:"links"`
	Notes *model.NotesJSON      `json:"notes"`
	Skip  *model.SkipChangeJSON `json:"skip"`
}

func (s *SongsService) addSongTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args addSongArgs
	if err := decode(arguments, &args, "music_add_song"); err != nil {
		return mo.Err[any](err)
	}
	song := model.Song{
		Title: args.Title, Artist: args.Artist, Language: args.Language, Kind: args.Kind, Crowd: args.Crowd,
		Karaoke: args.Karaoke, Progress: model.Suggested, Source: model.FromHunt,
	}
	if p, ok := args.Progress.Get(); ok {
		switch p {
		case model.Suggested:
		case model.Learning:
			song.Progress, song.Source = model.Learning, model.FromOwner
		default:
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("progress: a Song is added as suggested or learning, not %q", p)})
		}
	}
	if l := args.Links; l != nil {
		links, err := changedLinks(model.Links{}, *l)
		if err != nil {
			return mo.Err[any](err)
		}
		song.Links = links
	}
	if args.Notes != nil {
		song.Notes = fromNotesJSON(*args.Notes)
	}
	song.Title, song.Artist = strings.TrimSpace(song.Title), strings.TrimSpace(song.Artist)
	song.TitleReading = strings.TrimSpace(args.TitleReading.OrEmpty())
	if huntID, ok := args.HuntID.Get(); ok {
		if song.Progress != model.Suggested {
			return mo.Err[any](utils.Refusal{Message: "huntId is only for a Song suggested in a Song Hunt, whose progress is suggested"})
		}
		if hunt := s.hunts.openHunt(ctx, huntID); hunt.IsError() {
			return mo.Err[any](hunt.Error())
		}
		song.HuntID = args.HuntID
	}
	added := s.add(ctx, song)
	if added.IsError() {
		return mo.Err[any](added.Error())
	}
	song = added.MustGet()
	if huntID, ok := song.HuntID.Get(); ok {
		// The Song is saved already, so failing to list it in its Hunt is only logged: an error would have the run add
		// it again, and be refused as a duplicate. A Hunt that finished meanwhile keeps its Songs as they were.
		if listed := s.hunts.hunts.AddSong(ctx, huntID, song.ID); listed.IsError() && !errors.Is(listed.Error(), coreutils.ErrNotFound) {
			log.Printf("music: list Song %s in Song Hunt %s: %v", song.ID, huntID, listed.Error())
		}
	}
	return mo.Ok[any](toSongJSON(song, true))
}

func (s *SongsService) add(ctx context.Context, song model.Song) mo.Result[model.Song] {
	if err := validate(song); err != nil {
		return mo.Err[model.Song](err)
	}
	song.Key = songKey(song.Title, song.Artist)
	now := s.now()
	song.AddedAt, song.ProgressAt = now, now
	if song.Progress != model.Suggested {
		song.DecidedAt = mo.Some(now)
	}
	id := s.songs.Insert(ctx, song)
	if errors.Is(id.Error(), model.ErrSongExists) {
		return mo.Err[model.Song](s.exists(ctx, song.Key))
	}
	if id.IsError() {
		return mo.Err[model.Song](id.Error())
	}
	song.ID = id.MustGet()
	s.spotify.SongChanged(ctx, mo.None[model.Song](), mo.Some(song))
	return mo.Ok(song)
}

func (s *SongsService) updateSongTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args updateSongArgs
	if err := decode(arguments, &args, "music_update_song"); err != nil {
		return mo.Err[any](err)
	}
	found := s.find(ctx, arguments)
	if found.IsError() {
		return mo.Err[any](found.Error())
	}
	song := found.MustGet()
	before := song
	if title, ok := args.Title.Get(); ok {
		song.Title = strings.TrimSpace(title)
	}
	if reading, ok := args.TitleReading.Get(); ok {
		song.TitleReading = strings.TrimSpace(reading)
	}
	if artist, ok := args.Artist.Get(); ok {
		song.Artist = strings.TrimSpace(artist)
	}
	song.Language = args.Language.OrElse(song.Language)
	song.Kind = args.Kind.OrElse(song.Kind)
	song.Crowd = args.Crowd.OrElse(song.Crowd)
	for system, on := range args.Karaoke {
		switch system {
		case "dam":
			song.Karaoke.DAM = on
		case "joysound":
			song.Karaoke.Joysound = on
		default:
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("karaoke.%s isn't a karaoke system: send dam or joysound", system)})
		}
	}
	if l := args.Links; l != nil {
		links, err := changedLinks(song.Links, *l)
		if err != nil {
			return mo.Err[any](err)
		}
		song.Links = links
	}
	if args.Notes != nil {
		song.Notes = fromNotesJSON(*args.Notes)
	}
	was := song.Progress
	if to, ok := args.Progress.Get(); ok {
		if !slices.Contains(progresses, to) {
			return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("progress must be suggested, learning, chorus, full or skipped, not %q", to)})
		}
		reason := mo.None[model.SkipReason]()
		if args.Skip != nil {
			reason = args.Skip.Reason
		}
		if to == model.Skipped && was != model.Skipped && reason.IsAbsent() {
			// The Music Assistant skips a Song only for a reason the Owner gave.
			return mo.Err[any](skipReasonRefusal)
		}
		if err := moveProgress(&song, to, reason, s.now()); err != nil {
			return mo.Err[any](err)
		}
	}
	if j := args.Skip; j != nil {
		if song.Progress != model.Skipped {
			return mo.Err[any](utils.Refusal{Message: "skip is only for a Song that is skipped, or moving to skipped"})
		}
		skip := song.Skip.OrEmpty()
		if reason, ok := j.Reason.Get(); ok {
			if !slices.Contains(skipReasons, reason) {
				return mo.Err[any](utils.Refusal{Message: fmt.Sprintf("skip.reason must be not_my_vibe, too_hard, nobody_sings or other, not %q", reason)})
			}
			skip.Reason = j.Reason
		}
		if note, ok := j.Note.Get(); ok {
			skip.Note = strings.TrimSpace(note)
		}
		song.Skip = mo.Some(skip)
	}
	saved := s.save(ctx, before, song)
	if saved.IsError() {
		return mo.Err[any](saved.Error())
	}
	return mo.Ok[any](toSongJSON(saved.MustGet(), true))
}

var skipReasons = []model.SkipReason{model.NotMyVibe, model.TooHard, model.NobodySings, model.OtherReason}

var skipReasonRefusal = utils.Refusal{Message: "moving to skipped takes a skip.reason: not_my_vibe, too_hard, nobody_sings or other"}

// moveProgress follows the rules the Tools and the Owner's taps share (info.md).
func moveProgress(song *model.Song, to model.Progress, reason mo.Option[model.SkipReason], now time.Time) error {
	if to == song.Progress {
		return nil
	}
	song.Skip = mo.None[model.Skip]()
	if to == model.Skipped {
		if r, ok := reason.Get(); ok && !slices.Contains(skipReasons, r) {
			return skipReasonRefusal
		}
		song.Skip = mo.Some(model.Skip{Reason: reason})
	}
	song.Progress, song.ProgressAt = to, now
	if to != model.Suggested && song.DecidedAt.IsAbsent() {
		song.DecidedAt = mo.Some(now)
	}
	return nil
}

// save saves song, changed from before, only while it is still at before's Progress, so a Tool and the Owner's tap
// at the same moment can't undo each other.
func (s *SongsService) save(ctx context.Context, before, song model.Song) mo.Result[model.Song] {
	if err := validate(song); err != nil {
		return mo.Err[model.Song](err)
	}
	song.Key = songKey(song.Title, song.Artist)
	err := s.songs.Replace(ctx, song, before.Progress).Error()
	switch {
	case err == nil:
		s.spotify.SongChanged(ctx, mo.Some(before), mo.Some(song))
		return mo.Ok(song)
	case errors.Is(err, model.ErrSongExists):
		return mo.Err[model.Song](s.exists(ctx, song.Key))
	case errors.Is(err, coreutils.ErrNotFound):
		return mo.Err[model.Song](utils.Refusal{Message: "there is no Song " + song.ID})
	case errors.Is(err, model.ErrSongChanged):
		return mo.Err[model.Song](utils.Refusal{Message: "the Song's Progress changed meanwhile: get it again, and change it from there"})
	}
	return mo.Err[model.Song](err)
}

// tap moves song, read at one of from, to the Progress to, as the Owner tapped in the web app. It saves only the
// Progress and what moves with it, so a Tool's change meanwhile is kept.
func (s *SongsService) tap(ctx context.Context, song model.Song, from []model.Progress, to model.Progress, reason mo.Option[model.SkipReason]) mo.Result[model.Song] {
	if !slices.Contains(from, song.Progress) {
		return mo.Err[model.Song](utils.Refusal{Message: fmt.Sprintf("the Song is %s", song.Progress)})
	}
	before, was := song, song.Progress
	if err := moveProgress(&song, to, reason, s.now()); err != nil {
		return mo.Err[model.Song](err)
	}
	saved := s.songs.MoveProgress(ctx, song, was)
	if errors.Is(saved.Error(), model.ErrSongChanged) {
		return mo.Err[model.Song](utils.Refusal{Message: "the Song's Progress changed meanwhile"})
	}
	if saved.IsOk() {
		s.spotify.SongChanged(ctx, mo.Some(before), mo.Some(saved.MustGet()))
	}
	return saved
}

func (s *SongsService) delete(ctx context.Context, song model.Song) mo.Result[bool] {
	deleted := s.songs.Delete(ctx, song.ID)
	if deleted.IsOk() {
		s.spotify.SongChanged(ctx, mo.Some(song), mo.None[model.Song]())
	}
	return deleted
}

// exists is the Refusal of a Song with key, which another Song has.
func (s *SongsService) exists(ctx context.Context, key string) error {
	other := s.songs.FindKey(ctx, key)
	if errors.Is(other.Error(), coreutils.ErrNotFound) {
		// The other Song changed or went between the write and this read.
		return utils.Refusal{Message: "Nando has a Song with this title and artist already: list the Songs to find it"}
	}
	if other.IsError() {
		return other.Error()
	}
	o := other.MustGet()
	return utils.Refusal{Message: fmt.Sprintf("Nando has this Song already: %s by %s, id %s, at %s",
		o.Title, o.Artist, o.ID, o.Progress)}
}

// songKey tells Songs apart (info.md).
func songKey(title, artist string) string {
	return keyPart(title) + "/" + keyPart(artist)
}

func keyPart(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPunct(r) || unicode.IsSymbol(r) || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, strings.ToLower(norm.NFKC.String(s)))
}

// orNull is nil for "", as Tool answers keep texts as pointers.
func orNull(s string) *string {
	return mo.EmptyableToOption(s).ToPointer()
}

// fromNotesJSON trims the notes' texts.
func fromNotesJSON(j model.NotesJSON) model.Notes {
	notes := model.Notes{Gist: strings.TrimSpace(j.Gist), Chorus: []model.Quote{}, Japanese: strings.TrimSpace(mo.PointerToOption(j.Japanese).OrEmpty())}
	for _, q := range j.Chorus {
		notes.Chorus = append(notes.Chorus, fromQuoteJSON(q))
	}
	if j.Verse != nil {
		notes.Verse = mo.Some(fromQuoteJSON(*j.Verse))
	}
	return notes
}

func fromQuoteJSON(q model.QuoteJSON) model.Quote {
	return model.Quote{Quote: strings.TrimSpace(q.Quote), Meaning: strings.TrimSpace(q.Meaning)}
}

func toSongJSON(song model.Song, withNotes bool) model.SongJSON {
	j := model.SongJSON{
		ID: song.ID, Title: song.Title, TitleReading: orNull(song.TitleReading), Artist: song.Artist,
		Language: song.Language, Kind: song.Kind, Crowd: song.Crowd, Karaoke: song.Karaoke,
		Links: model.LinksJSON{
			SpotifyTrackID: orNull(song.Links.SpotifyTrackID),
			YouTubeURL:     orNull(song.Links.YouTubeURL),
			GeniusURL:      orNull(song.Links.GeniusURL),
		},
		Progress: song.Progress, Source: song.Source, HuntID: song.HuntID,
		AddedAt: song.AddedAt, ProgressAt: song.ProgressAt, DecidedAt: song.DecidedAt,
	}
	if skip, ok := song.Skip.Get(); ok {
		j.Skip = &model.SkipJSON{Reason: skip.Reason, Note: skip.Note, AskedAt: skip.AskedAt}
	}
	if withNotes {
		n := song.Notes
		notes := model.NotesJSON{Gist: n.Gist, Chorus: []model.QuoteJSON{}, Japanese: orNull(n.Japanese)}
		for _, q := range n.Chorus {
			notes.Chorus = append(notes.Chorus, model.QuoteJSON(q))
		}
		if verse, ok := n.Verse.Get(); ok {
			notes.Verse = &model.QuoteJSON{Quote: verse.Quote, Meaning: verse.Meaning}
		}
		j.Notes = &notes
	}
	return j
}

// changedLinks is links with the ones j gives, "" taking one out.
func changedLinks(links model.Links, j model.LinksJSON) (model.Links, error) {
	if j.SpotifyTrackID != nil {
		id, ok := spotifyTrackID(strings.TrimSpace(*j.SpotifyTrackID))
		if !ok {
			return links, utils.Refusal{Message: fmt.Sprintf("links.spotifyTrackId %q isn't a Spotify track: send its 22-character ID, "+
				"a spotify:track: URI or an open.spotify.com/track/ URL", *j.SpotifyTrackID)}
		}
		links.SpotifyTrackID = id
	}
	if j.YouTubeURL != nil {
		u := strings.TrimSpace(*j.YouTubeURL)
		if !isOn(u, "youtube.com", "youtu.be") {
			return links, utils.Refusal{Message: fmt.Sprintf("links.youtubeUrl %q must be an https URL on youtube.com or youtu.be", u)}
		}
		links.YouTubeURL = u
	}
	if j.GeniusURL != nil {
		u := strings.TrimSpace(*j.GeniusURL)
		if !isOn(u, "genius.com") {
			return links, utils.Refusal{Message: fmt.Sprintf("links.geniusUrl %q must be an https URL on genius.com", u)}
		}
		links.GeniusURL = u
	}
	return links, nil
}

// isOn is whether s is "", or an https URL on one of sites or their subdomains.
func isOn(s string, sites ...string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, site := range sites {
		if host == site || strings.HasSuffix(host, "."+site) {
			return true
		}
	}
	return false
}

// validate refuses a Song that breaks a rule of Songs, saying which.
func validate(song model.Song) error {
	switch {
	case song.Title == "":
		return utils.Refusal{Message: "give the Song's title"}
	case song.Artist == "":
		return utils.Refusal{Message: "give the Song's artist"}
	case !slices.Contains(languages, song.Language):
		return utils.Refusal{Message: fmt.Sprintf("language must be en, ja or es, not %q", song.Language)}
	case !slices.Contains(kinds, song.Kind):
		return utils.Refusal{Message: fmt.Sprintf("kind must be classic or trending, not %q", song.Kind)}
	case !slices.Contains(crowds, song.Crowd):
		return utils.Refusal{Message: fmt.Sprintf("crowd must be japanese, international or both, not %q", song.Crowd)}
	case song.Source == model.FromHunt && song.Progress == model.Suggested && song.Language != model.Spanish &&
		!song.Karaoke.DAM.OrEmpty() && !song.Karaoke.Joysound.OrEmpty():
		// Karaoke Availability: the Owner can sing a suggestion in Japan.
		return utils.Refusal{Message: "a Suggested Song in English or Japanese must be on DAM or JOYSOUND: " +
			"set karaoke.dam or karaoke.joysound to true once you checked, or suggest another Song"}
	}
	return validateNotes(song.Notes, song.Language)
}

// The limits of Song Notes (ADR 0022).
const (
	maxNoteText    = 1500 // the gist's and the Japanese notes' characters
	maxQuote       = 40   // a pointer to a line, never a line in full when it is longer
	maxChorusLines = 12
)

func validateNotes(notes model.Notes, language model.Language) error {
	if notes.Gist == "" {
		return utils.Refusal{Message: "give the Song's notes, with notes.gist: what the Song is about, and why everyone knows it"}
	}
	if n := utf8.RuneCountInString(notes.Gist); n > maxNoteText {
		return utils.Refusal{Message: fmt.Sprintf("notes.gist has %d characters: it holds at most %d", n, maxNoteText)}
	}
	if n := len(notes.Chorus); n < 1 || n > maxChorusLines {
		return utils.Refusal{Message: fmt.Sprintf("notes.chorus has %d lines: it explains 1 to %d", n, maxChorusLines)}
	}
	quotes := slices.Clone(notes.Chorus)
	if verse, ok := notes.Verse.Get(); ok {
		quotes = append(quotes, verse)
	}
	for _, q := range quotes {
		if q.Quote == "" || q.Meaning == "" {
			return utils.Refusal{Message: "each of notes.chorus, and notes.verse, needs its quote and its meaning"}
		}
		if n := utf8.RuneCountInString(q.Quote); n > maxQuote {
			return utils.Refusal{Message: fmt.Sprintf("%q has %d characters, but Song Notes quote at most %d characters: "+
				"point to the line with a few of its words, never the line in full", q.Quote, n, maxQuote)}
		}
	}
	if notes.Japanese != "" {
		if language != model.Japanese {
			return utils.Refusal{Message: "notes.japanese is only for a Japanese Song, whose language is ja"}
		}
		if n := utf8.RuneCountInString(notes.Japanese); n > maxNoteText {
			return utils.Refusal{Message: fmt.Sprintf("notes.japanese has %d characters: it holds at most %d", n, maxNoteText)}
		}
	}
	return nil
}

var bareTrackID = regexp.MustCompile(`^[0-9A-Za-z]{22}$`)

// spotifyTrackID is the bare ID of a Spotify track's ID, spotify:track: URI or open.spotify.com/track/ URL, and
// whether s is one; "" is no track.
func spotifyTrackID(s string) (string, bool) {
	if s == "" {
		return "", true
	}
	if id, ok := strings.CutPrefix(s, "spotify:track:"); ok {
		s = id
	} else if strings.Contains(s, "/") {
		if !strings.Contains(s, "://") {
			// A link copied without its scheme: open.spotify.com/track/ID.
			s = "https://" + s
		}
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || !strings.EqualFold(u.Hostname(), "open.spotify.com") {
			return "", false
		}
		// A shared link may name its locale first: /intl-ja/track/ID.
		path := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(path) > 0 && strings.HasPrefix(path[0], "intl-") {
			path = path[1:]
		}
		if len(path) != 2 || path[0] != "track" {
			return "", false
		}
		s = path[1]
	}
	return s, bareTrackID.MatchString(s)
}
