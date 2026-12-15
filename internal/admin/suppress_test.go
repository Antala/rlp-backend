package admin

import (
	"slices"
	"testing"
)

func TestSuppressBreakdown(t *testing.T) {
	cases := []struct {
		name      string
		counts    []int
		want      []visibility
		hideTotal bool
	}{
		{"nothing small", []int{5, 9}, []visibility{shown, shown}, false},
		{"zero stays shown", []int{0, 9, 7}, []visibility{shown, shown, shown}, false},
		{"one small hides the next smallest", []int{9, 2, 6, 7}, []visibility{shown, small, withheld, shown}, false},
		{"a tie hides the first", []int{1, 6, 6}, []visibility{small, withheld, shown}, false},
		{"zeros are not the next smallest", []int{0, 3, 8, 9}, []visibility{shown, small, withheld, shown}, false},
		{"one other cell hides the total", []int{0, 3, 8}, []visibility{shown, small, withheld}, true},
		{"two small need no more", []int{2, 3, 9}, []visibility{small, small, shown}, false},
		{"a small cell alone is the total", []int{0, 3}, []visibility{shown, small}, false},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			got, hideTotal := suppressBreakdown(test.counts)

			if !slices.Equal(got, test.want) || hideTotal != test.hideTotal {
				t.Errorf("got %v, hide total %v; want %v, %v", got, hideTotal, test.want, test.hideTotal)
			}
		})
	}
}
