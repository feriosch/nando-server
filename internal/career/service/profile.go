package service

import (
	"context"
	"encoding/json"

	"github.com/samber/mo"

	"github.com/feriosch/nando-server/internal/career/model"
	coremodel "github.com/feriosch/nando-server/internal/core/model"
)

// ProfileService serves the only way to read or write the Career Profile: the app never shows it.
type ProfileService struct {
	profile model.ProfileRepository
}

func NewProfile(profile model.ProfileRepository) *ProfileService {
	return &ProfileService{profile: profile}
}

func (s *ProfileService) Tools() []coremodel.Tool {
	return []coremodel.Tool{{
		Name: "career_get_profile",
		Description: "The Career Profile: what Claude knows about the Owner's working life, to judge Opportunities and write Suggested Replies, " +
			"such as their resumes, current situation, what they are looking for and their deal-breakers. " +
			"One Markdown document, empty until it is first saved. Answers {\"markdown\"}.",
		InputSchema: json.RawMessage(`{"type":"object"}`),
		ReadOnly:    true,
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.getTool(ctx, arguments).Get()
		},
	}, {
		Name: "career_save_profile",
		Description: "Replaces the whole Career Profile with markdown: read it with career_get_profile first and send it back changed. " +
			"Keep only what was taken from files the Owner shares, never the files. Answers {\"markdown\"}.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"markdown":{"type":"string"}},"required":["markdown"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.saveTool(ctx, arguments).Get()
		},
	}}
}

func (s *ProfileService) getTool(ctx context.Context, _ json.RawMessage) mo.Result[any] {
	markdown, err := s.profile.Find(ctx).Get()
	if err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](model.ProfileJSON{Markdown: markdown})
}

func (s *ProfileService) saveTool(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args model.ProfileJSON
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](err)
	}
	if err := s.profile.Save(ctx, args.Markdown).Error(); err != nil {
		return mo.Err[any](err)
	}
	return mo.Ok[any](args)
}
