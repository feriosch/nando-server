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
)

// SongsService handles the Songs. Every change to a Song goes through it.
type SongsService struct {
	songs model.SongsRepository
	// hunts are the Song Hunts a Song suggested in one joins.
	hunts *HuntsService
	core  coremodel.CoreService
	// spotify is told of every Song change, to keep the playlists matching.
	spotify *SpotifyService
}

// NewSongs returns the SongsService.
func NewSongs(songs model.SongsRepository, hunts *HuntsService, core coremodel.CoreService, spotify *SpotifyService) *SongsService {
	return &SongsService{songs: songs, hunts: hunts, core: core, spotify: spotify}
}

// Tools are what the SongsService offers Connectors: adding, reading,
// changing and deleting Songs.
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
		Handle: s.addSongTool,
	}, {
		Name:        "music_get_song",
		Description: "The Song with id, with its Song Notes.",
		InputSchema: json.RawMessage(id),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			song, err := s.find(ctx, arguments)
			return toSongJSON(song, true), err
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
		Handle: s.updateSongTool,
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
		Handle:   s.listSongsTool,
	}, {
		Name: "music_delete_song",
		Description: "Deletes the Song with id for good. Only to undo a mistake, such as the wrong song, and only on the " +
			"Owner's yes in a later message: a Song they don't want is skipped instead.",
		InputSchema: json.RawMessage(id),
		Destructive: true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			song, err := s.find(ctx, arguments)
			if err != nil {
				return nil, err
			}
			if err := s.delete(ctx, song); err != nil {
				return nil, err
			}
			return map[string]string{"deleted": song.ID}, nil
		},
	}}
}

// songFieldsSchema is the JSON Schema of the fields music_add_song and
// music_update_song share, as properties.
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

// quoteSchema is the JSON Schema of a quote in Song Notes.
const quoteSchema = `{"type":"object","properties":{` +
	`"quote":{"type":"string","description":"A few words pointing to the line, at most 40 characters: never the line in full when it is longer."},` +
	`"meaning":{"type":"string"}},"required":["quote","meaning"]}`

// The values of a Song's fields, and their JSON Schemas.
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

// How many Songs music_list_songs answers.
const (
	defaultListLimit = 50
	maxListLimit     = 200
)

// listSongsTool answers the Songs music_list_songs asks for.
func (s *SongsService) listSongsTool(ctx context.Context, arguments json.RawMessage) (any, error) {
	var args struct {
		Progress []model.Progress `json:"progress"`
		Language model.Language   `json:"language"`
		Crowd    model.Crowd      `json:"crowd"`
		Kind     model.Kind       `json:"kind"`
		Query    string           `json:"query"`
		Limit    *int             `json:"limit"`
	}
	if err := decode(arguments, &args, "music_list_songs"); err != nil {
		return nil, err
	}
	filter := model.SongFilter{Progress: args.Progress, Language: args.Language, Crowd: args.Crowd, Kind: args.Kind,
		Query: strings.TrimSpace(args.Query), Limit: defaultListLimit}
	for _, p := range args.Progress {
		if !slices.Contains(progresses, p) {
			return nil, utils.Refusal{Message: fmt.Sprintf("progress %q isn't suggested, learning, chorus, full or skipped", p)}
		}
	}
	switch {
	case args.Language != "" && !slices.Contains(languages, args.Language):
		return nil, utils.Refusal{Message: fmt.Sprintf("language must be en, ja or es, not %q", args.Language)}
	case args.Crowd != "" && !slices.Contains(crowds, args.Crowd):
		return nil, utils.Refusal{Message: fmt.Sprintf("crowd must be japanese, international or both, not %q", args.Crowd)}
	case args.Kind != "" && !slices.Contains(kinds, args.Kind):
		return nil, utils.Refusal{Message: fmt.Sprintf("kind must be classic or trending, not %q", args.Kind)}
	}
	if l := args.Limit; l != nil {
		if *l < 1 || *l > maxListLimit {
			return nil, utils.Refusal{Message: fmt.Sprintf("limit must be 1 to %d", maxListLimit)}
		}
		filter.Limit = *l
	}
	list, err := s.songs.List(ctx, filter)
	if err != nil {
		return nil, err
	}
	songs := []model.SongJSON{}
	for _, song := range list {
		songs = append(songs, toSongJSON(song, false))
	}
	return map[string]any{"songs": songs}, nil
}

// now is Nando's time, as MongoDB keeps it, so an answer reads as a later
// get does.
func (s *SongsService) now() time.Time {
	return s.core.Now().UTC().Truncate(time.Millisecond)
}

// find is the Song whose id the arguments give.
func (s *SongsService) find(ctx context.Context, arguments json.RawMessage) (model.Song, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(arguments, &args); err != nil || args.ID == "" {
		return model.Song{}, utils.Refusal{Message: "give the Song's id"}
	}
	song, err := s.songs.Find(ctx, args.ID)
	if errors.Is(err, coreutils.ErrNotFound) {
		return song, utils.Refusal{Message: "there is no Song " + args.ID}
	}
	return song, err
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

// addSongTool adds a Song from what music_add_song is sent.
func (s *SongsService) addSongTool(ctx context.Context, arguments json.RawMessage) (any, error) {
	var args model.AddSongJSON
	if err := decode(arguments, &args, "music_add_song"); err != nil {
		return nil, err
	}
	song := model.Song{
		Title: args.Title, Artist: args.Artist, Language: args.Language, Kind: args.Kind, Crowd: args.Crowd,
		Karaoke: args.Karaoke, Progress: model.Suggested, Source: model.FromHunt,
	}
	if p := args.Progress; p != nil {
		switch *p {
		case model.Suggested:
		case model.Learning:
			// A Song the Owner asked for themselves.
			song.Progress, song.Source = model.Learning, model.FromOwner
		default:
			return nil, utils.Refusal{Message: fmt.Sprintf("progress: a Song is added as suggested or learning, not %q", *p)}
		}
	}
	if args.TitleReading != nil {
		song.TitleReading = *args.TitleReading
	}
	if l := args.Links; l != nil {
		links, err := changedLinks(model.Links{}, *l)
		if err != nil {
			return nil, err
		}
		song.Links = links
	}
	if args.Notes != nil {
		song.Notes = fromNotesJSON(*args.Notes)
	}
	song.Title, song.Artist = strings.TrimSpace(song.Title), strings.TrimSpace(song.Artist)
	song.TitleReading = strings.TrimSpace(song.TitleReading)
	if args.HuntID != nil {
		if song.Progress != model.Suggested {
			return nil, utils.Refusal{Message: "huntId is only for a Song suggested in a Song Hunt, whose progress is suggested"}
		}
		if _, err := s.hunts.openHunt(ctx, *args.HuntID); err != nil {
			return nil, err
		}
		song.HuntID = args.HuntID
	}
	song, err := s.add(ctx, song)
	if err != nil {
		return nil, err
	}
	if song.HuntID != nil {
		// A Hunt finished in the moment since openHunt keeps its Songs as
		// they were: the Song still names it. The Song is saved already, so
		// failing to list it in the Hunt is only logged: an error would have
		// the run add it again, and be refused as a duplicate.
		if err := s.hunts.hunts.AddSong(ctx, *song.HuntID, song.ID); err != nil && !errors.Is(err, coreutils.ErrNotFound) {
			log.Printf("music: list Song %s in Song Hunt %s: %v", song.ID, *song.HuntID, err)
		}
	}
	return toSongJSON(song, true), nil
}

// add adds song, Suggested from a Song Hunt or Learning from the Owner, and
// returns it as saved.
func (s *SongsService) add(ctx context.Context, song model.Song) (model.Song, error) {
	if err := validate(song); err != nil {
		return song, err
	}
	song.Key = songKey(song.Title, song.Artist)
	now := s.now()
	song.AddedAt, song.ProgressAt = now, now
	if song.Progress != model.Suggested {
		song.DecidedAt = &now
	}
	id, err := s.songs.Insert(ctx, song)
	if errors.Is(err, model.ErrSongExists) {
		return song, s.exists(ctx, song.Key)
	}
	if err != nil {
		return song, err
	}
	song.ID = id
	s.spotify.SongChanged(ctx, nil, &song)
	return song, nil
}

// updateSongTool changes the fields music_update_song is sent of a Song.
func (s *SongsService) updateSongTool(ctx context.Context, arguments json.RawMessage) (any, error) {
	var args model.UpdateSongJSON
	if err := decode(arguments, &args, "music_update_song"); err != nil {
		return nil, err
	}
	song, err := s.find(ctx, arguments)
	if err != nil {
		return nil, err
	}
	before := song
	if args.Title != nil {
		song.Title = strings.TrimSpace(*args.Title)
	}
	if args.TitleReading != nil {
		song.TitleReading = strings.TrimSpace(*args.TitleReading)
	}
	if args.Artist != nil {
		song.Artist = strings.TrimSpace(*args.Artist)
	}
	if args.Language != nil {
		song.Language = *args.Language
	}
	if args.Kind != nil {
		song.Kind = *args.Kind
	}
	if args.Crowd != nil {
		song.Crowd = *args.Crowd
	}
	for system, on := range args.Karaoke {
		switch system {
		case "dam":
			song.Karaoke.DAM = on
		case "joysound":
			song.Karaoke.Joysound = on
		default:
			return nil, utils.Refusal{Message: fmt.Sprintf("karaoke.%s isn't a karaoke system: send dam or joysound", system)}
		}
	}
	if args.Links != nil {
		if song.Links, err = changedLinks(song.Links, *args.Links); err != nil {
			return nil, err
		}
	}
	if args.Notes != nil {
		song.Notes = fromNotesJSON(*args.Notes)
	}
	was := song.Progress
	if to := args.Progress; to != nil {
		if !slices.Contains(progresses, *to) {
			return nil, utils.Refusal{Message: fmt.Sprintf("progress must be suggested, learning, chorus, full or skipped, not %q", *to)}
		}
		var reason *model.SkipReason
		if args.Skip != nil {
			reason = args.Skip.Reason
		}
		if *to == model.Skipped && was != model.Skipped && reason == nil {
			// The Music Assistant skips a Song only for a reason the Owner gave.
			return nil, skipReasonRefusal
		}
		if err := moveProgress(&song, *to, reason, s.now()); err != nil {
			return nil, err
		}
	}
	if j := args.Skip; j != nil {
		if song.Progress != model.Skipped {
			return nil, utils.Refusal{Message: "skip is only for a Song that is skipped, or moving to skipped"}
		}
		if song.Skip == nil {
			song.Skip = &model.Skip{}
		}
		if j.Reason != nil {
			if !slices.Contains(skipReasons, *j.Reason) {
				return nil, utils.Refusal{Message: fmt.Sprintf("skip.reason must be not_my_vibe, too_hard, nobody_sings or other, not %q", *j.Reason)}
			}
			song.Skip.Reason = j.Reason
		}
		if j.Note != nil {
			song.Skip.Note = strings.TrimSpace(*j.Note)
		}
	}
	song, err = s.save(ctx, before, song)
	return toSongJSON(song, true), err
}

// skipReasons are the Skip Reasons.
var skipReasons = []model.SkipReason{model.NotMyVibe, model.TooHard, model.NobodySings, model.OtherReason}

var skipReasonRefusal = utils.Refusal{Message: "moving to skipped takes a skip.reason: not_my_vibe, too_hard, nobody_sings or other"}

// moveProgress moves song to the Progress to at now, by the rules the Tools
// and the Owner's taps in the web app share: a Song moving to Skipped keeps
// its Skip Reason, which may be nil but not another value, one leaving it
// loses its skip, and a Song is decided once, when it first leaves
// Suggested. Moving to the Progress it has changes nothing.
func moveProgress(song *model.Song, to model.Progress, reason *model.SkipReason, now time.Time) error {
	if to == song.Progress {
		return nil
	}
	song.Skip = nil
	if to == model.Skipped {
		if reason != nil && !slices.Contains(skipReasons, *reason) {
			return skipReasonRefusal
		}
		song.Skip = &model.Skip{Reason: reason}
	}
	song.Progress, song.ProgressAt = to, now
	if to != model.Suggested && song.DecidedAt == nil {
		song.DecidedAt = &now
	}
	return nil
}

// save saves song, the existing Song before with changes, and returns it as
// saved. It saves nothing if the Song moved from before's Progress since, so
// a Tool and the Owner's tap at the same moment can't undo each other.
func (s *SongsService) save(ctx context.Context, before, song model.Song) (model.Song, error) {
	if err := validate(song); err != nil {
		return song, err
	}
	song.Key = songKey(song.Title, song.Artist)
	err := s.songs.Replace(ctx, song, before.Progress)
	if err == nil {
		s.spotify.SongChanged(ctx, &before, &song)
	}
	switch {
	case errors.Is(err, model.ErrSongExists):
		return song, s.exists(ctx, song.Key)
	case errors.Is(err, coreutils.ErrNotFound):
		return song, utils.Refusal{Message: "there is no Song " + song.ID}
	case errors.Is(err, model.ErrSongChanged):
		return song, utils.Refusal{Message: "the Song's Progress changed meanwhile: get it again, and change it from there"}
	}
	return song, err
}

// tap moves song, read at one of the Progresses from, to the Progress to,
// with reason for a Skip, as the Owner tapped in the web app, and returns it
// as saved. It saves only the Progress and what moves with it, so a Tool's
// change to the Song's other fields meanwhile is kept. A Song at another
// Progress, or moved meanwhile, is refused; a Song gone meanwhile is Core's
// utils.ErrNotFound.
func (s *SongsService) tap(ctx context.Context, song model.Song, from []model.Progress, to model.Progress, reason *model.SkipReason) (model.Song, error) {
	if !slices.Contains(from, song.Progress) {
		return song, utils.Refusal{Message: fmt.Sprintf("the Song is %s", song.Progress)}
	}
	before, was := song, song.Progress
	if err := moveProgress(&song, to, reason, s.now()); err != nil {
		return song, err
	}
	saved, err := s.songs.MoveProgress(ctx, song, was)
	if errors.Is(err, model.ErrSongChanged) {
		return song, utils.Refusal{Message: "the Song's Progress changed meanwhile"}
	}
	if err != nil {
		return saved, err
	}
	s.spotify.SongChanged(ctx, &before, &saved)
	return saved, nil
}

// delete deletes song.
func (s *SongsService) delete(ctx context.Context, song model.Song) error {
	if err := s.songs.Delete(ctx, song.ID); err != nil {
		return err
	}
	s.spotify.SongChanged(ctx, &song, nil)
	return nil
}

// exists is the Refusal of a Song with key, which another Song has.
func (s *SongsService) exists(ctx context.Context, key string) error {
	other, err := s.songs.FindKey(ctx, key)
	if errors.Is(err, coreutils.ErrNotFound) {
		// The other Song changed or went between the write and this read.
		return utils.Refusal{Message: "Nando has a Song with this title and artist already: list the Songs to find it"}
	}
	if err != nil {
		return err
	}
	return utils.Refusal{Message: fmt.Sprintf("Nando has this Song already: %s by %s, id %s, at %s",
		other.Title, other.Artist, other.ID, other.Progress)}
}

// songKey is a Song's title and artist as Nando tells Songs apart: NFKC, in
// lower case, without punctuation, symbols (such as ~ and ♪) or spaces.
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

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// orNull is s, or nil if it is "".
func orNull(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// fromNotesJSON is the Song Notes j gives, their text trimmed.
func fromNotesJSON(j model.NotesJSON) model.Notes {
	notes := model.Notes{Gist: strings.TrimSpace(j.Gist), Chorus: []model.Quote{}, Japanese: strings.TrimSpace(deref(j.Japanese))}
	for _, q := range j.Chorus {
		notes.Chorus = append(notes.Chorus, fromQuoteJSON(q))
	}
	if j.Verse != nil {
		verse := fromQuoteJSON(*j.Verse)
		notes.Verse = &verse
	}
	return notes
}

func fromQuoteJSON(q model.QuoteJSON) model.Quote {
	return model.Quote{Quote: strings.TrimSpace(q.Quote), Meaning: strings.TrimSpace(q.Meaning)}
}

// toSongJSON is song as the Tools answer it, with its Song Notes if
// withNotes.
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
	if song.Skip != nil {
		j.Skip = &model.SkipJSON{Reason: song.Skip.Reason, Note: song.Skip.Note, AskedAt: song.Skip.AskedAt}
	}
	if withNotes {
		n := song.Notes
		notes := model.NotesJSON{Gist: n.Gist, Chorus: []model.QuoteJSON{}, Japanese: orNull(n.Japanese)}
		for _, q := range n.Chorus {
			notes.Chorus = append(notes.Chorus, model.QuoteJSON(q))
		}
		if n.Verse != nil {
			notes.Verse = &model.QuoteJSON{Quote: n.Verse.Quote, Meaning: n.Verse.Meaning}
		}
		j.Notes = &notes
	}
	return j
}

// changedLinks is links with the ones j gives, "" taking one out, or a
// Refusal saying what's wrong with them.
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

// isOn is whether s is "", or an https URL on one of sites or their
// subdomains.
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
		!isTrue(song.Karaoke.DAM) && !isTrue(song.Karaoke.Joysound):
		// Karaoke Availability: the Owner can sing a suggestion in Japan.
		return utils.Refusal{Message: "a Suggested Song in English or Japanese must be on DAM or JOYSOUND: " +
			"set karaoke.dam or karaoke.joysound to true once you checked, or suggest another Song"}
	}
	return validateNotes(song.Notes, song.Language)
}

func isTrue(b *bool) bool { return b != nil && *b }

// The limits of Song Notes (ADR 0022).
const (
	// maxNoteText is the most characters the gist and the Japanese notes
	// each hold.
	maxNoteText = 1500
	// maxQuote is the most characters a quote holds: a pointer to a line,
	// never a line in full when it is longer.
	maxQuote = 40
	// maxChorusLines is the most chorus lines the notes explain.
	maxChorusLines = 12
)

// validateNotes refuses Song Notes, for a Song in language, that break a
// rule of theirs, saying which.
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
	if notes.Verse != nil {
		quotes = append(quotes, *notes.Verse)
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

// bareTrackID is a Spotify track's ID.
var bareTrackID = regexp.MustCompile(`^[0-9A-Za-z]{22}$`)

// spotifyTrackID is the bare ID of the Spotify track s gives as its ID, its
// spotify:track: URI or its open.spotify.com/track/ URL, and whether s is
// one; "" is no track.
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
