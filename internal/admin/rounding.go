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

// countWriterFor rounds every count for an admin who is only a guardian, as an exact or small count can point at a person.
func countWriterFor(roles []string) countWriter {
	if holdsAny(roles, []Role{RoleOperator, RoleDataSteward, RolePrivacyOfficer}) {
		return exactCount
	}
	return roundedCount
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
	Speakers, Withdrawn, Recordings, AudioStored, Corrected shownCount
	Tallies                                                 []tallyTable
	Checks                                                  []shownTally
}

func describeOverview(overview store.Overview, write countWriter) overviewPage {
	return overviewPage{
		Speakers:    write(overview.Speakers, 0),
		Withdrawn:   write(overview.Withdrawn, 0),
		Recordings:  write(overview.Recordings, overview.Seconds),
		AudioStored: write(overview.AudioStored, 0),
		Corrected:   write(overview.Corrected, 0),
		Tallies: []tallyTable{
			{"Recordings by text status", tallies(overview.ByTextStatus, write)},
			{"Recordings by variety", tallies(overview.ByVariety, write)},
			{"Recordings by scope the speaker allows", tallies(overview.ByScope, write)},
		},
		Checks: tallies(overview.Checks, write),
	}
}

func tallies(rows []store.Tally, write countWriter) []shownTally {
	shownRows := make([]shownTally, len(rows))
	for index, row := range rows {
		shownRows[index] = shownTally{row.Key, write(row.Recordings, row.Seconds)}
	}
	return shownRows
}
