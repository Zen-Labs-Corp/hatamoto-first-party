package main

import (
	"errors"
	"time"
)

// genSide is one side of the division being scheduled. The venue fields are
// the side's default venue entry, empty when it has none.
type genSide struct {
	ID                                        int64
	Name, VenueEntityID, VenueSlug, VenueName string
}

type genOptions struct {
	Double    bool
	FirstDate string // YYYY-MM-DD
	Time      string // HH:MM
	EveryDays int    // 1..60, 0 means 7
	// The venue for a home side with none of its own.
	DefaultVenueID, DefaultVenueSlug, DefaultVenueName string
}

type genMatch struct {
	Round                               int // 1-based
	Kickoff                             time.Time
	Home, Away                          genSide
	VenueEntityID, VenueSlug, VenueText string
}

type genRound struct {
	Round   int
	Date    string // YYYY-MM-DD, local
	Matches []genMatch
	Bye     string // the side sitting out, "" when none
}

const defaultEveryDays = 7

var (
	errGenDate  = errors.New("Give the first date as 2026-08-15.")
	errGenTime  = errors.New("Give the time as 14:00.")
	errGenEvery = errors.New("Days between rounds is a number from 1 to 60.")
)

// schedule turns the round robin of the sides (in the given order) into dated
// rounds. Round k kicks off k*EveryDays after the first date at the same local
// time; each date is built on its own so a clock change does not move it.
func schedule(sides []genSide, o genOptions, loc *time.Location) ([]genRound, error) {
	every := o.EveryDays
	if every == 0 {
		every = defaultEveryDays
	}
	if every < 1 || every > 60 {
		return nil, errGenEvery
	}
	first, err := time.ParseInLocation("2006-01-02", o.FirstDate, loc)
	if err != nil {
		return nil, errGenDate
	}
	clock, err := time.Parse("15:04", o.Time)
	if err != nil {
		return nil, errGenTime
	}
	plan, err := roundRobin(len(sides), o.Double)
	if err != nil {
		return nil, err
	}
	out := make([]genRound, len(plan))
	for k, rd := range plan {
		day := first.AddDate(0, 0, k*every)
		kickoff := time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, loc)
		gr := genRound{Round: k + 1, Date: day.Format("2006-01-02"), Matches: make([]genMatch, 0, len(rd.Pairs))}
		if rd.Bye >= 0 {
			gr.Bye = sides[rd.Bye].Name
		}
		for _, p := range rd.Pairs {
			home, away := sides[p.Home], sides[p.Away]
			m := genMatch{Round: k + 1, Kickoff: kickoff, Home: home, Away: away}
			switch {
			case home.VenueEntityID != "":
				m.VenueEntityID, m.VenueSlug, m.VenueText = home.VenueEntityID, home.VenueSlug, home.VenueName
			case o.DefaultVenueID != "":
				m.VenueEntityID, m.VenueSlug, m.VenueText = o.DefaultVenueID, o.DefaultVenueSlug, o.DefaultVenueName
			}
			gr.Matches = append(gr.Matches, m)
		}
		out[k] = gr
	}
	return out, nil
}
