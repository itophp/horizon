package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

func TestProjectProgress(t *testing.T) {
	for _, tc := range []struct {
		name                           string
		nested, verbose, quiet, detail bool
	}{
		{"direct", false, false, false, true},
		{"nested", true, false, false, false},
		{"verbose", true, true, false, true},
		{"quiet", false, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			p := project{out: output{stdout: &stdout, stderr: &stderr, quiet: tc.quiet, verbose: tc.verbose}}
			task := sequence(
				projectStep{"frontend", func(p project) error {
					if strings.Contains(stderr.String(), "[1/2] frontend") != tc.detail {
						t.Fatalf("unexpected progress before first step: %q", stderr.String())
					}
					fmt.Fprintln(p.out.stdout, "frontend output")
					return nil
				}},
				projectStep{"backend", func(p project) error {
					fmt.Fprintln(p.out.stdout, "backend output")
					return nil
				}},
			)
			p.tasks = map[string]projectTask{"build": task}
			if tc.nested {
				if err := p.runTasks(nil, "build"); err != nil {
					t.Fatal(err)
				}
			} else if err := p.runTask(task, "build", nil, ""); err != nil {
				t.Fatal(err)
			}
			if stdout.String() != "frontend output\nbackend output\n" {
				t.Fatalf("unexpected stdout: %q", stdout.String())
			}
			got := stderr.String()
			if (got == "") != tc.quiet || strings.Contains(got, "[2/2] backend (") != tc.detail || !tc.quiet && !strings.Contains(got, "build (") {
				t.Fatalf("unexpected progress: %q", got)
			}
		})
	}
}

func TestProjectFailurePreservesChildExit(t *testing.T) {
	if os.Getenv("HORIZON_TEST_FAILING_CHILD") == "1" {
		fmt.Fprintln(os.Stdout, "child output")
		fmt.Fprintln(os.Stderr, "compiler error")
		os.Exit(23)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	p := project{
		root: t.TempDir(), env: &localEnvironment{},
		out: output{stdout: &stdout, stderr: &stderr, verbose: true},
		tasks: map[string]projectTask{
			"build": sequence(
				projectStep{"compile", func(p project) error {
					cmd := p.command("", binary, "-test.run=^TestProjectFailurePreservesChildExit$", "--", "private-argument")
					cmd.Env = append(cmd.Env, "HORIZON_TEST_FAILING_CHILD=1")
					return runChild(cmd)
				}},
				projectStep{"package", func(project) error { t.Fatal("ran after compile failed"); return nil }},
			),
		},
	}
	task := fixed(func(p project) error { return p.runTasks(nil, "build") })
	err = p.runTask(task, "ci-fast", nil, "")
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 23 {
		t.Fatalf("lost child exit status: %v", err)
	}
	if !strings.Contains(stdout.String(), "child output") || !strings.Contains(stderr.String(), "compiler error") {
		t.Fatalf("lost child output: %q, %q", stdout.String(), stderr.String())
	}
	if !strings.Contains(err.Error(), "[1/2] compile failed after") ||
		!strings.Contains(err.Error(), "./horizon-cli build") ||
		strings.Count(err.Error(), "Retry:") != 1 ||
		strings.Contains(stderr.String()+err.Error(), "private-argument") {
		t.Fatalf("unexpected failure: %v, stderr: %q", err, stderr.String())
	}
}

func TestProjectCIForwardsArgumentsOnlyToFinalTask(t *testing.T) {
	var stdout, stderr bytes.Buffer
	p := project{
		env: &localEnvironment{}, tasks: make(map[string]projectTask),
		out: output{stdout: &stdout, stderr: &stderr, verbose: true},
	}
	t.Setenv("E2E_ARGS", "")
	args := []string{"--grep", "private-pattern"}
	fail := errors.New("test failure")
	for _, name := range []string{"ci-fast", "test-integration", "test-webmcp-e2e", "test-e2e"} {
		p.tasks[name] = projectTask{acceptArgs: name == "test-e2e", run: func(_ project, got []string) error {
			if name == "test-e2e" {
				if !slices.Equal(got, args) {
					t.Fatalf("lost arguments: %q", got)
				}
				return fail
			}
			if len(got) != 0 {
				t.Fatalf("unexpected arguments to %s: %q", name, got)
			}
			return nil
		}}
	}
	err := p.runTask(projectTasks["ci"], "ci", args, "")
	if !errors.Is(err, fail) || !strings.Contains(err.Error(), "[4/4] test-e2e") ||
		strings.Contains(err.Error(), "Retry:") || strings.Contains(stderr.String()+err.Error(), "private-pattern") {
		t.Fatalf("unexpected error: %v, stderr: %q", err, stderr.String())
	}
}
