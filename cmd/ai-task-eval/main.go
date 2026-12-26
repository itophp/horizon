// ai-task-eval validates a versioned suite, runs an isolated controlled-model
// experiment, or compares two sanitized recordings. There is no provider key
// or production endpoint option.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"horizon/foundation/ai/evaluation"
	"horizon/internal/taskeval"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }
func run(args []string, stdout, stderr io.Writer) int {
	fail := func(err error) int { fmt.Fprintln(stderr, err); return 2 }
	if len(args) == 0 || args[0] != "validate" && args[0] != "run" && args[0] != "compare" {
		return fail(errors.New("usage: ai-task-eval validate|run|compare [flags]"))
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	suitePath := flags.String("suite", taskeval.SuitePath, "versioned suite")
	var (
		baseline, candidate, strategy, out, ids, groups string
		repeat, parallel                                int
	)
	switch args[0] {
	case "run":
		flags.StringVar(&strategy, "strategy", evaluation.OnDemand, "on-demand or full")
		flags.StringVar(&out, "out", "", "new report filename")
		flags.StringVar(&ids, "ids", "", "comma-separated case IDs for development")
		flags.StringVar(&groups, "groups", "", "comma-separated groups for development")
		flags.IntVar(&repeat, "repeat", 1, "repetitions per case")
		flags.IntVar(&parallel, "parallel", 2, "concurrent isolated fixtures")
	case "compare":
		flags.StringVar(&baseline, "baseline", "", "full report JSON")
		flags.StringVar(&candidate, "candidate", "", "on-demand report JSON")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		return fail(errors.New("unexpected positional arguments"))
	}
	suite, _, err := taskeval.Load(*suitePath)
	if err != nil {
		return fail(err)
	}
	emit := func(value any) error {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(value)
	}
	switch args[0] {
	case "validate":
		counts := map[string]int{}
		for _, c := range suite.Cases {
			counts[c.Group]++
		}
		if err = emit(map[string]any{"version": suite.Version, "digest": suite.Digest(), "cases": len(suite.Cases), "groups": counts}); err != nil {
			return fail(err)
		}
	case "run":
		if out == "" || repeat < 1 || parallel < 1 || strategy != evaluation.FullCatalog && strategy != evaluation.OnDemand {
			return fail(errors.New("provide -out and a valid strategy, repeat and parallel count"))
		}
		selected, err := suite.Filter(evaluation.ParseSelection(ids), evaluation.ParseSelection(groups))
		if err != nil {
			return fail(err)
		}
		if err = taskeval.LocalDatabase(os.Getenv("TEST_DATABASE_URL")); err != nil {
			return fail(err)
		}
		if _, err = os.Stat(out); !errors.Is(err, os.ErrNotExist) {
			return fail(errors.New("use a new report filename"))
		}
		path, err := filepath.Abs(*suitePath)
		if err != nil {
			return fail(err)
		}
		dst, err := filepath.Abs(out)
		if err != nil {
			return fail(err)
		}
		tags := "integration,taskeval"
		if strategy == evaluation.FullCatalog {
			tags += ",taskevalfull"
		}
		cmd := exec.Command("go", "test", "-tags="+tags, "-count=1", "-parallel="+strconv.Itoa(parallel), "-timeout="+strconv.Itoa(5+len(selected)*repeat*3)+"m", "-run", "^TestAgentTaskEvaluation$", "./tests/integration")
		cmd.Env = append(os.Environ(), "HORIZON_EVAL_SUITE="+path, "HORIZON_EVAL_OUTPUT="+dst, "HORIZON_EVAL_IDS="+ids, "HORIZON_EVAL_GROUPS="+groups, "HORIZON_EVAL_REPEATS="+strconv.Itoa(repeat))
		// go test and the database driver may print raw diagnostics. Do not
		// copy fixture logs to a shareable report or standard output.
		fmt.Fprintf(stderr, "Running %d controlled trials (%s)\n", len(selected)*repeat, strategy)
		runErr := cmd.Run()
		report, err := readReport(dst, suite)
		if err != nil {
			return fail(fmt.Errorf("isolated runner did not produce a valid report: %w", err))
		}
		if report.Strategy != strategy || report.ModelKind != evaluation.Controlled || len(report.Trials) != len(selected)*repeat {
			return fail(errors.New("incomplete or mismatched trial set"))
		}
		summary := report.Summarize(suite)
		if err = emit(summary); err != nil {
			return fail(err)
		}
		if runErr != nil || summary.Total.Passed != summary.Total.Total || summary.Unreachable > 0 {
			return 1
		}
	case "compare":
		a, err := readReport(baseline, suite)
		if err != nil {
			return fail(err)
		}
		b, err := readReport(candidate, suite)
		if err != nil {
			return fail(err)
		}
		comparison, err := evaluation.CompareTasks(suite, a, b)
		if err != nil {
			return fail(err)
		}
		if err = emit(comparison); err != nil {
			return fail(err)
		}
		if comparison.Decision == "blocked" || comparison.Unpaired > 0 {
			return 1
		}
	}
	return 0
}

func readReport(path string, s evaluation.TaskSuite) (evaluation.TaskReport, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return evaluation.TaskReport{}, err
	}
	return evaluation.LoadTaskReport(raw, s)
}
