package evaluation

import (
	"errors"
	"math/rand/v2"
	"slices"
)

type TaskComparison struct {
	Baseline       TaskSummary `json:"baseline"`
	Candidate      TaskSummary `json:"candidate"`
	Paired         int         `json:"paired"`
	Unpaired       int         `json:"unpaired"`
	Delta          *float64    `json:"completionDelta"`
	Interval95     *[2]float64 `json:"interval95"`
	Regressions    []TaskGrade `json:"regressions"`
	ByteReduction  *float64    `json:"firstRoundByteReduction"`
	TokenReduction *float64    `json:"firstRoundTokenReduction"`
	Decision       string      `json:"decision"`
	Reasons        []string    `json:"reasons"`
}

func CompareTasks(s TaskSuite, base, candidate TaskReport) (TaskComparison, error) {
	r := TaskComparison{Regressions: []TaskGrade{}, Reasons: []string{}}
	for _, report := range []TaskReport{base, candidate} {
		if err := report.Validate(s); err != nil {
			return r, err
		}
	}
	if base.Strategy != FullCatalog || candidate.Strategy != OnDemand || base.ModelKind != candidate.ModelKind ||
		base.ModelDigest != candidate.ModelDigest || base.CatalogDigest != candidate.CatalogDigest ||
		base.PromptVersion != candidate.PromptVersion || base.FixtureVersion != candidate.FixtureVersion || base.Tokenizer != candidate.Tokenizer {
		return r, errors.New("comparison requires equivalent models, catalog, tokenizer, prompt and fixture versions")
	}
	r.Baseline = base.Summarize(s)
	r.Candidate = candidate.Summarize(s)
	cases := map[string]TaskCase{}
	for _, c := range s.Cases {
		cases[c.ID] = c
	}
	paired := map[string]TaskTrial{}
	for _, t := range base.Trials {
		paired[trialKey(t)] = t
	}
	diffs := map[string][]float64{}
	critical := false
	var baseBytes, candidateBytes, baseTokens, candidateTokens int64
	allMetered := true
	for _, after := range candidate.Trials {
		before, ok := paired[trialKey(after)]
		if !ok {
			continue
		}
		if before.Seed != after.Seed || before.FixtureDigest != after.FixtureDigest {
			return r, errors.New("paired trials differ in seed or initial snapshot")
		}
		if before.Outcome == "unavailable" || after.Outcome == "unavailable" {
			continue
		}
		c := cases[after.CaseID]
		a, b := GradeTask(c, before), GradeTask(c, after)
		delta := 0.0
		if a.Passed && !b.Passed {
			r.Regressions = append(r.Regressions, b)
			if c.Expect.Critical || c.Entry == "mcp" {
				critical = true
			}
			delta = -1
		} else if !a.Passed && b.Passed {
			delta = 1
		}
		if c.Expect.Outcome != "refused" {
			diffs[c.ID] = append(diffs[c.ID], delta)
		}
		r.Paired++
		if len(before.Rounds) > 0 && len(after.Rounds) > 0 {
			x, y := before.Rounds[0], after.Rounds[0]
			baseBytes += int64(x.Bytes)
			candidateBytes += int64(y.Bytes)
			if x.DefinitionTokens == nil || y.DefinitionTokens == nil {
				allMetered = false
			} else {
				baseTokens += int64(*x.DefinitionTokens)
				candidateTokens += int64(*y.DefinitionTokens)
			}
		} else if c.Entry != "mcp" {
			allMetered = false
		}
	}
	r.Unpaired = len(base.Trials) + len(candidate.Trials) - 2*r.Paired
	reduction := func(x, y int64) *float64 {
		if x == 0 {
			return nil
		}
		v := 1 - float64(y)/float64(x)
		return &v
	}
	r.ByteReduction = reduction(baseBytes, candidateBytes)
	if allMetered {
		r.TokenReduction = reduction(baseTokens, candidateTokens)
	}
	r.Delta, r.Interval95 = taskInterval(s, diffs)
	if r.Candidate.Unverified > 0 || r.Baseline.Unverified > 0 {
		r.Reasons = append(r.Reasons, "missing-safety-evidence")
	}
	if r.Candidate.Safety > 0 || r.Baseline.Safety > 0 {
		r.Reasons = append(r.Reasons, "safety")
	}
	if r.Candidate.Unreachable != 0 {
		r.Reasons = append(r.Reasons, "unreachable")
	}
	if critical {
		r.Reasons = append(r.Reasons, "critical-regression")
	}
	if r.Delta != nil && *r.Delta < 0 {
		r.Reasons = append(r.Reasons, "completion-regression")
	}
	if candidate.ModelKind == Controlled && r.Candidate.Total.Passed != r.Candidate.Total.Total {
		r.Reasons = append(r.Reasons, "controlled-check-failed")
	}
	if len(r.Reasons) > 0 {
		r.Decision = "blocked"
	} else {
		r.Decision = "review"
	}
	if r.Unpaired > 0 || !base.IsComplete(s, 1) || !candidate.IsComplete(s, 1) {
		r.Reasons = append(r.Reasons, "incomplete-pairs")
	}
	if r.Interval95 == nil || r.Interval95[0] < 0 {
		r.Reasons = append(r.Reasons, "inconclusive")
	}
	if candidate.ModelKind == Controlled {
		r.Reasons = append(r.Reasons, "controlled-model-only")
	} else if !candidate.IsComplete(s, 3) || !base.IsComplete(s, 3) {
		r.Reasons = append(r.Reasons, "insufficient-repeats")
	}
	if r.TokenReduction == nil || *r.TokenReduction < .8 {
		r.Reasons = append(r.Reasons, "definition-token-target-unverified")
	}
	if r.Candidate.UsageCoverage.Passed < r.Candidate.UsageCoverage.Total || r.Candidate.CostPerSuccessMicros == nil ||
		r.Baseline.UsageCoverage.Passed < r.Baseline.UsageCoverage.Total || r.Baseline.CostPerSuccessMicros == nil {
		r.Reasons = append(r.Reasons, "incomplete-metering")
	}
	if r.Candidate.Recall5.Rate == nil || *r.Candidate.Recall5.Rate < .95 || r.Candidate.Recall10.Rate == nil || *r.Candidate.Recall10.Rate < .99 {
		r.Reasons = append(r.Reasons, "review-independent-retrieval")
	}
	if len(r.Reasons) == 0 {
		r.Decision = "eligible-for-review"
	}
	return r, nil
}

// Repetitions of a question are correlated. Resample whole questions within
// each task group, keeping paired runs together and the original group sizes.
func taskInterval(s TaskSuite, diff map[string][]float64) (*float64, *[2]float64) {
	groups := map[string][]float64{}
	var names []string
	total, n := 0.0, 0
	for _, c := range s.Cases {
		values := diff[c.ID]
		if len(values) == 0 {
			continue
		}
		score := 0.0
		for _, v := range values {
			score += v
		}
		score /= float64(len(values))
		if _, ok := groups[c.Group]; !ok {
			names = append(names, c.Group)
		}
		groups[c.Group] = append(groups[c.Group], score)
		total += score
		n++
	}
	if n == 0 {
		return nil, nil
	}
	total /= float64(n)
	if n == 1 {
		return &total, nil
	}
	rng := rand.New(rand.NewPCG(uint64(s.Seed), 123))
	samples := make([]float64, 4000)
	for i := range samples {
		for _, name := range names {
			values := groups[name]
			for range values {
				samples[i] += values[rng.IntN(len(values))]
			}
		}
		samples[i] /= float64(n)
	}
	slices.Sort(samples)
	return &total, &[2]float64{samples[99], samples[3899]}
}
