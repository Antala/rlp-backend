package admin

import (
	"strconv"

	"github.com/Antala/rlp-backend/internal/store"
)

// visibility is how much of a count a guardian-only admin sees.
type visibility int

const (
	shown visibility = iota
	// small is a count from 1 to 4, shown as "fewer than 5".
	small
	// withheld is a count hidden only so that a small one cannot be worked out by subtraction.
	withheld
)

func suppressCount(count int) visibility {
	if count >= 1 && count <= 4 {
		return small
	}
	return shown
}

// suppressBreakdown hides the small cells of a breakdown whose cells sum to a total shown on the page.
// Where exactly one cell is small, it also hides the next-smallest non-zero cell, the first of a tie,
// and reports that the total must be hidden too when no other non-zero cell is left.
func suppressBreakdown(counts []int) ([]visibility, bool) {
	visibilities := make([]visibility, len(counts))
	smallCells := 0
	for index, count := range counts {
		visibilities[index] = suppressCount(count)
		if visibilities[index] == small {
			smallCells++
		}
	}
	if smallCells != 1 {
		return visibilities, false
	}

	next := -1
	others := 0
	for index, count := range counts {
		if count == 0 || visibilities[index] == small {
			continue
		}
		others++
		if next == -1 || count < counts[next] {
			next = index
		}
	}
	if next == -1 {
		return visibilities, false
	}
	visibilities[next] = withheld
	return visibilities, others == 1
}

// shownCount is a count and its hours as the page writes them.
type shownCount struct {
	Count string
	Hours string
}

func showCount(count int, seconds float64, visibility visibility) shownCount {
	switch visibility {
	case small:
		return shownCount{Count: "fewer than 5", Hours: "hidden"}
	case withheld:
		return shownCount{Count: "hidden", Hours: "hidden"}
	default:
		return shownCount{Count: strconv.Itoa(count), Hours: hours(seconds)}
	}
}

type shownTally struct {
	Key string
	shownCount
}

type tallyTable struct {
	Caption string
	Rows    []shownTally
}

// overviewPage is the overview as one admin may see it.
type overviewPage struct {
	Speakers, Withdrawn, Recordings, AudioStored, Corrected shownCount
	Tallies                                                 []tallyTable
	Checks                                                  []shownTally
}

// describeOverview writes every count exactly, or, when hideSmall is set, with small counts hidden as suppressBreakdown and suppressCount decide.
func describeOverview(overview store.Overview, hideSmall bool) overviewPage {
	visibilityOf := suppressCount
	if !hideSmall {
		visibilityOf = func(int) visibility { return shown }
	}
	byTextStatus, hideTotalForStatus := breakdown(overview.ByTextStatus, hideSmall)
	byVariety, hideTotalForVariety := breakdown(overview.ByVariety, hideSmall)
	recordings := visibilityOf(overview.Recordings)
	if hideTotalForStatus || hideTotalForVariety {
		recordings = withheld
	}

	return overviewPage{
		Speakers:    showCount(overview.Speakers, 0, visibilityOf(overview.Speakers)),
		Withdrawn:   showCount(overview.Withdrawn, 0, visibilityOf(overview.Withdrawn)),
		Recordings:  showCount(overview.Recordings, overview.Seconds, recordings),
		AudioStored: showCount(overview.AudioStored, 0, visibilityOf(overview.AudioStored)),
		Corrected:   showCount(overview.Corrected, 0, visibilityOf(overview.Corrected)),
		Tallies: []tallyTable{
			{"Recordings by text status", byTextStatus},
			{"Recordings by variety", byVariety},
			// A recording counts under each scope its speaker allows, so the cells do not sum to the total and small ones alone are hidden.
			{"Recordings by scope the speaker allows", tallies(overview.ByScope, visibilityOf)},
		},
		Checks: tallies(overview.Checks, visibilityOf),
	}
}

// breakdown shows a breakdown that sums to the recordings total, and reports whether that total must be hidden.
func breakdown(rows []store.Tally, hideSmall bool) ([]shownTally, bool) {
	if !hideSmall {
		return tallies(rows, func(int) visibility { return shown }), false
	}
	counts := make([]int, len(rows))
	for index, row := range rows {
		counts[index] = row.Recordings
	}
	visibilities, hideTotal := suppressBreakdown(counts)
	shownRows := make([]shownTally, len(rows))
	for index, row := range rows {
		shownRows[index] = shownTally{row.Key, showCount(row.Recordings, row.Seconds, visibilities[index])}
	}
	return shownRows, hideTotal
}

func tallies(rows []store.Tally, visibilityOf func(int) visibility) []shownTally {
	shownRows := make([]shownTally, len(rows))
	for index, row := range rows {
		shownRows[index] = shownTally{row.Key, showCount(row.Recordings, row.Seconds, visibilityOf(row.Recordings))}
	}
	return shownRows
}
