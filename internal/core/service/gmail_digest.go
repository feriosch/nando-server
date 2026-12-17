package service

import (
	"context"
	"time"

	"github.com/feriosch/nando-server/internal/core/model"
	"github.com/feriosch/nando-server/internal/core/utils"
	"github.com/samber/mo"
)

// gmailDigest is Core's daily ask for the Gmail Digest (ADR 0009): a
// Notification in the Core Assistant's chat that wakes a run, which reads the
// Owner's new mail in Gmail and answers it with the digest.
type gmailDigest struct {
	settings func(context.Context) mo.Result[model.Settings]
}

// DueNotifications returns the ask if a slot, which is in the Owner Time Zone,
// is the Gmail Digest's time.
func (p gmailDigest) DueNotifications(ctx context.Context, slot time.Time) ([]model.Notification, error) {
	settings := p.settings(ctx)
	if settings.IsError() {
		return nil, settings.Error()
	}
	digest := settings.MustGet().GmailDigest
	if !digest.Enabled || !utils.IsAt(slot, digest.Time) {
		return []model.Notification{}, nil
	}
	return []model.Notification{{
		ID:    model.NotificationID(model.CoreAssistant, "gmail-digest", model.DayOf(slot, slot.Location())),
		Title: "📬 Gmail Digest",
		Body:  "Reading your new mail…",
		Asks:  true,
	}}, nil
}
