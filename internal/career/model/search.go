package model

type SearchJSON struct {
	Recruiters    []FoundRecruiterJSON `json:"recruiters"`
	Companies     []CompanyRefJSON     `json:"companies"`
	Opportunities []OpportunityJSON    `json:"opportunities"`
}

// FoundRecruiterJSON has the Recruiter's Conversations, so that a chat can reach a Suggested Reply.
type FoundRecruiterJSON struct {
	RecruiterJSON
	Conversations []FoundConversationJSON `json:"conversations"`
	Opportunities []OpportunityJSON       `json:"opportunities"` // none for a Lead
}

type FoundConversationJSON struct {
	ID                string `json:"id"`
	HasSuggestedReply bool   `json:"hasSuggestedReply"`
}
