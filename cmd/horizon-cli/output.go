package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"
)

type output struct {
	stdout, stderr                     io.Writer
	json, quiet, verbose, color, piped bool
}

func terminalOutput() output {
	tty := term.IsTerminal(int(os.Stdout.Fd()))
	return output{
		stdout: os.Stdout, stderr: os.Stderr, piped: !tty,
		color: tty && term.IsTerminal(int(os.Stderr.Fd())) && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb",
	}
}

func (o *output) option(arg string) bool {
	switch arg {
	case "--json":
		o.json, o.color = true, false
	case "-v", "--verbose":
		o.verbose = true
	case "-q", "--quiet":
		o.quiet = true
	case "--no-color":
		o.color = false
	default:
		return false
	}
	return true
}

func (o output) style(code, text string) string {
	if !o.color {
		return text
	}
	return "\033[" + code + "m" + text + "\033[0m"
}

func (o output) progress(format string, args ...any) {
	if !o.quiet && !o.json {
		fmt.Fprintf(o.stderr, format+"\n", args...)
	}
}

func (o output) success(format string, args ...any) {
	o.progress(o.style("32", "✓")+" "+format, args...)
}

func (o output) writeJSON(v any) error {
	encoder := json.NewEncoder(o.stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(v)
}

func printJSON(v any) error {
	return terminalOutput().writeJSON(v)
}

func (o output) commands(names []string) error {
	if o.json || o.piped {
		return o.writeJSON(names)
	}
	groups := make(map[string][]string)
	for _, name := range names {
		group := "Development"
		switch {
		case name == "start", name == "stop", name == "status", name == "logs", name == "env":
			continue
		case strings.HasPrefix(name, "test"), strings.HasPrefix(name, "ci"):
			group = "Tests & CI"
		case strings.HasPrefix(name, "check"), name == "lint", name == "typecheck", strings.HasPrefix(name, "format"):
			group = "Quality"
		case strings.HasPrefix(name, "generate"), strings.HasPrefix(name, "build"):
			group = "Generate & build"
		}
		groups[group] = append(groups[group], name)
	}
	fmt.Fprintln(o.stdout, o.style("1", "Services"), "\n  start  stop  status  logs  env")
	fmt.Fprintln(o.stdout, o.style("1", "Contracts"), "\n  capability  workflow  graph  application  page  catalog  search  refs  validate  plugin")
	for _, group := range []string{"Development", "Generate & build", "Quality", "Tests & CI"} {
		fmt.Fprintln(o.stdout, o.style("1", group))
		for chunk := range slices.Chunk(groups[group], 4) {
			fmt.Fprintln(o.stdout, " ", strings.Join(chunk, "  "))
		}
	}
	return nil
}

func (o output) serviceTable(states []serviceState, elapsed time.Duration, action string) error {
	if o.json || o.piped {
		return o.writeJSON(states)
	}
	t := tabwriter.NewWriter(o.stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(t, "SERVICE\tPROCESS\tHTTP\tPID\tUPTIME\tADDRESS")
	running, ready, unknown := 0, 0, 0
	for _, s := range states {
		pid, uptime, address, httpState := "-", "-", "-", "-"
		if s.PID != 0 {
			running++
			pid = fmt.Sprint(s.PID)
			if !s.started.IsZero() {
				uptime = time.Since(s.started).Truncate(time.Second).String()
			}
			if s.address == "" {
				httpState = "Unknown"
				unknown++
			} else {
				address = "http://" + s.address
				httpState = s.http
				if httpState == "Ready" {
					ready++
				}
			}
		}
		fmt.Fprintf(t, "%s\t%s\t%s\t%s\t%s\t%s\n", s.Service, s.Status, httpState, pid, uptime, address)
	}
	if err := t.Flush(); err != nil {
		return err
	}
	if !o.quiet {
		fmt.Fprintf(o.stdout, "\n%d running · %d HTTP ready", running, ready)
		if unknown > 0 {
			fmt.Fprintf(o.stdout, " · %d unknown", unknown)
		}
		if action != "status" {
			fmt.Fprintf(o.stdout, " · %s took %s", action, elapsed.Round(time.Millisecond))
		}
		fmt.Fprintln(o.stdout)
		if unknown > 0 {
			fmt.Fprintln(o.stdout, o.style("33", "Launch address not recorded. HTTP and uptime will appear after the next restart."))
		}
		fmt.Fprintln(o.stdout, o.style("90", "Logs   ./horizon-cli logs -f"))
		if running > 0 {
			fmt.Fprintln(o.stdout, o.style("90", "Stop   ./horizon-cli stop"))
		}
	}
	return nil
}

func (o output) checkLine(c envCheck) string {
	labels := map[string]string{"go": "Go", "node": "Node.js", "postgresql": "PostgreSQL", "redis": "Redis", "api_address": "API address", "watcher": "API watcher", "web_port": "Web port", "web_dependencies": "Web dependencies"}
	mark, detail := o.style("32", "✓"), c.Status
	switch {
	case c.Status == "ok":
		detail = c.detail
	case !c.Required:
		mark, detail = o.style("33", "○"), c.Status+" (optional)"
		if c.Status == "unavailable" {
			detail += " · " + c.Hint
		}
	default:
		mark, detail = o.style("31", "✗"), c.Hint
	}
	return fmt.Sprintf("%s %-18s %s", mark, labels[c.Name], detail)
}
