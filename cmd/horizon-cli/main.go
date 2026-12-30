// Command horizon-cli inspects contracts, manages local services, and runs project tasks.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
)

const usage = `Horizon CLI · Local development and project tools

Services
  start [all|frontend|backend] [--timeout 2m] [--json]
  stop|status [all|frontend|backend] [--json]
  logs [all|frontend|backend] [-f|--follow] [--tail N] [--previous] [--json]
  env check [all|frontend|backend] [--json]
  env configure

` + contractUsage + `

Project
  init [--repo <url-or-path>] [directory]
  commands [--json]
  scaffold plan --spec file [--out file] | apply --plan file | verify --plan file [--evidence file]
  check-capability-coverage [--json]
  check-change-scope [--staged | --base <ref>] [--allow-foundation]
  test-e2e|ci [Playwright arguments...]
  test-e2e-changed [--dry-run]

Output
  -v, --verbose   Include startup logs and task details
  -q, --quiet     Omit progress, keep results and errors
  --no-color      Turn off CLI colors (also respects NO_COLOR)
  --json          Machine output for services, environment, logs, contracts and commands

Service and environment results use JSON when piped. Logs use JSON Lines with --json.
Use global options before project tasks that forward arguments.
Use page schema to inspect the page contract and versioned layout props.
Start runs Vite and the reloading Go API in the background using the development database.
Service state and logs live in .local/horizon-cli/.`

const contractUsage = `Contracts
  capability|workflow|graph|application|page|catalog [filters] [--fields names | --full]
  search <query> [--fields names | --full]
  refs capability:<name[@version]>
  <type> get <id[@version]>                JSON definition (page IDs use app/page)
  capability get <name@version> [--input] [--output] [--policy]
  workflow get <name@version> [--steps]
  <type> schema [id[@version]]             JSON Schema and optional definition
  plugin [schema id@version] [--json]
  validate workflow <file> [--json]

  Lists, search and refs use --table in a terminal and --json when piped.
  Use --jsonl for one complete record per line. --full includes definitions (JSON or JSONL).
  Combine filters with AND. Use --search text (substring) or --id id (exact).
  Capability filters include --domain name, --layer name, --risk level, --read-only.
  --fields keeps kind,id,version. Add title,description,route,tags or capability
  fields domain,layer,risk,readOnly,executor,authorization,permission,approval.

  horizon-cli capability --search project.create --fields layer,executor --jsonl
  horizon-cli capability --id project.create --fields layer,executor --jsonl
  horizon-cli workflow get project-create@1.0.0 --steps`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "horizon-cli:", redact(err.Error()))
		var childExit *exec.ExitError
		if errors.As(err, &childExit) && childExit.ExitCode() > 0 {
			os.Exit(childExit.ExitCode())
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	out := terminalOutput()
	var listFormats []string
	for len(args) > 0 {
		if args[0] == "--jsonl" || args[0] == "--table" {
			listFormats = append(listFormats, args[0])
		} else if !out.option(args[0]) {
			break
		}
		args = args[1:]
	}
	if len(args) == 0 || slices.Contains([]string{"help", "-h", "--help"}, args[0]) {
		fmt.Println(usage)
		fmt.Println("\nProject commands:", strings.Join(projectCommandNames(projectTasks), ", "))
		return nil
	}
	name, rest := args[0], args[1:]
	if len(listFormats) > 0 {
		if !discoveryCommand(name) {
			return fmt.Errorf("%s is only available for contract lists, search and refs", listFormats[0])
		}
		rest = append(rest, listFormats...)
	}
	if name == "_supervise" {
		return supervise(rest)
	}
	if name == "_watch-api" {
		return watchBackend()
	}
	if name == "init" {
		return initProject(rest)
	}
	if task, ok := projectTasks[name]; ok {
		// Playwright and other pass-through commands own their flags.
		if !task.acceptArgs {
			rest = slices.DeleteFunc(rest, out.option)
		}
		if out.json && name != "check-capability-coverage" {
			return fmt.Errorf("%s streams tool output and does not support --json", name)
		}
		return runProjectTask(task, name, rest, out)
	}
	switch name {
	case "commands", "env", "start", "stop", "status", "logs":
		rest = slices.DeleteFunc(rest, out.option)
		if out.piped && !out.verbose && name != "logs" {
			out.quiet = true
		}
		if len(rest) == 1 && (rest[0] == "--help" || rest[0] == "-h") {
			fmt.Println(usage)
			return nil
		}
	default:
		// Only consume the shared JSON flag. Search terms can look like flags.
		rest = slices.DeleteFunc(rest, func(s string) bool { return s == "--json" && out.option(s) })
	}
	switch name {
	case "commands":
		if len(rest) != 0 {
			return fmt.Errorf("usage: horizon-cli commands [--json]")
		}
		return out.commands(projectCommandNames(projectTasks))
	case "plugin":
		return inspectPlugins(rest)
	case "env":
		return environmentCommand(rest, out)
	case "logs":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		return logsCommand(ctx, rest, out)
	case "start", "stop", "status":
		return services(context.Background(), name, rest, out)
	default:
		return inspect(name, rest, out)
	}
}
