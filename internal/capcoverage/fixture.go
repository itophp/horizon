package capcoverage

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

const FixtureVersion = "channels-v1"

type Expectation struct {
	Admin    string `json:"admin"`
	Reader   string `json:"reader"`
	Reason   string `json:"reason"`
	Contract string `json:"-"`
}
type Fixture map[string]Expectation

func ReadFixture(src io.Reader) (Fixture, error) {
	f := Fixture{}
	scan := bufio.NewScanner(src)
	for n := 1; scan.Scan(); n++ {
		line := scan.Text()
		if strings.HasPrefix(line, "#") {
			continue
		}
		v := strings.Split(line, "\t")
		if len(v) != 5 || !strings.Contains(v[0], "@") || v[3] == "" || len(v[4]) != 64 || f[v[0]].Contract != "" {
			return nil, fmt.Errorf("invalid %s row %d", FixtureVersion, n)
		}
		for _, set := range v[1:3] {
			if !slices.Contains([]string{"-", "W", "A", "WA", "AM", "WAM"}, set) {
				return nil, fmt.Errorf("invalid channel set on row %d", n)
			}
		}
		f[v[0]] = Expectation{v[1], v[2], v[3], v[4]}
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	if len(f) == 0 {
		return nil, fmt.Errorf("empty %s", FixtureVersion)
	}
	return f, nil
}
func (f Fixture) Expected(reader bool, channel string) map[string]bool {
	out := map[string]bool{}
	for ref, expect := range f {
		entries := expect.Admin
		if reader {
			entries = expect.Reader
		}
		if strings.Contains(entries, channel) {
			out[ref] = true
		}
	}
	return out
}

func (r *Report) CheckFixture(f Fixture) {
	remaining := maps.Clone(f)
	for i := range r.Actions {
		a := &r.Actions[i]
		e, ok := f[a.Ref]
		switch {
		case !ok:
			r.Fail(r.Fixture, a.Ref, "missing_expectation")
		case e.Contract != a.Contract:
			r.Fail(r.Fixture, a.Ref, "contract_review_required")
		default:
			a.Expected = &e
			for _, set := range []string{e.Admin, e.Reader} {
				if strings.Contains(set, "W") && !slices.Contains(a.Selected, "human-ui") ||
					strings.Contains(set, "A") && (!slices.Contains(a.Selected, "agent") || (slices.Contains(a.Restrictions, "protected_output") && !slices.Contains(a.Restrictions, "secure_form"))) ||
					strings.Contains(set, "M") && (slices.Contains(a.Restrictions, "secure_form") || slices.Contains(a.Restrictions, "session-required")) {
					r.Fail(r.Fixture, a.Ref, "ineligible_source")
					break
				}
			}
		}
		delete(remaining, a.Ref)
	}
	for _, ref := range slices.Sorted(maps.Keys(remaining)) {
		r.Fail(r.Fixture, ref, "missing_version")
	}
}
