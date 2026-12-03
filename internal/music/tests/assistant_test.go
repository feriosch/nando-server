package tests

import (
	"context"
	"testing"

	"github.com/feriosch/nando-server/internal/core/model"
)

func TestTheOwnersMessageToTheMusicBotWaitsInTheMusicTalk(t *testing.T) {
	n := newNando(t)

	n.ownerSays("music", 9001, 51, "what's that song that goes la la la?")

	talk, err := n.core.Talk(context.Background(), "music")
	if err != nil {
		t.Fatalf("Talk(music): %v", err)
	}
	if got := talk.Messages; len(got) != 1 || got[0].From != model.FromOwner ||
		got[0].Text != "what's that song that goes la la la?" || got[0].State != model.MessageWaiting {
		t.Errorf("Music Talk's messages = %+v; want the Owner's one message, waiting", got)
	}
	reactions := n.telegram.CallsTo("setMessageReaction")
	if len(reactions) != 1 || reactions[0].Token != musicBotToken {
		t.Errorf("setMessageReaction calls = %+v; want one, by the Music bot", reactions)
	}
}
