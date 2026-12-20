package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/samber/mo"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

// tentativeDateTools record a sharing Trip's Tentative Dates, which the Owner or the Companion pick (ADR 0017).
func (s *TripsService) tentativeDateTools() []coremodel.Tool {
	dates := `"tripId":{"type":"string"},"departDate":{"type":"string","description":"YYYY-MM-DD."},` +
		`"returnDate":{"type":"string","description":"YYYY-MM-DD."}`
	return []coremodel.Tool{{
		Name: "travel_add_tentative_date",
		Description: "Adds a Tentative Date to tripId: dates the Owner or the Companion picked, never you. They must fit the " +
			"Trip as a Fare's would. docId is its Date Doc, when made. Answers the Trip.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` + dates + `,"docId":{"type":"string"}},"required":["tripId","departDate","returnDate"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.addTentativeDate(ctx, arguments).Get()
		},
	}, {
		Name: "travel_update_tentative_date",
		Description: "Changes a Tentative Date of tripId, found by its dates: its Date Doc's docId, or its status (open, booked " +
			"once the Owner booked it, or dropped). Only the fields sent change. Answers the Trip.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` + dates + `,"docId":{"type":"string"},` +
			`"status":{"type":"string","enum":["open","booked","dropped"]}},"required":["tripId","departDate","returnDate"]}`),
		Handle: func(ctx context.Context, arguments json.RawMessage) (any, error) {
			return s.updateTentativeDate(ctx, arguments).Get()
		},
	}}
}

type tentativeDateArgs struct {
	TripID     string            `json:"tripId"`
	DepartDate string            `json:"departDate"`
	ReturnDate string            `json:"returnDate"`
	DocID      mo.Option[string] `json:"docId"`
	Status     mo.Option[string] `json:"status"`
}

func (s *TripsService) addTentativeDate(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args tentativeDateArgs
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("give tripId, departDate and returnDate, written YYYY-MM-DD"))
	}
	found := s.find(ctx, json.RawMessage(`{"id":`+strconv.Quote(args.TripID)+`}`))
	if found.IsError() {
		return mo.Err[any](found.Error())
	}
	trip := found.MustGet()
	if !trip.Sharing.Enabled {
		return mo.Err[any](errors.New("Tentative Dates are for a Trip shared with the Companion: turn its sharing on with travel_save_trip first"))
	}
	depart, back := coremodel.Day(args.DepartDate), coremodel.Day(args.ReturnDate)
	if err := datesFit(trip, depart, back); err != nil {
		return mo.Err[any](err)
	}
	if slices.ContainsFunc(trip.Sharing.TentativeDates, func(d model.TentativeDate) bool { return d.DepartDate == depart && d.ReturnDate == back }) {
		return mo.Err[any](fmt.Errorf("%s to %s is already a Tentative Date: change it with travel_update_tentative_date", depart, back))
	}
	today, err := s.core.Today(ctx)
	if err != nil {
		return mo.Err[any](err)
	}
	date := model.TentativeDate{DepartDate: depart, ReturnDate: back, Status: model.TentativeOpen, AddedOn: today}
	if docID, ok := args.DocID.Get(); ok {
		date.DocID = strings.TrimSpace(docID)
	}
	added := s.trips.AddTentativeDate(ctx, trip.ID, date)
	// Deleted, or the same dates added meanwhile.
	if errors.Is(added.Error(), coreutils.ErrNotFound) {
		return mo.Err[any](fmt.Errorf("%s to %s couldn't be added: the Trip is gone, or has them already", depart, back))
	}
	if added.IsError() {
		return mo.Err[any](added.Error())
	}
	return s.reread(ctx, trip.ID)
}

func (s *TripsService) updateTentativeDate(ctx context.Context, arguments json.RawMessage) mo.Result[any] {
	var args tentativeDateArgs
	if err := json.Unmarshal(arguments, &args); err != nil {
		return mo.Err[any](errors.New("give tripId, departDate and returnDate, written YYYY-MM-DD"))
	}
	found := s.find(ctx, json.RawMessage(`{"id":`+strconv.Quote(args.TripID)+`}`))
	if found.IsError() {
		return mo.Err[any](found.Error())
	}
	trip := found.MustGet()
	if args.DocID.IsAbsent() && args.Status.IsAbsent() {
		return mo.Err[any](errors.New("give docId, status or both"))
	}
	depart, back := coremodel.Day(args.DepartDate), coremodel.Day(args.ReturnDate)
	i := slices.IndexFunc(trip.Sharing.TentativeDates, func(d model.TentativeDate) bool { return d.DepartDate == depart && d.ReturnDate == back })
	if i < 0 {
		return mo.Err[any](fmt.Errorf("the Trip has no Tentative Date %s to %s: add it with travel_add_tentative_date", depart, back))
	}
	status := mo.None[model.TentativeDateStatus]()
	if sent, ok := args.Status.Get(); ok {
		if !slices.Contains([]model.TentativeDateStatus{model.TentativeOpen, model.TentativeBooked, model.TentativeDropped}, model.TentativeDateStatus(sent)) {
			return mo.Err[any](errors.New("status must be open, booked or dropped"))
		}
		status = mo.Some(model.TentativeDateStatus(sent))
	}
	docID := mo.None[string]()
	if sent, ok := args.DocID.Get(); ok {
		docID = mo.Some(strings.TrimSpace(sent))
	}
	date := trip.Sharing.TentativeDates[i]
	updated := s.trips.UpdateTentativeDate(ctx, trip.ID, date.DepartDate, date.ReturnDate, docID, status)
	if errors.Is(updated.Error(), coreutils.ErrNotFound) {
		return mo.Err[any](fmt.Errorf("the Trip %s, or its Tentative Date %s to %s, is gone", trip.ID, depart, back))
	}
	if updated.IsError() {
		return mo.Err[any](updated.Error())
	}
	return s.reread(ctx, trip.ID)
}

// reread answers the Trip as it is now, after an atomic update.
func (s *TripsService) reread(ctx context.Context, id string) mo.Result[any] {
	trip := s.trips.Find(ctx, id)
	if errors.Is(trip.Error(), coreutils.ErrNotFound) {
		return mo.Err[any](errors.New("there is no Trip " + id))
	}
	if trip.IsError() {
		return mo.Err[any](trip.Error())
	}
	return mo.Ok[any](toTripJSON(trip.MustGet()))
}

// datesFit takes the dates a Fare of the Trip could have.
func datesFit(trip model.Trip, depart, back coremodel.Day) error {
	if err := checkRange("departDate to returnDate", depart, back); err != nil {
		return err
	}
	if depart == back {
		return errors.New("returnDate must be after departDate")
	}
	if nights := nightsBetween(depart, back); nights < trip.Nights.Min || nights > trip.Nights.Max {
		return fmt.Errorf("%d nights is outside the Trip's %d to %d", nights, trip.Nights.Min, trip.Nights.Max)
	}
	if !slices.ContainsFunc(trip.Windows, func(w model.Window) bool { return w.From <= depart && depart <= w.To }) {
		return fmt.Errorf("it departs on %s, outside every window of the Trip", depart)
	}
	for _, a := range trip.Avoid {
		if a.From <= back && depart <= a.To {
			return fmt.Errorf("it touches %s to %s, which the Trip avoids", a.From, a.To)
		}
	}
	return nil
}
