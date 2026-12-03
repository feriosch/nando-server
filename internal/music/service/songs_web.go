package service

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/music/model"
	"github.com/feriosch/nando-server/internal/music/utils"
)

// Routes adds the web app's routes for Songs to mux, under /api/music/: its
// lists, a Song's page, and the Owner's taps, which move a Song's Progress by
// the rules the Tools follow.
func (s *SongsService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/music/home-card", s.homeCard)
	mux.HandleFunc("GET /api/music/inbox", s.inbox)
	mux.HandleFunc("GET /api/music/learning", s.learning)
	mux.HandleFunc("GET /api/music/karaoke", s.karaoke)
	mux.HandleFunc("GET /api/music/songs/{id}", s.songPage)
	mux.HandleFunc("POST /api/music/songs/{id}/decision", s.postDecision)
	mux.HandleFunc("POST /api/music/songs/{id}/progress", s.postProgress)
}

// homeCard answers the Music Home Card.
func (s *SongsService) homeCard(w http.ResponseWriter, r *http.Request) {
	counts, err := s.songs.CountByProgress(r.Context())
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	next, err := s.hunts.nextAsk(r.Context())
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, model.HomeCardJSON{
		Suggested: counts[model.Suggested],
		Learning:  counts[model.Learning],
		Karaoke:   counts[model.Chorus] + counts[model.Full],
		NextHunt:  next,
	})
}

// inbox answers the Suggested Songs, oldest first.
func (s *SongsService) inbox(w http.ResponseWriter, r *http.Request) {
	s.writeList(w, r, model.SongFilter{Progress: []model.Progress{model.Suggested}, OldestFirst: true})
}

// learning answers the Learning Songs, the longest at Learning first.
func (s *SongsService) learning(w http.ResponseWriter, r *http.Request) {
	s.writeList(w, r, model.SongFilter{Progress: []model.Progress{model.Learning}, OldestFirst: true})
}

// karaokeCrowds are the Crowds of the Songs each crowd of the Karaoke List
// holds: a Song for Both is in either.
var karaokeCrowds = map[string][]model.Crowd{
	"":              crowds,
	"japanese":      {model.JapaneseCrowd, model.Both},
	"international": {model.InternationalCrowd, model.Both},
}

// karaoke answers the Karaoke List: the Chorus and Full Songs for the crowd
// asked for, or all of them, grouped by language. Within a language Full
// Songs come first, then Chorus ones, each by title, or by its reading for a
// title that has one.
func (s *SongsService) karaoke(w http.ResponseWriter, r *http.Request) {
	crowd := r.URL.Query().Get("crowd")
	allowed, ok := karaokeCrowds[crowd]
	if !ok {
		http.Error(w, `crowd must be "japanese" or "international"`, http.StatusBadRequest)
		return
	}
	list, err := s.songs.List(r.Context(), model.SongFilter{Progress: []model.Progress{model.Chorus, model.Full}})
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	list = slices.DeleteFunc(list, func(song model.Song) bool { return !slices.Contains(allowed, song.Crowd) })
	slices.SortFunc(list, func(a, b model.Song) int {
		return cmp.Or(
			cmp.Compare(progressRank(b.Progress), progressRank(a.Progress)),
			cmp.Compare(sortTitle(a), sortTitle(b)),
			cmp.Compare(a.ID, b.ID),
		)
	})
	byLanguage := map[model.Language][]model.Song{}
	for _, song := range list {
		byLanguage[song.Language] = append(byLanguage[song.Language], song)
	}
	groups := map[model.Language][]model.SongSummaryJSON{}
	for _, language := range languages {
		groups[language] = toSummaries(byLanguage[language])
	}
	coreutils.WriteJSON(w, http.StatusOK, groups)
}

// sortTitle is what the Karaoke List orders song by: its title's reading,
// for a title that has one, such as a Japanese title in kanji, else its
// title, in lower case either way.
func sortTitle(song model.Song) string {
	return strings.ToLower(cmp.Or(song.TitleReading, song.Title))
}

// progressRank orders the Progress a Song can have in the Karaoke List: Full
// above Chorus.
func progressRank(p model.Progress) int {
	if p == model.Full {
		return 1
	}
	return 0
}

// songPage answers the Song with the id in the path, whole.
func (s *SongsService) songPage(w http.ResponseWriter, r *http.Request) {
	song, ok := s.fromPath(w, r)
	if !ok {
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, toSongJSON(song, true))
}

// decisions are where each of the Owner's decisions on a Suggested Song
// moves it.
var decisions = map[string]model.Progress{"keep": model.Learning, "known": model.Chorus, "skip": model.Skipped}

// postDecision decides the Suggested Song in the path: keep, known or skip,
// with an optional Skip Reason.
func (s *SongsService) postDecision(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Decision   string            `json:"decision"`
		SkipReason *model.SkipReason `json:"skipReason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "the body isn't a decision", http.StatusBadRequest)
		return
	}
	to, ok := decisions[body.Decision]
	if !ok {
		http.Error(w, `decision must be "keep", "known" or "skip"`, http.StatusBadRequest)
		return
	}
	if reason := body.SkipReason; reason != nil {
		if to != model.Skipped {
			http.Error(w, "skipReason is only for skip", http.StatusBadRequest)
			return
		}
		if !slices.Contains(skipReasons, *reason) {
			http.Error(w, `skipReason must be "not_my_vibe", "too_hard", "nobody_sings" or "other"`, http.StatusBadRequest)
			return
		}
	}
	s.writeTap(w, r, []model.Progress{model.Suggested}, to, body.SkipReason)
}

// tapped are the Progresses a decided Song moves between by a tap, up a step
// or back down to undo a wrong tap.
var tapped = []model.Progress{model.Learning, model.Chorus, model.Full}

// postProgress moves the Song in the path, at Learning, Chorus or Full, to
// another of them.
func (s *SongsService) postProgress(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Progress model.Progress `json:"progress"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "the body isn't a Progress", http.StatusBadRequest)
		return
	}
	if !slices.Contains(tapped, body.Progress) {
		http.Error(w, `progress must be "learning", "chorus" or "full"`, http.StatusBadRequest)
		return
	}
	s.writeTap(w, r, tapped, body.Progress, nil)
}

// writeTap moves the Song in the path, at one of the Progresses from, to the
// Progress to, and answers it. A Song at another Progress, or moved
// meanwhile, is 409, and one gone meanwhile 404.
func (s *SongsService) writeTap(w http.ResponseWriter, r *http.Request, from []model.Progress, to model.Progress, reason *model.SkipReason) {
	song, ok := s.fromPath(w, r)
	if !ok {
		return
	}
	song, err := s.tap(r.Context(), song, from, to, reason)
	var refusal utils.Refusal
	switch {
	case errors.Is(err, coreutils.ErrNotFound):
		http.Error(w, "no such Song", http.StatusNotFound)
	case errors.As(err, &refusal):
		http.Error(w, refusal.Message, http.StatusConflict)
	case err != nil:
		coreutils.ServerError(w, err)
	default:
		coreutils.WriteJSON(w, http.StatusOK, toSongJSON(song, true))
	}
}

// fromPath is the Song with the id in r's path, or false once it answered
// 404, or 500 for another error.
func (s *SongsService) fromPath(w http.ResponseWriter, r *http.Request) (model.Song, bool) {
	song, err := s.songs.Find(r.Context(), r.PathValue("id"))
	if errors.Is(err, coreutils.ErrNotFound) {
		http.Error(w, "no such Song", http.StatusNotFound)
		return song, false
	}
	if err != nil {
		coreutils.ServerError(w, err)
		return song, false
	}
	return song, true
}

// writeList answers the summaries of the Songs filter holds, in its order.
func (s *SongsService) writeList(w http.ResponseWriter, r *http.Request, filter model.SongFilter) {
	list, err := s.songs.List(r.Context(), filter)
	if err != nil {
		coreutils.ServerError(w, err)
		return
	}
	coreutils.WriteJSON(w, http.StatusOK, toSummaries(list))
}

// toSummaries are songs as the web app's lists give them.
func toSummaries(songs []model.Song) []model.SongSummaryJSON {
	summaries := []model.SongSummaryJSON{}
	for _, song := range songs {
		j := toSongJSON(song, false)
		summaries = append(summaries, model.SongSummaryJSON{
			ID: j.ID, Title: j.Title, TitleReading: j.TitleReading, Artist: j.Artist, Language: j.Language,
			Kind: j.Kind, Crowd: j.Crowd, Progress: j.Progress, Links: j.Links, Karaoke: j.Karaoke,
		})
	}
	return summaries
}
