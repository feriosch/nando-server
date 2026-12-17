package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// claimFor is how long a run's claim holds before the Talk is claimable again.
const claimFor = 15 * time.Minute

func (s *MessengerService) ToolsDescription() string {
	return "read what you send your Assistants in Telegram, and answer you there as them"
}

func (s *MessengerService) Tools() []model.Tool {
	return []model.Tool{
		{
			Name: "messenger_claim_talk",
			Description: "Claims a Talk whose messages from the Owner wait for a reply, for 15 minutes, and returns it: " +
				"the Assistant to be, the path of its skill, the Talk's opening summary, the Notes carried over from the Talk it replaced, its messages (the waiting ones " +
				"marked), and the other Assistants. Without assistant, it claims the Talk waiting longest; with it, only " +
				"that Assistant's, to look for messages that arrived meanwhile. An empty answer means nothing waits: stop.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"assistant":{"type":"string","description":"Only this Assistant's Talk, such as career."}}}`),
			Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
				var args struct {
					Assistant string `json:"assistant"`
				}
				if err := json.Unmarshal(arguments, &args); err != nil {
					return nil, err
				}
				return s.claim(ctx, args.Assistant).Get()
			},
		},
		{
			Name: "messenger_reply",
			Description: "Sends text to the Owner as the Assistant, in its chat, and marks the messages waiting when its Talk " +
				"was claimed as answered. Messages that came since stay waiting: claim the Talk again with assistant to get them. " +
				"If another run has claimed the Talk since, the text is still sent but answers nothing. " +
				"A note is kept with the reply for later runs, which see it in messenger_claim_talk, and is never sent to the Owner.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{` +
				`"assistant":{"type":"string","description":"The Assistant the run is, as messenger_claim_talk said."},` +
				`"claim":{"type":"string","description":"The claim, as the run's last messenger_claim_talk returned it."},` +
				`"text":{"type":"string","description":"The reply, as plain text."},` +
				`"note":{"type":"string","description":"What a later run needs and the Owner shouldn't read, such as the ID of a draft shown in text; at most 1000 characters."}},` +
				`"required":["assistant","claim","text"]}`),
			Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
				var args struct {
					Assistant string `json:"assistant"`
					Claim     string `json:"claim"`
					Text      string `json:"text"`
					Note      string `json:"note"`
				}
				if err := json.Unmarshal(arguments, &args); err != nil {
					return nil, err
				}
				return s.reply(ctx, args.Assistant, args.Claim, args.Text, strings.TrimSpace(args.Note)).Get()
			},
		},
		{
			Name: "messenger_get_photo",
			Description: "Shows a photo the Owner sent the Assistant, by the id messenger_claim_talk listed in a message's " +
				"photos. Look at the photos of every waiting message before answering it, and at older ones only when the Owner refers to them.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{` +
				`"assistant":{"type":"string","description":"The Assistant the run is."},` +
				`"id":{"type":"string","description":"The photo's id, from messenger_claim_talk."}},"required":["assistant","id"]}`),
			ReadOnly: true,
			Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
				var args struct {
					Assistant string `json:"assistant"`
					ID        string `json:"id"`
				}
				if err := json.Unmarshal(arguments, &args); err != nil {
					return nil, err
				}
				return s.photo(ctx, args.Assistant, args.ID).Get()
			},
		},
		{
			Name: "messenger_get_file",
			Description: "Reads a PDF or a CSV the Owner sent the Assistant, by the id messenger_claim_talk listed in a message's " +
				"files. A PDF: its page count and, for the pages asked (the first 10 if not said, never more than 10 at a time), " +
				"their text, or, for a scan with no text, the pages as images. A CSV: its line count, the encoding it was in " +
				"(utf-8, or shift_jis as Japanese banks write), and the lines asked as UTF-8 text (the first 300 if not said, " +
				"never more than 300 at a time).",
			InputSchema: json.RawMessage(`{"type":"object","properties":{` +
				`"assistant":{"type":"string","description":"The Assistant the run is."},` +
				`"id":{"type":"string","description":"The file's id, from messenger_claim_talk."},` +
				`"pages":{"type":"string","description":"For a PDF, the pages to read, such as 3 or 11-20; at most 10."},` +
				`"lines":{"type":"string","description":"For a CSV, the lines to read, such as 301-600; at most 300."}},"required":["assistant","id"]}`),
			ReadOnly: true,
			Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
				var args struct {
					Assistant string `json:"assistant"`
					ID        string `json:"id"`
					Pages     string `json:"pages"`
					Lines     string `json:"lines"`
				}
				if err := json.Unmarshal(arguments, &args); err != nil {
					return nil, err
				}
				return s.file(ctx, args.Assistant, args.ID, args.Pages, args.Lines).Get()
			},
		},
		{
			Name: "messenger_new_talk",
			Description: "Closes the Assistant's Talk and opens a new one, telling the Owner in one line. Messages still " +
				"waiting move to the new Talk, and the run's claim goes with them. Without summary the new Talk starts " +
				"blank, as when the Owner asks for a new chat; with it, it opens with the summary, as when the Talk grew too long. " +
				"Either way, the 10 latest Notes carry over to the new Talk.",
			InputSchema: json.RawMessage(`{"type":"object","properties":{` +
				`"assistant":{"type":"string","description":"The Assistant the run is."},` +
				`"summary":{"type":"string","description":"What the new Talk opens with: open threads, decisions, anything half done. Notes carry over on their own."}},` +
				`"required":["assistant"]}`),
			Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
				var args struct {
					Assistant string `json:"assistant"`
					Summary   string `json:"summary"`
				}
				if err := json.Unmarshal(arguments, &args); err != nil {
					return nil, err
				}
				return s.newTalk(ctx, args.Assistant, strings.TrimSpace(args.Summary)).Get()
			},
		},
	}
}

func (s *MessengerService) photo(ctx context.Context, assistant, id string) mo.Result[model.Image] {
	token, ok := s.bot(assistant)
	if !ok {
		return mo.Errf[model.Image]("there is no Assistant %q with a bot", assistant)
	}
	if strings.TrimSpace(id) == "" {
		return mo.Errf[model.Image]("id is empty")
	}
	dataRes := s.telegram.download(ctx, token, id)
	if errors.Is(dataRes.Error(), errFileGone) {
		return mo.Errf[model.Image]("Telegram has no such photo for this Assistant, or no longer keeps it: ask the Owner to send it again (%w)", dataRes.Error())
	}
	if dataRes.IsError() {
		return mo.Errf[model.Image]("couldn't get the photo from Telegram just now, try once more (%w)", dataRes.Error())
	}
	// Telegram keeps photos as JPEGs; trust the bytes if they say otherwise.
	data := dataRes.MustGet()
	mimeType := http.DetectContentType(data)
	if !strings.HasPrefix(mimeType, "image/") {
		mimeType = "image/jpeg"
	}
	return mo.Ok(model.Image{MIMEType: mimeType, Data: data})
}

const maxPagesRead = 10

type fileAnswerJSON struct {
	PageCount int            `json:"pageCount"`
	Pages     []pageTextJSON `json:"pages"`
	Scanned   bool           `json:"scanned,omitempty"` // no page read has text, so all follow as images, in order
}

type pageTextJSON struct {
	Page  int    `json:"page"`
	Text  string `json:"text"`
	Image bool   `json:"image,omitempty"` // it has no text, so it follows as an image, in order
}

func (s *MessengerService) file(ctx context.Context, assistant, id, pages, lines string) mo.Result[any] {
	token, ok := s.bot(assistant)
	if !ok {
		return mo.Errf[any]("there is no Assistant %q with a bot", assistant)
	}
	if strings.TrimSpace(id) == "" {
		return mo.Errf[any]("id is empty")
	}
	dataRes := s.telegram.download(ctx, token, id)
	if errors.Is(dataRes.Error(), errFileGone) {
		return mo.Errf[any]("Telegram has no such file for this Assistant, or no longer keeps it: ask the Owner to send it again (%w)", dataRes.Error())
	}
	if dataRes.IsError() {
		return mo.Errf[any]("couldn't get the file from Telegram just now, try once more (%w)", dataRes.Error())
	}
	return readFile(ctx, dataRes.MustGet(), pages, lines)
}

// Download is for Modules. It returns model.ErrFileGone if Telegram doesn't have the file.
func (s *MessengerService) Download(ctx context.Context, assistant, id string) mo.Result[[]byte] {
	token, ok := s.bot(assistant)
	if !ok {
		return mo.Errf[[]byte]("there is no Assistant %q with a bot", assistant)
	}
	if strings.TrimSpace(id) == "" {
		return mo.Errf[[]byte]("id is empty")
	}
	return s.telegram.download(ctx, token, id)
}

// ReadFile is for Modules. It answers as messenger_get_file does, and an image as an image.
func (s *MessengerService) ReadFile(ctx context.Context, data []byte, pages, lines string) mo.Result[any] {
	if mimeType := http.DetectContentType(data); strings.HasPrefix(mimeType, "image/") {
		return mo.Ok[any](model.Image{MIMEType: mimeType, Data: data})
	}
	return readFile(ctx, data, pages, lines)
}

// readFile answers a PDF's pages or a CSV's lines.
func readFile(ctx context.Context, data []byte, pages, lines string) mo.Result[any] {
	if !utils.IsPDF(data) {
		answerRes := utils.ReadCSV(data, lines)
		if answerRes.IsError() {
			return mo.Err[any](answerRes.Error())
		}
		return mo.Ok[any](answerRes.MustGet())
	}
	docRes := utils.OpenPDF(data)
	if docRes.IsError() {
		return mo.Err[any](docRes.Error())
	}
	doc := docRes.MustGet()
	defer doc.Close()
	countRes := doc.PageCount(ctx)
	if countRes.IsError() {
		return mo.Err[any](countRes.Error())
	}
	count := countRes.MustGet()
	spanRes := pageRange(pages, count)
	if spanRes.IsError() {
		return mo.Err[any](spanRes.Error())
	}
	span := spanRes.MustGet()
	textsRes := doc.Text(ctx, span.first, span.last)
	if textsRes.IsError() {
		return mo.Err[any](textsRes.Error())
	}
	texts := textsRes.MustGet()
	answer := fileAnswerJSON{PageCount: count, Pages: []pageTextJSON{}, Scanned: true}
	anyImage := false
	for i, text := range texts {
		page := pageTextJSON{Page: span.first + i, Text: text, Image: text == ""}
		answer.Pages = append(answer.Pages, page)
		answer.Scanned = answer.Scanned && page.Image
		anyImage = anyImage || page.Image
	}
	if !anyImage {
		return mo.Ok[any](answer)
	}
	// Pages without text, such as scans, are drawn, so that nothing on them is lost.
	drawnRes := doc.Images(ctx, span.first, span.last)
	if drawnRes.IsError() {
		return mo.Err[any](drawnRes.Error())
	}
	drawn := drawnRes.MustGet()
	with := model.WithImages{Result: answer}
	for i, page := range answer.Pages {
		if page.Image && i < len(drawn) {
			with.Images = append(with.Images, model.Image{MIMEType: "image/jpeg", Data: drawn[i]})
		}
	}
	return mo.Ok[any](with)
}

// pageSpan includes both ends.
type pageSpan struct {
	first, last int
}

// pageRange takes pages such as "3" or "11-20", or the first ones if empty. It cuts a range longer than
// maxPagesRead short.
func pageRange(pages string, count int) mo.Result[pageSpan] {
	pages = strings.TrimSpace(pages)
	first, last := 1, count
	if pages != "" {
		from, to, isRange := strings.Cut(pages, "-")
		if !isRange {
			to = from
		}
		var errFrom, errTo error
		first, errFrom = strconv.Atoi(strings.TrimSpace(from))
		last, errTo = strconv.Atoi(strings.TrimSpace(to))
		if errFrom != nil || errTo != nil {
			return mo.Errf[pageSpan]("pages %q isn't a page or a range of pages, such as 3 or 11-20", pages)
		}
	}
	if first < 1 || first > last || last > count {
		return mo.Errf[pageSpan]("pages %q isn't in the PDF, which has %d pages", pages, count)
	}
	return mo.Ok(pageSpan{first: first, last: min(last, first+maxPagesRead-1)})
}

type newTalkJSON struct {
	Moved int `json:"moved"` // waiting messages moved to the new Talk
}

// newTalk replaces assistant's open Talk with one starting from summary, and moves the waiting messages and the
// run's claim to it.
func (s *MessengerService) newTalk(ctx context.Context, assistant, summary string) mo.Result[newTalkJSON] {
	token, ok := s.bot(assistant)
	if !ok {
		return mo.Errf[newTalkJSON]("there is no Assistant %q with a bot", assistant)
	}
	var next model.Talk
	for {
		oldRes := s.talks.Open(ctx, assistant)
		if oldRes.IsError() {
			return mo.Err[newTalkJSON](oldRes.Error())
		}
		old := oldRes.MustGet()
		next = model.Talk{
			Assistant:    assistant,
			Summary:      summary,
			Notes:        carriedNotes(old),
			Messages:     []model.TalkMessage{},
			ClaimedUntil: old.ClaimedUntil,
			Claims:       old.Claims,
			ClaimedUpTo:  old.ClaimedUpTo,
		}
		if !old.ID.IsZero() {
			var kept []model.TalkMessage
			for _, m := range old.Messages {
				if m.State == model.MessageWaiting {
					next.Messages = append(next.Messages, m)
				} else {
					kept = append(kept, m)
				}
			}
			old.Messages, old.Open = kept, false
			saveRes := s.talks.Save(ctx, old)
			if errors.Is(saveRes.Error(), model.ErrTalkChanged) {
				continue
			}
			if saveRes.IsError() {
				return mo.Err[newTalkJSON](saveRes.Error())
			}
		}
		// If a message arriving now opened a Talk of its own, next is merged into it, or the run would lose old's messages.
		insertRes := s.talks.Insert(ctx, next)
		if errors.Is(insertRes.Error(), model.ErrTalkChanged) {
			if err := s.mergeInto(ctx, assistant, next); err != nil {
				return mo.Err[newTalkJSON](err)
			}
		} else if insertRes.IsError() {
			return mo.Err[newTalkJSON](insertRes.Error())
		}
		break
	}
	s.tasks[assistant].RunWorking(ctx)
	notice := "Started a new chat."
	if summary != "" {
		notice = "Started a new chat (kept a short summary)."
	}
	if err := s.telegram.call(ctx, token, "sendMessage", map[string]any{"chat_id": s.cfg.OwnerID, "text": notice}); err != nil {
		log.Printf("messenger: tell the Owner of a new chat: %v", err)
	}
	if next.Waiting() {
		s.showTyping(ctx, assistant)
	}
	return mo.Ok(newTalkJSON{Moved: len(next.Messages)})
}

// maxCarriedNotes is enough: what still waits, such as a draft for the Owner's yes, is among the latest.
const maxCarriedNotes = 10

// carriedNotes are old's latest Notes, with those it took over itself, oldest first.
func carriedNotes(old model.Talk) []string {
	notes := slices.Clone(old.Notes)
	for _, m := range old.Messages {
		if m.Note != "" {
			notes = append(notes, m.Note)
		}
	}
	return notes[max(0, len(notes)-maxCarriedNotes):]
}

// mergeInto puts next into the Talk a message opened while next replaced the old one.
func (s *MessengerService) mergeInto(ctx context.Context, assistant string, next model.Talk) error {
	for {
		openedRes := s.talks.Open(ctx, assistant)
		if openedRes.IsError() {
			return openedRes.Error()
		}
		opened := openedRes.MustGet()
		opened.Summary, opened.Notes = next.Summary, next.Notes
		opened.Messages = append(slices.Clone(next.Messages), opened.Messages...)
		opened.ClaimedUntil, opened.Claims, opened.ClaimedUpTo = next.ClaimedUntil, next.Claims, next.ClaimedUpTo
		saveRes := s.talks.Save(ctx, opened)
		if !errors.Is(saveRes.Error(), model.ErrTalkChanged) {
			return saveRes.Error()
		}
	}
}

// showTyping lasts about 5 seconds, and Nando has no CPU between requests to repeat it, so each of the run's Tools
// calls it.
func (s *MessengerService) showTyping(ctx context.Context, assistant string) {
	token, _ := s.bot(assistant)
	s.typing(ctx, token)
}

// typing only logs a failure.
func (s *MessengerService) typing(ctx context.Context, token string) {
	if err := s.telegram.call(ctx, token, "sendChatAction", map[string]any{
		"chat_id": s.cfg.OwnerID,
		"action":  "typing",
	}); err != nil {
		log.Printf("messenger: show typing: %v", err)
	}
}

type replyJSON struct {
	Answered int `json:"answered"` // messages the reply answered: the Owner's, and Nando's asks
}

const maxNote = 1000 // characters

// reply sends text to the Owner and keeps it in the Talk with note, which is never sent. If the Talk still holds
// claim, the messages waiting when it was claimed are answered.
func (s *MessengerService) reply(ctx context.Context, assistant, claim, text, note string) mo.Result[replyJSON] {
	token, ok := s.bot(assistant)
	if !ok {
		return mo.Errf[replyJSON]("there is no Assistant %q with a bot", assistant)
	}
	if claim == "" {
		return mo.Errf[replyJSON]("claim is required: pass the claim messenger_claim_talk returned")
	}
	if strings.TrimSpace(text) == "" {
		return mo.Errf[replyJSON]("text is empty")
	}
	if n := utf8.RuneCountInString(note); n > maxNote {
		return mo.Errf[replyJSON]("note is %d characters; it may be at most %d", n, maxNote)
	}
	var replies []model.TalkMessage
	for _, part := range splitMessage(text) {
		var sent struct {
			MessageID int64 `json:"message_id"`
		}
		if err := s.telegram.callFor(ctx, token, "sendMessage", map[string]any{
			"chat_id": s.cfg.OwnerID,
			"text":    part,
		}, &sent); err != nil {
			if len(replies) == 0 {
				return mo.Err[replyJSON](err)
			}
			// Part of the reply reached the Owner: keep what did.
			log.Printf("messenger: send the rest of a reply: %v", err)
			break
		}
		reply := model.TalkMessage{
			From: model.FromAssistant, At: s.now(), Text: part, TelegramMessageID: sent.MessageID,
		}
		if len(replies) == 0 {
			// On the first part only: the reply is one answer, however it was split.
			reply.Note = note
		}
		replies = append(replies, reply)
	}
	// Before the claim is released, so that a message coming in between doesn't wake a second run.
	s.tasks[assistant].RunWorking(ctx)
	var answered, reacted []int64
	for {
		talkRes := s.talks.Open(ctx, assistant)
		if talkRes.IsError() {
			return mo.Err[replyJSON](talkRes.Error())
		}
		talk := talkRes.MustGet()
		if talk.ID.IsZero() {
			return mo.Errf[replyJSON]("the %s Assistant has no Talk", assistant)
		}
		answered, reacted = nil, nil
		// Another run's claim, or none: its messages aren't this run's to answer.
		ours := claimOf(talk) == claim
		for i, m := range talk.Messages {
			if ours && m.State == model.MessageWaiting && claimed(talk, m) {
				talk.Messages[i].State = model.MessageAnswered
				answered = append(answered, m.TelegramMessageID)
				if m.From == model.FromOwner {
					reacted = append(reacted, m.TelegramMessageID)
				}
			}
		}
		talk.Messages = append(talk.Messages, replies...)
		// Released, so that what came meanwhile is claimable, by this run or the next.
		if ours {
			talk.ClaimedUntil, talk.Claims = time.Time{}, 0
		}
		saveRes := s.talks.Save(ctx, talk)
		if errors.Is(saveRes.Error(), model.ErrTalkChanged) {
			continue
		}
		if saveRes.IsError() {
			return mo.Err[replyJSON](saveRes.Error())
		}
		if talk.Waiting() {
			s.showTyping(ctx, assistant)
		}
		break
	}
	s.clearReactions(ctx, token, reacted)
	return mo.Ok(replyJSON{Answered: len(answered)})
}

type claimJSON struct {
	Claim           string        `json:"claim,omitempty"` // sent back in replies, so a late one can't answer another run's claim
	Assistant       string        `json:"assistant,omitempty"`
	Skill           string        `json:"skill,omitempty"`
	Summary         string        `json:"summary,omitempty"`
	Notes           []string      `json:"notes,omitempty"` // carried over from the Talk this one replaced
	Messages        []messageJSON `json:"messages,omitempty"`
	OtherAssistants []string      `json:"otherAssistants,omitempty"`
}

type messageJSON struct {
	From    model.MessageFrom `json:"from"`
	At      time.Time         `json:"at"`
	Text    string            `json:"text"`
	Waiting bool              `json:"waiting,omitempty"`
	Note    string            `json:"note,omitempty"`   // an earlier run left it with its reply
	Failed  bool              `json:"failed,omitempty"` // no run answered it, so the Owner was asked to send it again
	Photos  []photoJSON       `json:"photos,omitempty"` // for messenger_get_photo
	Files   []fileJSON        `json:"files,omitempty"`  // for messenger_get_file
}

type fileJSON struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type photoJSON struct {
	ID string `json:"id"`
}

// on is every Assistant with a bot.
func (s *MessengerService) on() []string {
	var names []string
	for _, a := range slices.Sorted(maps.Keys(s.assistants)) {
		if _, ok := s.bot(a); ok {
			names = append(names, a)
		}
	}
	return names
}

// claim claims assistant's Talk, or the one waiting longest if assistant is empty.
func (s *MessengerService) claim(ctx context.Context, assistant string) mo.Result[claimJSON] {
	if assistant != "" {
		if _, ok := s.bot(assistant); !ok {
			return mo.Errf[claimJSON]("there is no Assistant %q with a bot", assistant)
		}
	}
	for {
		now := s.now()
		claimableRes := s.claimable(ctx, assistant, now)
		if claimableRes.IsError() {
			return mo.Err[claimJSON](claimableRes.Error())
		}
		talk, ok := claimableRes.MustGet().Get()
		if !ok {
			if assistant != "" {
				s.tasks[assistant].RunStopped(ctx)
			}
			return mo.Ok(claimJSON{})
		}
		talk.ClaimedUntil = now.Add(claimFor)
		talk.Claims++
		talk.ClaimedUpTo = talk.LastWaitableMessageID()
		saveRes := s.talks.Save(ctx, talk)
		if errors.Is(saveRes.Error(), model.ErrTalkChanged) {
			continue
		}
		if saveRes.IsError() {
			return mo.Err[claimJSON](saveRes.Error())
		}
		s.tasks[talk.Assistant].RunWorking(ctx)
		s.showTyping(ctx, talk.Assistant)
		return mo.Ok(s.claimAnswer(talk))
	}
}

// claimable is assistant's Talk, or the one whose oldest waiting message is oldest, if a run may claim it at now.
func (s *MessengerService) claimable(ctx context.Context, assistant string, now time.Time) mo.Result[mo.Option[model.Talk]] {
	names := s.on()
	if assistant != "" {
		names = []string{assistant}
	}
	best := mo.None[model.Talk]()
	var bestAt time.Time
	for _, name := range names {
		talkRes := s.talks.Open(ctx, name)
		if talkRes.IsError() {
			return mo.Err[mo.Option[model.Talk]](talkRes.Error())
		}
		talk := talkRes.MustGet()
		if !talk.Claimable(now) {
			continue
		}
		oldest, _ := talk.OldestWaiting()
		if best.IsAbsent() || oldest.At.Before(bestAt) {
			best, bestAt = mo.Some(talk), oldest.At
		}
	}
	return mo.Ok(best)
}

func (s *MessengerService) claimAnswer(talk model.Talk) claimJSON {
	answer := claimJSON{
		Claim:     claimOf(talk),
		Assistant: talk.Assistant,
		Skill:     "skills/assistants/" + talk.Assistant + "/SKILL.md",
		Summary:   talk.Summary,
		Notes:     talk.Notes,
		Messages:  []messageJSON{},
	}
	for _, m := range talk.Messages {
		message := messageJSON{
			From: m.From, At: m.At, Text: m.Text, Note: m.Note,
			Waiting: m.State == model.MessageWaiting, Failed: m.State == model.MessageFailed,
		}
		for _, p := range m.Photos {
			message.Photos = append(message.Photos, photoJSON{ID: p.ID})
		}
		for _, f := range m.Files {
			message.Files = append(message.Files, fileJSON{ID: f.ID, Name: f.Name})
		}
		answer.Messages = append(answer.Messages, message)
	}
	for _, name := range s.on() {
		if name != talk.Assistant {
			answer.OtherAssistants = append(answer.OtherAssistants, name)
		}
	}
	return answer
}

// maxMessage is Telegram's limit, in UTF-16 code units.
const maxMessage = 4096

// splitMessage ends each part at the last line break that fits, or where it fills up.
func splitMessage(text string) []string {
	var parts []string
	runes := []rune(text)
	for len(runes) > 0 {
		end, units, lastBreak := 0, 0, -1
		for end < len(runes) {
			// An invalid rune is sent as U+FFFD, one unit.
			n := max(utf16.RuneLen(runes[end]), 1)
			if units+n > maxMessage {
				break
			}
			if runes[end] == '\n' {
				lastBreak = end
			}
			units += n
			end++
		}
		if end == len(runes) {
			parts = append(parts, string(runes))
			break
		}
		if lastBreak > 0 {
			parts = append(parts, string(runes[:lastBreak]))
			runes = runes[lastBreak+1:]
			continue
		}
		parts = append(parts, string(runes[:end]))
		runes = runes[end:]
	}
	// Telegram refuses a message of only spaces and line breaks.
	return slices.DeleteFunc(parts, func(p string) bool { return strings.TrimSpace(p) == "" })
}

// RunAtTick also wakes runs for messages still waiting, such as when a run stopped or the Owner's usage ran out.
func (s *MessengerService) RunAtTick(ctx context.Context) error {
	var errs []error
	for _, assistant := range s.on() {
		if err := s.failStuck(ctx, assistant); err != nil {
			errs = append(errs, fmt.Errorf("fail the %s Assistant's stuck messages: %w", assistant, err))
			continue
		}
		if err := s.noticeNotStarted(ctx, assistant); err != nil {
			errs = append(errs, fmt.Errorf("tell the Owner the %s Assistant's run didn't start: %w", assistant, err))
		}
		if err := s.tasks[assistant].WakeAtTick(ctx); err != nil {
			errs = append(errs, fmt.Errorf("wake the %s Assistant's runs: %w", assistant, err))
		}
	}
	return errors.Join(errs...)
}

const stuck = "Sorry, something went wrong and I couldn't answer that. Please send it again."

// stuckAsk is for when only Nando's ask for work failed, such as the Gmail Digest.
const stuckAsk = "Sorry, something went wrong and I couldn't do that. Ask me if you still want it."

// claimOf names a claim by when it lapses, as MongoDB keeps it. A new Talk keeps the claim.
func claimOf(talk model.Talk) string {
	return talk.ClaimedUntil.UTC().Truncate(time.Millisecond).Format(time.RFC3339Nano)
}

// claimed reports whether the Talk's last claim gave the run m. A message with an earlier Telegram ID can still be
// stored after the claim, as Nando's asks sometimes are.
func claimed(talk model.Talk, m model.TalkMessage) bool {
	return m.TelegramMessageID <= talk.ClaimedUpTo && !m.At.After(talk.ClaimedUntil.Add(-claimFor))
}

// failStuck fails the messages MaxClaims runs claimed without a reply, and tells the Owner. Those that came after
// the last claim still wait.
func (s *MessengerService) failStuck(ctx context.Context, assistant string) error {
	var failed []int64
	var anyFailed bool
	for {
		talkRes := s.talks.Open(ctx, assistant)
		if talkRes.IsError() {
			return talkRes.Error()
		}
		talk := talkRes.MustGet()
		if !talk.Waiting() || talk.Claims < model.MaxClaims || talk.ClaimedUntil.After(s.now()) {
			return nil
		}
		failed, anyFailed = nil, false
		for i, m := range talk.Messages {
			if m.State == model.MessageWaiting && claimed(talk, m) {
				talk.Messages[i].State = model.MessageFailed
				anyFailed = true
				if m.From == model.FromOwner {
					failed = append(failed, m.TelegramMessageID)
				}
			}
		}
		talk.ClaimedUntil, talk.Claims = time.Time{}, 0
		saveRes := s.talks.Save(ctx, talk)
		if errors.Is(saveRes.Error(), model.ErrTalkChanged) {
			continue
		}
		if saveRes.IsError() {
			return saveRes.Error()
		}
		break
	}
	if !anyFailed {
		return nil
	}
	token, _ := s.bot(assistant)
	text := stuck
	if len(failed) == 0 {
		// Only Nando's own asks failed: there's nothing for the Owner to send.
		text = stuckAsk
	}
	if err := s.telegram.call(ctx, token, "sendMessage", map[string]any{"chat_id": s.cfg.OwnerID, "text": text}); err != nil {
		log.Printf("messenger: tell the Owner their messages failed: %v", err)
	}
	s.clearReactions(ctx, token, failed)
	return nil
}

// clearReactions removes the bot's 👀 from the Owner's messages. Nando's own never get one.
func (s *MessengerService) clearReactions(ctx context.Context, token string, ids []int64) {
	for _, id := range ids {
		if err := s.telegram.call(ctx, token, "setMessageReaction", map[string]any{
			"chat_id":    s.cfg.OwnerID,
			"message_id": id,
			"reaction":   []any{},
		}); err != nil {
			log.Printf("messenger: remove the 👀 from message %d: %v", id, err)
		}
	}
}

// notStartedAfter is as long as a fire stays in flight.
const notStartedAfter = 10 * time.Minute

const notStarted = "Claude didn't start (maybe the usage limit). I'll keep trying."

// noticeNotStarted tells the Owner, once for each batch of waiting messages, that no run has claimed them. They
// keep waiting.
func (s *MessengerService) noticeNotStarted(ctx context.Context, assistant string) error {
	if !s.tasks[assistant].CanFire() {
		// Nothing would start a run, and nothing will retry.
		return nil
	}
	for {
		talkRes := s.talks.Open(ctx, assistant)
		if talkRes.IsError() {
			return talkRes.Error()
		}
		talk := talkRes.MustGet()
		oldest, waiting := talk.OldestWaiting()
		if !waiting || oldest.At.After(s.now().Add(-notStartedAfter)) ||
			oldest.TelegramMessageID <= talk.ClaimedUpTo || talk.NoticedFor == oldest.TelegramMessageID {
			return nil
		}
		talk.NoticedFor = oldest.TelegramMessageID
		saveRes := s.talks.Save(ctx, talk)
		if errors.Is(saveRes.Error(), model.ErrTalkChanged) {
			continue
		}
		if saveRes.IsError() {
			return saveRes.Error()
		}
		break
	}
	token, _ := s.bot(assistant)
	if err := s.telegram.call(ctx, token, "sendMessage", map[string]any{"chat_id": s.cfg.OwnerID, "text": notStarted}); err != nil {
		log.Printf("messenger: tell the Owner no run started: %v", err)
	}
	return nil
}

func (s *MessengerService) On() bool {
	return len(s.on()) > 0
}

// Notify sends n in the chat of the Assistant its ID's area names, such as career, and keeps it in their Talk.
func (s *MessengerService) Notify(ctx context.Context, n model.Notification) error {
	area, _, _ := strings.Cut(n.ID, ":")
	assistant, token := "", ""
	// That area's Assistant, else the Core Assistant, else any with a bot, so it is never lost. One that asks for work
	// goes only to the Assistant that does it.
	candidates := append([]string{area, model.CoreAssistant}, s.on()...)
	if n.Asks {
		candidates = []string{area}
	}
	for _, candidate := range candidates {
		if t, ok := s.bot(candidate); ok {
			assistant, token = candidate, t
			break
		}
	}
	if token == "" && n.Asks {
		return fmt.Errorf("the %s Assistant has no bot to ask", area)
	}
	if token == "" {
		return errors.New("no Assistant has a bot")
	}
	var lines []string
	for _, line := range []string{n.Title, n.Body} {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	text := strings.Join(lines, "\n")
	var sent struct {
		MessageID int64 `json:"message_id"`
	}
	if err := s.telegram.callFor(ctx, token, "sendMessage", map[string]any{"chat_id": s.cfg.OwnerID, "text": text}, &sent); err != nil {
		return err
	}
	if n.Asks {
		// This one must be kept: otherwise no run would ever answer it.
		addRes := s.talks.AddMessage(ctx, assistant, model.TalkMessage{
			From: model.FromNando, At: s.now(), Text: text, TelegramMessageID: sent.MessageID,
			State: model.MessageWaiting,
		})
		if addRes.IsError() {
			// The Owner has the ask, but no run will answer it: say so.
			if err := s.telegram.call(ctx, token, "sendMessage", map[string]any{"chat_id": s.cfg.OwnerID, "text": stuckAsk}); err != nil {
				log.Printf("messenger: tell the Owner Notification %s can't be answered: %v", n.ID, err)
			}
			return fmt.Errorf("keep it in the %s Talk: %w", assistant, addRes.Error())
		}
		s.tasks[assistant].Wake(ctx)
		return nil
	}
	// Kept so that the Owner's answer has it as context. It wakes no run, and the Owner already has it, so failing to
	// keep it is only logged.
	addRes := s.talks.AddMessage(ctx, assistant, model.TalkMessage{
		From: model.FromAssistant, At: s.now(), Text: text, TelegramMessageID: sent.MessageID,
	})
	if addRes.IsError() {
		log.Printf("messenger: keep Notification %s in the %s Talk: %v", n.ID, assistant, addRes.Error())
	}
	return nil
}
