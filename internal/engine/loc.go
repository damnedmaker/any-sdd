package engine

import "github.com/szymonrychu/any-sdd/internal/sdd"

// estimate returns the lines changed for base plus the options of ds, the
// decisions of one spec: the chosen option of a decided question, the smallest
// to the largest of an open one, each with the follow-ups under that option.
// Retired questions, own answers and locked branches add nothing, nor does an
// option without estimate. Nil when neither base nor any option is estimated.
func estimate(base *int, ds []sdd.Decision) *sdd.LOCRange {
	estimated := base != nil
	roots := []sdd.Decision{}
	kids := map[int64][]sdd.Decision{}
	for _, d := range ds {
		if d.Retired() {
			continue
		}
		for i := range d.OptionLOC {
			estimated = estimated || d.LOC(i) != nil
		}
		if d.Parent == 0 {
			roots = append(roots, d)
		} else {
			kids[d.Parent] = append(kids[d.Parent], d)
		}
	}
	if !estimated {
		return nil
	}
	// follow-ups are reached from roots only, so a loop in the rows is never walked
	var sum func([]sdd.Decision, int) sdd.LOCRange
	option := func(d sdd.Decision, i int) sdd.LOCRange {
		var under []sdd.Decision
		for _, k := range kids[d.ID] {
			if k.ParentOption == d.OptionIDs[i] {
				under = append(under, k)
			}
		}
		n := 0
		if v := d.LOC(i); v != nil {
			n = *v
		}
		return sum(under, n)
	}
	sum = func(qs []sdd.Decision, n int) sdd.LOCRange {
		total := sdd.LOCRange{Min: n, Max: n}
		for _, d := range qs {
			var r sdd.LOCRange
			switch {
			case d.Chosen >= 0:
				r = option(d, d.Chosen)
			case d.Answer == "":
				r = option(d, 0)
				for i := 1; i < len(d.Options); i++ {
					o := option(d, i)
					r = sdd.LOCRange{Min: min(r.Min, o.Min), Max: max(r.Max, o.Max)}
				}
			}
			total.Min += r.Min
			total.Max += r.Max
		}
		return total
	}
	n := 0
	if base != nil {
		n = *base
	}
	total := sum(roots, n)
	return &total
}
