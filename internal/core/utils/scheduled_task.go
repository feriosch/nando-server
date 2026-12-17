package utils

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Trigger is a cloud scheduled task's API trigger, as pasted from claude.ai (ADR 0006).
type Trigger struct {
	URL, Token string
	Env        string // their variables' prefix, such as WORD_REQUESTS_TRIGGER
}

// Queue is the work a scheduled task's runs do, such as Word Requests.
type Queue interface {
	// AnyClaimable is about work never claimed, or whose claim lapsed with claims left.
	AnyClaimable(ctx context.Context, now time.Time) (bool, error)
	// AnyClaimed is about work a run holds at now.
	AnyClaimed(ctx context.Context, now time.Time) (bool, error)
}

// FireRecord is when a scheduled task was last woken, and when its runs were last active. It is in the
// database because every instance of Nando wakes the same one.
type FireRecord interface {
	// ClaimFire is false while ClaimFireFilter blocks the fire. Of instances claiming at once, only one gets it.
	ClaimFire(ctx context.Context, now, startingSince, activeSince time.Time) (bool, error)
	// ReleaseFire forgets a fire that started no run, but not a later one.
	ReleaseFire(ctx context.Context, firedAt time.Time) error
	// RecordWorking is for a run that claimed or finished some work.
	RecordWorking(ctx context.Context, now time.Time) error
	// RecordStopped is for a run that found nothing left to claim.
	RecordStopped(ctx context.Context, now time.Time) error
}

// ScheduledTask wakes Claude while its Queue has work waiting (ADR 0006); see info.md for when it does.
type ScheduledTask struct {
	fires   FireRecord
	queue   Queue
	trigger Trigger
	client  *http.Client
	now     func() time.Time
}

// NewScheduledTask never fires if trigger's URL or token is empty or can't be used.
func NewScheduledTask(fires FireRecord, queue Queue, trigger Trigger, now func() time.Time) *ScheduledTask {
	trigger.URL, trigger.Token = checkTrigger(trigger)
	return &ScheduledTask{
		fires:   fires,
		queue:   queue,
		trigger: trigger,
		client:  &http.Client{Timeout: 10 * time.Second},
		now:     now,
	}
}

// checkTrigger trims the URL and token, or returns both empty if they can't be used, logging why once, at startup.
// Neither set is fine, as in local development.
func checkTrigger(trigger Trigger) (string, string) {
	triggerURL, triggerToken := strings.TrimSpace(trigger.URL), strings.TrimSpace(trigger.Token)
	unusable := func(why string) (string, string) {
		log.Printf("%s, so Claude is never woken: store the scheduled task's API trigger again", why)
		return "", ""
	}
	switch {
	case triggerURL == "" && triggerToken == "":
		return "", ""
	case triggerToken == "":
		return unusable(trigger.Env + "_TOKEN is empty")
	case triggerURL == "":
		return unusable(trigger.Env + "_URL is empty")
	case strings.ContainsFunc(triggerToken, unicode.IsControl):
		return unusable(trigger.Env + "_TOKEN has control characters, such as pasted arrow keys")
	}
	u, err := url.Parse(triggerURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
		strings.ContainsFunc(triggerURL, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return unusable(trigger.Env + "_URL isn't a URL")
	}
	return triggerURL, triggerToken
}

// startingFor is how long a fire is in flight before its run claims any work. A run that never starts, such as
// when the Owner's usage has run out, stops blocking after it.
const startingFor = 10 * time.Minute

// betweenWorkFor is how long after its last work a run may still claim more.
const betweenWorkFor = 2 * time.Minute

// Wake fires the trigger if work waits and no run is starting or working. It only logs an error: waking Claude
// never fails what was asked for.
func (s *ScheduledTask) Wake(ctx context.Context) {
	// The caller may leave: its context ending mustn't cancel a fire already claimed.
	ctx = context.WithoutCancel(ctx)
	if err := s.WakeAtTick(ctx); err != nil {
		log.Printf("wake the scheduled task: %v", err)
	}
}

func (s *ScheduledTask) CanFire() bool {
	return s.trigger.URL != "" && s.trigger.Token != ""
}

// WakeAtTick is Wake returning database errors, so the tick is retried. A trigger that fails is only logged, as
// the next tick fires again.
func (s *ScheduledTask) WakeAtTick(ctx context.Context) error {
	if s.trigger.URL == "" || s.trigger.Token == "" {
		return nil
	}
	now := s.now()
	// Asked first, as nothing waiting is the usual answer at a tick.
	if waiting, err := s.queue.AnyClaimable(ctx, now); err != nil || !waiting {
		return err
	}
	if claimed, err := s.queue.AnyClaimed(ctx, now); err != nil || claimed {
		return err
	}
	claimed, err := s.fires.ClaimFire(ctx, now, now.Add(-startingFor), now.Add(-betweenWorkFor))
	if err != nil || !claimed {
		return err
	}
	if err := s.fire(ctx); err != nil {
		log.Printf("fire the scheduled task's trigger: %v", err)
		// No run is coming, so the next ask or tick tries again.
		return s.fires.ReleaseFire(ctx, now)
	}
	return nil
}

// RunWorking records that a run claimed or finished some work. It only logs an error.
func (s *ScheduledTask) RunWorking(ctx context.Context) {
	if err := s.fires.RecordWorking(ctx, s.now()); err != nil {
		log.Printf("record that a run is working: %v", err)
	}
}

// RunStopped records that a run found nothing left to claim. It only logs an error.
func (s *ScheduledTask) RunStopped(ctx context.Context) {
	if err := s.fires.RecordStopped(ctx, s.now()); err != nil {
		log.Printf("record that a run stopped: %v", err)
	}
}

func (s *ScheduledTask) fire(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.trigger.URL, strings.NewReader("{}"))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.trigger.Token)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("anthropic-beta", "experimental-cc-routine-2026-04-01")
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		// 429 is the trigger's limit, 30 fires an hour.
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("%s: %s", resp.Status, body)
	}
	var fired struct {
		SessionURL string `json:"claude_code_session_url"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&fired)
	if fired.SessionURL != "" {
		log.Printf("woke the scheduled task: %s", fired.SessionURL)
	}
	return nil
}

// LastFireID is the _id of the only document in a Module's scheduled_task collection.
const LastFireID = "last_fire"

// Never stands in for a time not recorded yet.
var Never = time.Unix(0, 0).UTC()

// ClaimFireFilter matches while a fire may be claimed. With no document yet, ClaimFire inserts the first.
func ClaimFireFilter(startingSince, activeSince time.Time) bson.D {
	return ClaimFireFilterFor(LastFireID, startingSince, activeSince)
}

// ClaimFireFilterFor is for a collection with a document per scheduled task, such as the Messenger's.
func ClaimFireFilterFor(id string, startingSince, activeSince time.Time) bson.D {
	firedAt := bson.D{{Key: "$ifNull", Value: bson.A{"$firedAt", Never}}}
	activeAt := bson.D{{Key: "$ifNull", Value: bson.A{"$activeAt", Never}}}
	endedAt := bson.D{{Key: "$ifNull", Value: bson.A{"$endedAt", Never}}}
	return bson.D{
		{Key: "_id", Value: id},
		{Key: "$expr", Value: bson.D{{Key: "$and", Value: bson.A{
			// No fire in flight: the last is old, or a run worked or stopped since.
			bson.D{{Key: "$or", Value: bson.A{
				bson.D{{Key: "$lte", Value: bson.A{firedAt, startingSince}}},
				bson.D{{Key: "$gte", Value: bson.A{activeAt, firedAt}}},
				bson.D{{Key: "$gte", Value: bson.A{endedAt, firedAt}}},
			}}},
			// No run between pieces of work: none worked lately, or it stopped since.
			bson.D{{Key: "$or", Value: bson.A{
				bson.D{{Key: "$lte", Value: bson.A{activeAt, activeSince}}},
				bson.D{{Key: "$gte", Value: bson.A{endedAt, activeAt}}},
			}}},
		}}}},
	}
}
