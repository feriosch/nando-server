package model

import "time"

type HomeCardJSON struct {
	Looking bool                 `json:"looking"`
	Waiting int                  `json:"waiting"`
	Top     []TopOpportunityJSON `json:"top"`
}

type CareerScreenJSON struct {
	Waiting     []RecruiterReplyJSON `json:"waiting"` // with a Suggested Reply that isn't late, newest first
	Top         []TopOpportunityJSON `json:"top"`
	Open        int                  `json:"open"`
	LateReplies int                  `json:"lateReplies"`
}

// RecruiterReplyJSON is a Recruiter with a Suggested Reply, as the Career screen and Late Replies list them.
type RecruiterReplyJSON struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Organisation  string    `json:"organisation"`
	LastMessageAt time.Time `json:"lastMessageAt"`
	FirstLine     string    `json:"firstLine"` // of the Suggested Reply
}
