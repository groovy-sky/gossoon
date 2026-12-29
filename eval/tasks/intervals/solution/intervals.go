package intervals

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
)

type Interval struct {
	Start int
	End   int
}

func Merge(in []Interval) ([]Interval, error) {
	for _, iv := range in {
		if iv.Start > iv.End {
			return nil, fmt.Errorf("invalid interval [%d, %d]", iv.Start, iv.End)
		}
	}
	if len(in) == 0 {
		return []Interval{}, nil
	}
	sorted := make([]Interval, len(in))
	copy(sorted, in)
	slices.SortFunc(sorted, func(a, b Interval) int {
		if d := cmp.Compare(a.Start, b.Start); d != 0 {
			return d
		}
		return cmp.Compare(a.End, b.End)
	})
	out := []Interval{sorted[0]}
	for _, iv := range sorted[1:] {
		last := &out[len(out)-1]
		if iv.Start <= last.End {
			if iv.End > last.End {
				last.End = iv.End
			}
		} else {
			out = append(out, iv)
		}
	}
	return out, nil
}

func Insert(existing []Interval, added Interval) ([]Interval, error) {
	if added.Start > added.End {
		return nil, fmt.Errorf("invalid interval [%d, %d]", added.Start, added.End)
	}
	combined := make([]Interval, 0, len(existing)+1)
	combined = append(combined, existing...)
	combined = append(combined, added)
	return Merge(combined)
}

func Contains(merged []Interval, point int) bool {
	idx := sort.Search(len(merged), func(i int) bool {
		return merged[i].End >= point
	})
	return idx < len(merged) && merged[idx].Start <= point && point <= merged[idx].End
}
