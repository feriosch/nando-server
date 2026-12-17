// Package utils holds helpers the Calories Module's layers share.
package utils

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/samber/mo"
)

const (
	MaxNameLength  = 100
	MaxKcal        = 10000
	MaxServings    = 100
	MaxEmojiLength = 8 // code points, enough for a family or a flag
	MaxTagLength   = 30
	MaxTags        = 20
)

// CheckName also trims name.
func CheckName(field, name string) mo.Result[string] {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength {
		return mo.Errf[string]("%s must be 1 to 100 characters", field)
	}
	return mo.Ok(name)
}

func CheckKcal(field string, kcal mo.Option[int]) mo.Result[int] {
	value, ok := kcal.Get()
	if !ok || value < 0 || value > MaxKcal {
		return mo.Errf[int]("%s must be a whole number from 0 to 10000", field)
	}
	return mo.Ok(value)
}

// CheckDailyLimit doesn't take 0, as it is a Day's ceiling.
func CheckDailyLimit(field string, kcal mo.Option[int]) mo.Result[int] {
	value, ok := kcal.Get()
	if !ok || value < 1 || value > MaxKcal {
		return mo.Errf[int]("%s must be a whole number from 1 to 10000", field)
	}
	return mo.Ok(value)
}

func CheckServings(servings int) error {
	if servings < 1 || servings > MaxServings {
		return errors.New("servings must be a whole number from 1 to 100")
	}
	return nil
}

// CheckOptional also trims s, and returns "" if it is None or blank. max is in characters.
func CheckOptional(field string, s mo.Option[string], max int) mo.Result[string] {
	value := strings.TrimSpace(s.OrEmpty())
	if utf8.RuneCountInString(value) > max {
		return mo.Errf[string]("%s must be at most %d characters, or null", field, max)
	}
	return mo.Ok(value)
}

// CheckTags also trims the Meal Tags and drops repeats.
func CheckTags(tags []string) mo.Result[[]string] {
	checked := []string{}
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || utf8.RuneCountInString(tag) > MaxTagLength {
			return mo.Errf[[]string]("each tag must be 1 to 30 characters")
		}
		if !slices.Contains(checked, tag) {
			checked = append(checked, tag)
		}
	}
	if len(checked) > MaxTags {
		return mo.Errf[[]string]("a Meal can have at most 20 tags")
	}
	return mo.Ok(checked)
}
