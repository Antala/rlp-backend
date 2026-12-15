package admin

import "testing"

func TestRoundedCount(t *testing.T) {
	cases := []struct {
		count   int
		seconds float64
		want    shownCount
	}{
		{0, 0, shownCount{"0", "0"}},
		{1, 1800, shownCount{"fewer than 5", "hidden"}},
		{4, 7200, shownCount{"fewer than 5", "hidden"}},
		{5, 5400, shownCount{"5", "2"}},
		{7, 5399, shownCount{"5", "1"}},
		{8, 0, shownCount{"10", "0"}},
		{12, 0, shownCount{"10", "0"}},
		{13, 0, shownCount{"15", "0"}},
	}
	for _, test := range cases {
		got := roundedCount(test.count, test.seconds)

		if got != test.want {
			t.Errorf("roundedCount(%d, %v) = %v; want %v", test.count, test.seconds, got, test.want)
		}
	}
}
