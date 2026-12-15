package admin

import (
	"math"
	"strconv"

	"github.com/Antala/rlp-backend/internal/store"
)

// shownCount is a count and its hours as the page writes them.
type shownCount struct {
	Count string
	Hours string
}

// countWriter writes a count and its hours as one admin may see them.
type countWriter func(count int, seconds float64) shownCount

// overviewFor shows an admin who is only a guardian the totals alone, each rounded,
// as an exact or small count, or a breakdown, can point at a person.
func overviewFor(roles []string, overview store.Overview) overviewPage {
	if holdsAny(roles, []Role{RoleOperator, RoleDataSteward, RolePrivacyOfficer}) {
		return describeOverview(overview)
	}
	return describeTotals(overview)
}

func exactCount(count int, seconds float64) shownCount {
	return shownCount{Count: strconv.Itoa(count), Hours: hours(seconds)}
}

// roundedCount writes a count rounded to the nearest 5 and its hours to the nearest whole hour,
// or a count from 1 to 4 as "fewer than 5" with its hours hidden, so a small group is never shown as 0.
func roundedCount(count int, seconds float64) shownCount {
	if count >= 1 && count <= 4 {
		return shownCount{Count: "fewer than 5", Hours: "hidden"}
	}
	return shownCount{
		Count: strconv.Itoa((count + 2) / 5 * 5),
		Hours: strconv.FormatFloat(math.Round(seconds/3600), 'f', -1, 64),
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
	Totals []shownTally
	// Breakdown is nil for an admin who may see the totals only.
	Breakdown *breakdown
}

type breakdown struct {
	Tallies   []tallyTable
	Checks    []shownTally
	Corrected string
}

func totals(overview store.Overview, write countWriter) []shownTally {
	recordings := write(overview.Recordings, overview.Seconds)
	return []shownTally{
		{"Speakers", write(overview.Speakers, 0)},
		{"Withdrawn", write(overview.Withdrawn, 0)},
		{"Recordings", recordings},
		{"With audio received", write(overview.AudioStored, 0)},
		{"Hours", shownCount{Count: recordings.Hours}},
	}
}

func describeOverview(overview store.Overview) overviewPage {
	return overviewPage{
		Totals: totals(overview, exactCount),
		Breakdown: &breakdown{
			Tallies: []tallyTable{
				{"Recordings by text status", tallies(overview.ByTextStatus)},
				{"Recordings by variety", tallies(overview.ByVariety)},
				{"Recordings by scope the speaker allows", tallies(overview.ByScope)},
			},
			Checks:    tallies(overview.Checks),
			Corrected: strconv.Itoa(overview.Corrected),
		},
	}
}

func describeTotals(overview store.Overview) overviewPage {
	checks := 0
	for _, verdict := range overview.Checks {
		checks += verdict.Recordings
	}
	return overviewPage{Totals: append(totals(overview, roundedCount), shownTally{"Checks", roundedCount(checks, 0)})}
}

func tallies(rows []store.Tally) []shownTally {
	shownRows := make([]shownTally, len(rows))
	for index, row := range rows {
		shownRows[index] = shownTally{row.Key, exactCount(row.Recordings, row.Seconds)}
	}
	return shownRows
}
