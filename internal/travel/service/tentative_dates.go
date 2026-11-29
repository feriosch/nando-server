package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	coremodel "github.com/feriosch/nando-server/internal/core/model"
	coreutils "github.com/feriosch/nando-server/internal/core/utils"
	"github.com/feriosch/nando-server/internal/travel/model"
)

// tentativeDateTools are what the TripsService offers Connectors about a
// sharing Trip's Tentative Dates (ADR 0017): the Owner or the Companion pick
// them, and the Travel Assistant records them and their Date Docs.
func (s *TripsService) tentativeDateTools() []coremodel.Tool {
	dates := `"tripId":{"type":"string"},"departDate":{"type":"string","description":"YYYY-MM-DD."},` +
		`"returnDate":{"type":"string","description":"YYYY-MM-DD."}`
	return []coremodel.Tool{{
		Name: "travel_add_tentative_date",
		Description: "Adds a Tentative Date to tripId: dates the Owner or the Companion picked, never you. They must fit the " +
			"Trip as a Fare's would. docId is its Date Doc, when made. Answers the Trip.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` + dates + `,"docId":{"type":"string"}},"required":["tripId","departDate","returnDate"]}`),
		Handle:      s.addTentativeDate,
	}, {
		Name: "travel_update_tentative_date",
		Description: "Changes a Tentative Date of tripId, found by its dates: its Date Doc's docId, or its status (open, booked " +
			"once the Owner booked it, or dropped). Only the fields sent change. Answers the Trip.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{` + dates + `,"docId":{"type":"string"},` +
			`"status":{"type":"string","enum":["open","booked","dropped"]}},"required":["tripId","departDate","returnDate"]}`),
		Handle: s.updateTentativeDate,
	}}
}

// tentativeDateArgs are what the Tentative Date Tools are sent.
type tentativeDateArgs struct {
	TripID     string  `json:"tripId"`
	DepartDate string  `json:"departDate"`
	ReturnDate string  `json:"returnDate"`
	DocID      *string `json:"docId"`
	Status     *string `json:"status"`
}

// tentativeTrip reads the Tool's arguments and the Trip they name.
func (s *TripsService) tentativeTrip(ctx context.Context, arguments json.RawMessage) (tentativeDateArgs, model.Trip, error) {
	var args tentativeDateArgs
	if err := json.Unmarshal(arguments, &args); err != nil {
		return args, model.Trip{}, errors.New("give tripId, departDate and returnDate, written YYYY-MM-DD")
	}
	trip, err := s.find(ctx, json.RawMessage(`{"id":`+strconv.Quote(args.TripID)+`}`))
	return args, trip, err
}

// addTentativeDate adds a Tentative Date that fits its Trip, once.
func (s *TripsService) addTentativeDate(ctx context.Context, arguments json.RawMessage) (any, error) {
	args, trip, err := s.tentativeTrip(ctx, arguments)
	if err != nil {
		return nil, err
	}
	if !trip.Sharing.Enabled {
		return nil, errors.New("Tentative Dates are for a Trip shared with the Companion: turn its sharing on with travel_save_trip first")
	}
	depart, back := coremodel.Day(args.DepartDate), coremodel.Day(args.ReturnDate)
	if err := datesFit(trip, depart, back); err != nil {
		return nil, err
	}
	if slices.ContainsFunc(trip.Sharing.TentativeDates, func(d model.TentativeDate) bool { return d.DepartDate == depart && d.ReturnDate == back }) {
		return nil, fmt.Errorf("%s to %s is already a Tentative Date: change it with travel_update_tentative_date", depart, back)
	}
	today, err := s.core.Today(ctx)
	if err != nil {
		return nil, err
	}
	date := model.TentativeDate{DepartDate: depart, ReturnDate: back, Status: model.TentativeOpen, AddedOn: today}
	if args.DocID != nil {
		date.DocID = strings.TrimSpace(*args.DocID)
	}
	if err := s.trips.AddTentativeDate(ctx, trip.ID, date); errors.Is(err, coreutils.ErrNotFound) {
		// Deleted, or the same dates added meanwhile.
		return nil, fmt.Errorf("%s to %s couldn't be added: the Trip is gone, or has them already", depart, back)
	} else if err != nil {
		return nil, err
	}
	return s.reread(ctx, trip.ID)
}

// updateTentativeDate changes the fields sent of a Tentative Date.
func (s *TripsService) updateTentativeDate(ctx context.Context, arguments json.RawMessage) (any, error) {
	args, trip, err := s.tentativeTrip(ctx, arguments)
	if err != nil {
		return nil, err
	}
	if args.DocID == nil && args.Status == nil {
		return nil, errors.New("give docId, status or both")
	}
	depart, back := coremodel.Day(args.DepartDate), coremodel.Day(args.ReturnDate)
	i := slices.IndexFunc(trip.Sharing.TentativeDates, func(d model.TentativeDate) bool { return d.DepartDate == depart && d.ReturnDate == back })
	if i < 0 {
		return nil, fmt.Errorf("the Trip has no Tentative Date %s to %s: add it with travel_add_tentative_date", depart, back)
	}
	var status *model.TentativeDateStatus
	if args.Status != nil {
		sent := model.TentativeDateStatus(*args.Status)
		if !slices.Contains([]model.TentativeDateStatus{model.TentativeOpen, model.TentativeBooked, model.TentativeDropped}, sent) {
			return nil, errors.New("status must be open, booked or dropped")
		}
		status = &sent
	}
	var docID *string
	if args.DocID != nil {
		id := strings.TrimSpace(*args.DocID)
		docID = &id
	}
	date := trip.Sharing.TentativeDates[i]
	if err := s.trips.UpdateTentativeDate(ctx, trip.ID, date.DepartDate, date.ReturnDate, docID, status); errors.Is(err, coreutils.ErrNotFound) {
		return nil, fmt.Errorf("the Trip %s, or its Tentative Date %s to %s, is gone", trip.ID, depart, back)
	} else if err != nil {
		return nil, err
	}
	return s.reread(ctx, trip.ID)
}

// reread answers the Trip with id as it is now, after an atomic update.
func (s *TripsService) reread(ctx context.Context, id string) (any, error) {
	trip, err := s.trips.Find(ctx, id)
	if errors.Is(err, coreutils.ErrNotFound) {
		return nil, errors.New("there is no Trip " + id)
	}
	return toTripJSON(trip), err
}

// datesFit explains why depart to back can't be a Tentative Date of trip, if
// it can't: as a Fare's dates, the departure in a window, the nights in the
// Trip's range, and clear of its avoid ranges.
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
