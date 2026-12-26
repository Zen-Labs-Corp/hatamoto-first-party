package main

import (
	"slices"
	"sort"
	"strconv"
	"strings"
)

// pointsRules are the points and tie-breakers of one competition.
type pointsRules struct {
	Win, Draw, Loss, Forfeit int
	Bonus                    bool
	TieBreakers              []string
}

type standSide struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// standResult is one played match with its current result.
type standResult struct {
	Home, Away           int64
	HomeScore            *int
	AwayScore            *int
	Outcome              string // home, draw or away; "" derives it from the scores
	ForfeitSide          string // home or away
	HomeBonus, AwayBonus int
}

type standDeduction struct {
	SideID int64
	Points int
	Reason string
	Month  string // short month name in the site zone
}

type standRow struct {
	Pos                  int
	SideID               int64
	Team                 string
	P, W, D, L, F, A, GD int
	Bonus                int
	Deducted             int
	Pts                  int
}

// outcomeOf returns home, draw or away, or "" when the match has no result.
func (r standResult) outcomeOf() string {
	if r.HomeScore != nil && r.AwayScore != nil {
		switch {
		case *r.HomeScore > *r.AwayScore:
			return "home"
		case *r.HomeScore < *r.AwayScore:
			return "away"
		}
		return "draw"
	}
	switch r.Outcome {
	case "home", "draw", "away":
		return r.Outcome
	}
	return ""
}

// accumulate counts the results between the given sides; no deductions.
func accumulate(rules pointsRules, sides []standSide, res []standResult) map[int64]*standRow {
	rows := make(map[int64]*standRow, len(sides))
	for _, s := range sides {
		rows[s.ID] = &standRow{SideID: s.ID, Team: s.Name}
	}
	for _, r := range res {
		h, a := rows[r.Home], rows[r.Away]
		if h == nil || a == nil {
			continue
		}
		out := r.outcomeOf()
		switch r.ForfeitSide {
		case "home":
			out = "away"
		case "away":
			out = "home"
		}
		if out == "" {
			continue
		}
		h.P++
		a.P++
		if r.HomeScore != nil && r.AwayScore != nil {
			h.F += *r.HomeScore
			h.A += *r.AwayScore
			a.F += *r.AwayScore
			a.A += *r.HomeScore
		}
		switch out {
		case "home":
			h.W++
			a.L++
			h.Pts += rules.Win
			a.Pts += rules.Loss
		case "away":
			a.W++
			h.L++
			a.Pts += rules.Win
			h.Pts += rules.Loss
		default:
			h.D++
			a.D++
			h.Pts += rules.Draw
			a.Pts += rules.Draw
		}
		switch r.ForfeitSide {
		case "home":
			h.Pts += rules.Forfeit - rules.Loss
		case "away":
			a.Pts += rules.Forfeit - rules.Loss
		}
		if rules.Bonus {
			h.Bonus += r.HomeBonus
			a.Bonus += r.AwayBonus
			h.Pts += r.HomeBonus
			a.Pts += r.AwayBonus
		}
	}
	return rows
}

// computeTable orders the sides by points and the competition's tie-breakers.
func computeTable(rules pointsRules, sides []standSide, res []standResult, ded []standDeduction) []standRow {
	acc := accumulate(rules, sides, res)
	for _, d := range ded {
		if row := acc[d.SideID]; row != nil {
			row.Deducted += d.Points
			row.Pts -= d.Points
		}
	}
	rows := make([]standRow, 0, len(sides))
	for _, s := range sides {
		row := acc[s.ID]
		row.GD = row.F - row.A
		rows = append(rows, *row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Pts > rows[j].Pts })
	var breakers []string
	for _, b := range rules.TieBreakers {
		switch b {
		case "difference", "scored", "wins", "head_to_head":
			breakers = append(breakers, b)
		}
	}
	var out []standRow
	for i := 0; i < len(rows); {
		j := i
		for j < len(rows) && rows[j].Pts == rows[i].Pts {
			j++
		}
		out = append(out, refine(rules, rows[i:j], res, breakers)...)
		i = j
	}
	for i := range out {
		out[i].Pos = i + 1
	}
	return out
}

// refine orders a group that is level on everything compared so far.
func refine(rules pointsRules, group []standRow, res []standResult, breakers []string) []standRow {
	group = slices.Clone(group)
	if len(group) < 2 {
		return group
	}
	if len(breakers) == 0 {
		sort.SliceStable(group, func(i, j int) bool {
			a, b := strings.ToLower(group[i].Team), strings.ToLower(group[j].Team)
			if a != b {
				return a < b
			}
			return group[i].SideID < group[j].SideID
		})
		return group
	}
	key := func(row standRow) int { return 0 }
	switch breakers[0] {
	case "difference":
		key = func(row standRow) int { return row.GD }
	case "scored":
		key = func(row standRow) int { return row.F }
	case "wins":
		key = func(row standRow) int { return row.W }
	case "head_to_head":
		members := make([]standSide, len(group))
		for i, row := range group {
			members[i] = standSide{ID: row.SideID, Name: row.Team}
		}
		mini := accumulate(rules, members, res)
		key = func(row standRow) int { return mini[row.SideID].Pts }
	}
	sort.SliceStable(group, func(i, j int) bool { return key(group[i]) > key(group[j]) })
	var out []standRow
	for i := 0; i < len(group); {
		j := i
		for j < len(group) && key(group[j]) == key(group[i]) {
			j++
		}
		out = append(out, refine(rules, group[i:j], res, breakers[1:])...)
		i = j
	}
	return out
}

// deductionLines are the notes printed under a table.
func deductionLines(sides []standSide, ded []standDeduction) []string {
	names := make(map[int64]string, len(sides))
	for _, s := range sides {
		names[s.ID] = s.Name
	}
	var lines []string
	for _, d := range ded {
		name, ok := names[d.SideID]
		if !ok {
			continue
		}
		unit := " points"
		if d.Points == 1 {
			unit = " point"
		}
		line := name + ": " + strconv.Itoa(d.Points) + unit + " deducted"
		if d.Reason != "" {
			line += ", " + d.Reason
		}
		if d.Month != "" {
			line += " (" + d.Month + ")"
		}
		lines = append(lines, line+".")
	}
	return lines
}
