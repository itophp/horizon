// ai-component-eval compares authorized recordings without uploading their contents.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"horizon/foundation/ai/evaluation"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("ai-component-eval", flag.ContinueOnError)
	flags.SetOutput(stderr)
	suitePath := flags.String("suite", "", "versioned evaluation suite")
	baselinePath := flags.String("baseline", "", "baseline recording JSON")
	candidatePath := flags.String("candidate", "", "candidate recording JSON")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	var suite evaluation.ComponentSuite
	var baseline, candidate evaluation.ComponentRecording
	for _, input := range []struct {
		path string
		dest any
	}{{*suitePath, &suite}, {*baselinePath, &baseline}, {*candidatePath, &candidate}} {
		if input.path == "" {
			flags.Usage()
			return 2
		}
		raw, err := os.ReadFile(input.path)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		if err := json.Unmarshal(raw, input.dest); err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", input.path, err)
			return 2
		}
	}
	report, err := evaluation.CompareComponents(suite, baseline, candidate)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	encoder := json.NewEncoder(stdout)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(report); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if report.Regressions != 0 {
		return 1
	}
	return 0
}
