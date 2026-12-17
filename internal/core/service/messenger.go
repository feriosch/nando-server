package service

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
)

// MessengerConfig is how Nando reaches the Owner in Telegram (ADR 0008).
type MessengerConfig struct {
	TelegramURL              string            // empty means https://api.telegram.org
	OwnerID                  int64             // the Owner's Telegram user ID; every other sender is ignored
	WebhookSecret            string            // Telegram sends it back in each call
	BotTokens                map[string]string // by Assistant name; an Assistant without one is off
	TriggerURL, TriggerToken string            // without both, Claude is never woken
}

// updateMemory is longer than the day Telegram re-delivers an unanswered update for.
const updateMemory = 7 * 24 * time.Hour

// cantRead answers a sticker, a voice note or another kind of file. Its caption is dropped with it.
const cantRead = "I can read text, photos, PDFs and CSV files, but not other files, stickers or voice notes yet."

const tooLarge = "That file is too large: I can read PDFs and CSV files of up to 10 MB, and images of up to 5 MB."

// MessengerService keeps the Owner's Telegram messages in Talks (ADR 0008).
type MessengerService struct {
	assistants map[string]bool // by name, the Core Assistant's included
	talks      model.TalksRepository
	fires      func(assistant string) utils.FireRecord // an Assistant's fire record
	tasks      map[string]*utils.ScheduledTask         // wakes each Assistant's runs
	apiURL     string
	cfg        MessengerConfig
	telegram   telegramClient
	now        func() time.Time
}

// NewMessenger takes the API's own URL, where Telegram reaches the webhooks.
func NewMessenger(talks model.TalksRepository, fires func(assistant string) utils.FireRecord, cfg MessengerConfig, apiURL string, now func() time.Time) *MessengerService {
	baseURL := cfg.TelegramURL
	if baseURL == "" {
		baseURL = "https://api.telegram.org"
	}
	s := &MessengerService{
		assistants: map[string]bool{},
		talks:      talks,
		fires:      fires,
		tasks:      map[string]*utils.ScheduledTask{},
		apiURL:     apiURL,
		cfg:        cfg,
		telegram:   telegramClient{baseURL: baseURL, http: &http.Client{Timeout: 10 * time.Second}},
		now:        now,
	}
	s.AddAssistant(model.Assistant{Name: model.CoreAssistant})
	return s
}

func (s *MessengerService) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /messenger/telegram/{assistant}", s.postUpdate)
}

// AddAssistant is for startup only, before serving.
func (s *MessengerService) AddAssistant(a model.Assistant) {
	s.assistants[a.Name] = true
	s.tasks[a.Name] = utils.NewScheduledTask(s.fires(a.Name), talkQueue{talks: s.talks, assistant: a.Name},
		utils.Trigger{URL: s.cfg.TriggerURL, Token: s.cfg.TriggerToken, Env: "MESSENGER_TRIGGER"}, s.now)
}

// talkQueue is one Assistant's waiting messages.
type talkQueue struct {
	talks     model.TalksRepository
	assistant string
}

func (q talkQueue) AnyClaimable(ctx context.Context, now time.Time) (bool, error) {
	talk, err := q.talks.Open(ctx, q.assistant).Get()
	return err == nil && talk.Claimable(now), err
}

func (q talkQueue) AnyClaimed(ctx context.Context, now time.Time) (bool, error) {
	talk, err := q.talks.Open(ctx, q.assistant).Get()
	return err == nil && talk.ClaimedUntil.After(now), err
}

// bot is false if assistant has no bot token, so is off.
func (s *MessengerService) bot(assistant string) (string, bool) {
	token := s.cfg.BotTokens[assistant]
	return token, s.assistants[assistant] && token != ""
}

// RegisterWebhooks sets every webhook each time, as Telegram never says which secret one has. It reports a bot
// Telegram refuses, and still sets the others.
func (s *MessengerService) RegisterWebhooks(ctx context.Context) error {
	var errs []error
	for _, assistant := range slices.Sorted(maps.Keys(s.assistants)) {
		token, ok := s.bot(assistant)
		if !ok {
			continue
		}
		if err := s.telegram.call(ctx, token, "setWebhook", map[string]any{
			"url":             s.apiURL + "/messenger/telegram/" + assistant,
			"secret_token":    s.cfg.WebhookSecret,
			"allowed_updates": []string{"message"},
		}); err != nil {
			errs = append(errs, fmt.Errorf("%s's bot: %w", assistant, err))
		}
	}
	return errors.Join(errs...)
}

func (s *MessengerService) Talk(ctx context.Context, assistant string) mo.Result[model.Talk] {
	return s.talks.Open(ctx, assistant)
}

// update is the part of a Telegram update Nando reads.
type update struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		MessageID int64 `json:"message_id"`
		Chat      struct {
			ID   int64  `json:"id"`
			Type string `json:"type"`
		} `json:"chat"`
		From *struct {
			ID int64 `json:"id"`
		} `json:"from"`
		Text string `json:"text"`
		// Photo is one photo's sizes, smallest first.
		Photo []struct {
			FileID string `json:"file_id"`
			Width  int    `json:"width"`
			Height int    `json:"height"`
		} `json:"photo"`
		// Document is also an image sent as a file.
		Document *struct {
			FileID   string `json:"file_id"`
			FileName string `json:"file_name"`
			MIMEType string `json:"mime_type"`
			FileSize int64  `json:"file_size"`
		} `json:"document"`
		Caption string `json:"caption"` // of a photo or a file
	} `json:"message"`
}

// content is what Nando keeps of u's message. refusal, if not empty, is what the bot answers instead.
func (u update) content() (text string, photos []model.Photo, files []model.File, refusal string) {
	m := u.Message
	if p, ok := u.photo(); ok {
		return m.Caption, []model.Photo{p}, nil, ""
	}
	d := m.Document
	if d == nil {
		if m.Text == "" {
			return "", nil, nil, cantRead
		}
		return m.Text, nil, nil, ""
	}
	// Some apps send a PDF as application/octet-stream. Poppler decides whether it really is one.
	isImage := seeableImages[d.MIMEType]
	isPDF := d.MIMEType == "application/pdf" || strings.HasSuffix(strings.ToLower(d.FileName), ".pdf")
	isCSV := csvTypes[d.MIMEType] || strings.HasSuffix(strings.ToLower(d.FileName), ".csv")
	switch {
	case !isImage && !isPDF && !isCSV:
		return "", nil, nil, cantRead
	case isImage && d.FileSize > maxImageBytes, d.FileSize > maxFileBytes:
		return "", nil, nil, tooLarge
	case isImage:
		// Read like a photo, at its full size.
		return m.Caption, []model.Photo{{ID: d.FileID}}, nil, ""
	default:
		return m.Caption, nil, []model.File{{ID: d.FileID, Name: d.FileName, Size: d.FileSize}}, ""
	}
}

const maxFileBytes = 10 << 20

// maxImageBytes is about the most Claude takes in one image.
const maxImageBytes = 5 << 20

// seeableImages are the types Claude can see. An iPhone's HEIC isn't one.
var seeableImages = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true}

// csvTypes leaves out the Excel type Windows gives a CSV, as a binary .xls has it too. A CSV with any other type
// is known by its name.
var csvTypes = map[string]bool{"text/csv": true, "text/comma-separated-values": true}

// maxPhotoSide is in pixels: enough to read a sign or a screenshot, at about 1,500 tokens.
const maxPhotoSide = 1280

// photo is the largest size within maxPhotoSide, or the smallest if none is. It is false if u has no photo.
func (u update) photo() (model.Photo, bool) {
	sizes := u.Message.Photo
	if len(sizes) == 0 {
		return model.Photo{}, false
	}
	best := sizes[0]
	for _, size := range sizes {
		if max(size.Width, size.Height) <= maxPhotoSide && size.Width*size.Height > best.Width*best.Height {
			best = size
		}
	}
	return model.Photo{ID: best.FileID, Width: best.Width, Height: best.Height}, true
}

// postUpdate answers 200 once the update is dealt with, as Telegram re-delivers anything else.
func (s *MessengerService) postUpdate(w http.ResponseWriter, r *http.Request) {
	// The secret first, so that no one without it learns which bots exist.
	secret := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
	if s.cfg.WebhookSecret == "" || subtle.ConstantTimeCompare([]byte(secret), []byte(s.cfg.WebhookSecret)) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	assistant := r.PathValue("assistant")
	token, ok := s.bot(assistant)
	if !ok {
		http.NotFound(w, r)
		return
	}
	var u update
	if err := json.NewDecoder(r.Body).Decode(&u); err != nil || u.Message == nil {
		w.WriteHeader(http.StatusOK)
		return
	}
	m := u.Message
	if !s.fromOwner(u) || isStart(m.Text) {
		w.WriteHeader(http.StatusOK)
		return
	}
	// Telegram may give up midway: once marked, an update must be kept or unmarked, or its re-delivery is dropped.
	ctx := context.WithoutCancel(r.Context())
	isNewRes := s.talks.MarkUpdate(ctx, assistant, u.UpdateID, s.now().Add(updateMemory))
	if isNewRes.IsError() {
		utils.ServerError(w, isNewRes.Error())
		return
	}
	if !isNewRes.MustGet() {
		w.WriteHeader(http.StatusOK)
		return
	}
	text, photos, files, refusal := u.content()
	if refusal != "" {
		if err := s.telegram.call(ctx, token, "sendMessage", map[string]any{
			"chat_id": m.Chat.ID,
			"text":    refusal,
		}); err != nil {
			log.Printf("messenger: tell the Owner %s can't read a message: %v", assistant, err)
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	addRes := s.talks.AddMessage(ctx, assistant, model.TalkMessage{
		From:              model.FromOwner,
		At:                s.now(),
		Text:              text,
		Photos:            photos,
		Files:             files,
		TelegramMessageID: m.MessageID,
		State:             model.MessageWaiting,
	})
	if addRes.IsError() {
		// So that Telegram's re-delivery is kept.
		unmarkRes := s.talks.UnmarkUpdate(ctx, assistant, u.UpdateID)
		if unmarkRes.IsError() {
			log.Printf("messenger: forget update %d to %s: %v", u.UpdateID, assistant, unmarkRes.Error())
		}
		utils.ServerError(w, addRes.Error())
		return
	}
	s.received(ctx, token, m.Chat.ID, m.MessageID)
	s.tasks[assistant].Wake(ctx)
	w.WriteHeader(http.StatusOK)
}

// fromOwner is true only in their private chat with the bot.
func (s *MessengerService) fromOwner(u update) bool {
	m := u.Message
	return m.Chat.Type == "private" && m.Chat.ID == s.cfg.OwnerID && m.From != nil && m.From.ID == s.cfg.OwnerID
}

// isStart is for Telegram's /start, which opens each bot's chat.
func isStart(text string) bool {
	return text == "/start" || strings.HasPrefix(text, "/start ")
}

// received shows a 👀 on the message and the typing status, at the same time, so a slow Telegram holds the webhook
// no longer than one call. Neither is worth failing for.
func (s *MessengerService) received(ctx context.Context, token string, chatID, messageID int64) {
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := s.telegram.call(ctx, token, "setMessageReaction", map[string]any{
			"chat_id":    chatID,
			"message_id": messageID,
			"reaction":   []map[string]string{{"type": "emoji", "emoji": "👀"}},
		}); err != nil {
			log.Printf("messenger: react to message %d: %v", messageID, err)
		}
	})
	wg.Go(func() { s.typing(ctx, token) })
	wg.Wait()
}

type telegramClient struct {
	baseURL string
	http    *http.Client
}

var errFileGone = model.ErrFileGone

// download never puts the bot token in an error.
func (c telegramClient) download(ctx context.Context, token, fileID string) mo.Result[[]byte] {
	var file struct {
		FilePath string `json:"file_path"`
	}
	if err := c.callFor(ctx, token, "getFile", map[string]any{"file_id": fileID}, &file); err != nil {
		return mo.Err[[]byte](err)
	}
	if file.FilePath == "" {
		return mo.Errf[[]byte]("getFile: Telegram gave no file path")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/file/bot"+token+"/"+file.FilePath, nil)
	if err != nil {
		return mo.Errf[[]byte]("download: the bot token or the API URL isn't usable")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// *url.Error repeats the URL, which has the bot's token.
		return mo.Errf[[]byte]("download: request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return mo.Errf[[]byte]("%w: download: %s", errFileGone, resp.Status)
	}
	if resp.StatusCode != http.StatusOK {
		return mo.Errf[[]byte]("download: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxFileBytes+1))
	if err != nil {
		return mo.Errf[[]byte]("download: reading the file failed")
	}
	if len(data) > maxFileBytes {
		return mo.Errf[[]byte]("download: the file is too large")
	}
	return mo.Ok(data)
}

func (c telegramClient) call(ctx context.Context, token, method string, params any) error {
	return c.callFor(ctx, token, method, params, nil)
}

// callFor decodes the call's result into result, if it isn't nil.
func (c telegramClient) callFor(ctx context.Context, token, method string, params, result any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/bot"+token+"/"+method, bytes.NewReader(body))
	if err != nil {
		// This error repeats the URL too, token and all.
		return fmt.Errorf("%s: the bot token or the API URL isn't usable", method)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		// *url.Error repeats the URL, which has the bot's token.
		return fmt.Errorf("%s: request failed", method)
	}
	defer resp.Body.Close()
	var answer struct {
		OK          bool            `json:"ok"`
		Description string          `json:"description"`
		Result      json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&answer); err != nil || !answer.OK {
		err := fmt.Errorf("%s: %d %s", method, resp.StatusCode, answer.Description)
		if resp.StatusCode == http.StatusBadRequest && method == "getFile" {
			return fmt.Errorf("%w: %w", errFileGone, err)
		}
		return err
	}
	if result != nil {
		if err := json.Unmarshal(answer.Result, result); err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
	}
	return nil
}
