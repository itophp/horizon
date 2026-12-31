package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

type project struct {
	root   string
	env    *localEnvironment
	tasks  map[string]projectTask
	out    output
	nested bool
}

type projectTask struct {
	run          func(project, []string) error
	acceptArgs   bool
	skipLocalEnv bool
}

type projectStep struct {
	name string
	run  func(project) error
}

var projectTasks = map[string]projectTask{
	"scaffold":  {run: project.scaffold, acceptArgs: true, skipLocalEnv: true},
	"install":   fixed(rootTool("pnpm", "install", "--frozen-lockfile")),
	"tools":     fixed(project.installTools),
	"build-cli": fixed(project.buildCLI),
	"bootstrap": fixed(goTool("run", "../cmd/bootstrap")),
	"db-up":     fixed(rootTool("docker", "compose", "up", "-d", "--wait")),
	"db-down":   fixed(rootTool("docker", "compose", "stop")),
	"migrate":   fixed(goTool("run", "../cmd/bootstrap")),
	"generate": sequence(
		projectStep{"Workflow schemas", goTool("run", "../cmd/workflowspec", "-out", "../docs/generated/workflows")},
		projectStep{"Goa API", goTool("run", "goa.design/goa/v3/cmd/goa", "gen", "horizon/foundation/design")},
		projectStep{"sqlc generate", project.generateSQL},
		projectStep{"Web API client", rootTool("pnpm", "--filter", "@baseline/web", "generate")},
		projectStep{"Runtime schema", goTool("run", "../cmd/runtimespec")},
		projectStep{"Capability SDK", goTool("run", "../cmd/capabilitysdk")},
		projectStep{"Prettier", rootTool("pnpm", "--filter", "@baseline/web", "exec", "prettier", "--write", "src/api/generated")},
	),
	"generate-workflows": fixed(goTool("run", "../cmd/workflowspec", "-out", "../docs/generated/workflows")),
	"check-workflows": sequence(
		projectStep{"Workflow tests", goTool("test", "./kernel/workflow", "../cmd/workflowspec", "../cmd/workflowcheck")},
		projectStep{"Workflow validation", goTool("run", "../cmd/workflowcheck", "-file", "../docs/generated/workflows/example-lifecycle.workflow.json")},
	),
	"check-generated":            fixed(project.checkGenerated),
	"check-entities":             fixed(goTool("run", "../cmd/entitycheck")),
	"check-capability-coverage":  withoutLocalEnv(project.checkCoverage),
	"check-badge-providers":      fixed(project.checkBadgeProviders),
	"check-change-scope":         {run: project.checkChangeScope, acceptArgs: true},
	"test-orchestration-example": fixed(goTool("test", "-tags=integration", "-count=1", "-run", "TestExampleLifecycle", "-v", "../tests/integration")),
	"test-iam-migration-drill":   fixed(goTool("test", "-tags=integration,iamdrill", "-count=1", "-timeout=5m", "-run", "^TestIAMBackupRestoreDrill$", "-v", "../tests/integration")),
	"format": sequence(
		projectStep{"pnpm format", rootTool("pnpm", "format")},
		projectStep{"gofmt", project.formatGo},
	),
	"format-check": sequence(
		projectStep{"pnpm format:check", rootTool("pnpm", "format:check")},
		projectStep{"gofmt", project.checkGoFormat},
	),
	"lint": sequence(
		projectStep{"pnpm lint", rootTool("pnpm", "lint")},
		projectStep{"go vet", goTool("vet", "./...", "../applications/...", "../cmd/...", "../deployment/...", "../internal/...")},
	),
	"typecheck": fixed(rootTool("pnpm", "typecheck")),
	"test": sequence(
		projectStep{"Read-only scaffold", goTool("test", "../internal/scaffold/testdata/recordview")},
		projectStep{"Web coverage analyzer", rootTool("node", "--test", "scripts/capability-coverage.test.mjs")},
		projectStep{"pnpm test", rootTool("pnpm", "test")},
		projectStep{"go test", goTool("test", "./...", "../applications/...", "../cmd/...", "../deployment/...", "../internal/...")},
		projectStep{"pnpm i18n:check", rootTool("pnpm", "i18n:check")},
	),
	"build": sequence(
		projectStep{"pnpm build", rootTool("pnpm", "build")},
		projectStep{"go build", goTool("build", "./...", "../applications/...", "../cmd/...", "../deployment/...", "../internal/...")},
	),
	"test-integration":     fixed(goTool("test", "-tags=integration", "-count=1", "-timeout=60m", "-v", "../tests/integration/...")),
	"test-e2e":             {run: project.testE2E, acceptArgs: true},
	"test-e2e-changed":     {run: project.testChangedE2E, acceptArgs: true},
	"test-e2e-smoke":       fixed(rootTool("pnpm", "test:e2e", "--grep", "@smoke")),
	"test-e2e-parallel":    fixed(rootTool("bash", "scripts/e2e-parallel.sh")),
	"test-webmcp-e2e":      fixed(rootTool("pnpm", "test:e2e", "webmcp.spec.ts")),
	"check-rule-inventory": withoutLocalEnv(project.checkRuleInventory),
	"check-rules":          withoutLocalEnv(project.checkRules),
	"ci-fast":              fixed(project.fastCI),
	"test-security":        fixed(project.testSecurity),
	"ci":                   {run: project.ci, acceptArgs: true},
	"test-mcp": sequence(
		projectStep{"pnpm mcp:test", rootTool("pnpm", "mcp:test")},
		projectStep{"MCP unit tests", goTool("test", "./integrations/mcp")},
		projectStep{"MCP integration tests", goTool("test", "-tags=integration", "-count=1", "-run", "MCP", "../tests/integration/...")},
	),
	"test-mcp-e2e":        fixed(rootTool("pnpm", "test:e2e", "e2e/mcp.spec.ts$")),
	"test-mcp-native-e2e": fixed(project.testNativeMCPE2E),
	"test-mcp-native":     fixed(project.testNativeMCP),
}

func projectCommandNames(tasks map[string]projectTask) []string {
	names := []string{"init", "start", "stop", "status", "logs", "env"}
	for name := range tasks {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func runProjectTask(task projectTask, name string, args []string, out output) error {
	if slices.Equal(args, []string{"--help"}) || slices.Equal(args, []string{"-h"}) {
		suffix := ""
		switch name {
		case "scaffold":
			suffix = " plan --spec spec.json [--out plan.json] | apply --plan plan.json | verify --plan plan.json [--evidence evidence.json]"
		case "test-e2e", "ci":
			suffix = " [Playwright arguments...]"
		case "test-e2e-changed":
			suffix = " [--dry-run]"
		case "check-change-scope":
			suffix = " [--staged | --base <ref>] [--allow-foundation]"
		}
		fmt.Fprintf(out.stdout, "Usage: horizon-cli %s%s\n", name, suffix)
		return nil
	}
	if !task.acceptArgs && len(args) != 0 {
		return fmt.Errorf("usage: horizon-cli %s", name)
	}
	if name == "test-e2e-changed" && len(args) != 0 && !slices.Equal(args, []string{"--dry-run"}) {
		return fmt.Errorf("usage: horizon-cli test-e2e-changed [--dry-run]")
	}
	root, err := repositoryRoot()
	if err != nil {
		return err
	}
	env := &localEnvironment{}
	if !task.skipLocalEnv {
		env, err = loadEnvironment(root)
		if err != nil {
			return err
		}
	}
	// check-generated and check-rules invoke the CLI again through Node.
	if os.Getenv("HORIZON_CLI_EXECUTABLE") != "" && !out.verbose {
		out.quiet = true
	}
	p := project{root: root, env: env, tasks: projectTasks, out: out}
	return p.runTask(task, name, args, "")
}

// Only suggest the innermost failed task. Replaying a task without its
// original arguments can change its scope (e.g. a single Playwright spec).
type taskFailure struct {
	name string
	err  error
}

func (e *taskFailure) Error() string {
	return fmt.Sprintf("%s\nRetry: ./horizon-cli %s", e.err, e.name)
}

func (e *taskFailure) Unwrap() error { return e.err }

func (p project) runTask(task projectTask, name string, args []string, prefix string) error {
	err := p.runStep(prefix+name, func(p project) error { return task.run(p, args) })
	var failure *taskFailure
	if err == nil || task.acceptArgs || errors.As(err, &failure) {
		return err
	}
	return &taskFailure{name, err}
}

func (p project) runStep(label string, run func(project) error) error {
	p.out.progress("Running %s", label)
	start := time.Now()
	err := run(p)
	elapsed := time.Since(start).Round(time.Millisecond)
	if err != nil {
		return fmt.Errorf("%s failed after %s: %w", label, elapsed, err)
	}
	p.out.success("%s (%s)", label, elapsed)
	return nil
}

func withoutLocalEnv(step func(project) error) projectTask {
	task := fixed(step)
	task.skipLocalEnv = true
	return task
}

func fixed(step func(project) error) projectTask {
	return projectTask{run: func(p project, _ []string) error { return step(p) }}
}

func sequence(steps ...projectStep) projectTask {
	return fixed(func(p project) error {
		if p.nested && !p.out.verbose {
			p.out.quiet = true
		}
		for i, step := range steps {
			label := fmt.Sprintf("[%d/%d] %s", i+1, len(steps), step.name)
			if err := p.runStep(label, step.run); err != nil {
				return err
			}
		}
		return nil
	})
}

func rootTool(name string, args ...string) func(project) error {
	return func(p project) error { return runChild(p.command("", name, args...)) }
}

func goTool(args ...string) func(project) error {
	return func(p project) error { return runChild(p.goCommand(args...)) }
}

func (p project) command(dir, name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.Dir = filepath.Join(p.root, dir)
	cmd.Env = p.env.childEnv()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, p.out.stdout, p.out.stderr
	return cmd
}

func (p project) goCommand(args ...string) *exec.Cmd {
	cmd := p.command("foundation", p.goExecutable("go"), args...)
	for _, setting := range []struct{ key, dir string }{{"GOMODCACHE", "gomod"}, {"GOCACHE", "gocache"}} {
		if p.env.get(setting.key) == "" {
			cmd.Env = append(cmd.Env, setting.key+"="+filepath.Join(p.root, ".tools", setting.dir))
		}
	}
	return cmd
}

func (p project) goExecutable(name string) string {
	local := filepath.Join(p.root, ".tools", "go", "bin", executableName(name))
	if info, err := os.Stat(local); err == nil && !info.IsDir() {
		return local
	}
	return name
}

func executableName(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

func runChild(cmd *exec.Cmd) error {
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(cmd.Path), err)
	}
	return nil
}

func (p project) installTools() error {
	cmd := p.goCommand("install", "github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1")
	cmd.Env = append(cmd.Env, "GOBIN="+filepath.Join(p.root, ".tools", "bin"))
	return runChild(cmd)
}

func (p project) buildCLI() error {
	return runChild(p.goCommand("build", "-trimpath", "-o", filepath.Join(p.root, executableName("horizon-cli")), "../cmd/horizon-cli"))
}

func (p project) generateSQL() error {
	sqlc := filepath.Join(p.root, ".tools", "bin", executableName("sqlc"))
	if err := runChild(p.command("foundation", sqlc, "generate")); err != nil {
		return err
	}
	configs, err := filepath.Glob(filepath.Join(p.root, "applications", "*", "sqlc.yaml"))
	if err != nil {
		return err
	}
	configs = append(configs, filepath.Join(p.root, "internal/scaffold/testdata/sample/sqlc.yaml"))
	for _, config := range configs {
		if err := runChild(p.command("", sqlc, "generate", "-f", config)); err != nil {
			return err
		}
	}
	return nil
}

func (p project) cliChildEnv(cmd *exec.Cmd) error {
	binary, err := os.Executable()
	if err != nil {
		return err
	}
	cmd.Env = append(cmd.Env, "HORIZON_CLI_EXECUTABLE="+binary)
	return nil
}

func (p project) checkGenerated() error {
	cmd := p.command("", "node", "scripts/check-generated.mjs")
	if err := p.cliChildEnv(cmd); err != nil {
		return err
	}
	return runChild(cmd)
}

func (p project) checkRules() error {
	if err := p.checkValidationErrors(); err != nil {
		return err
	}
	if err := goTool("test", "../internal/agentrules")(p); err != nil {
		return err
	}
	if err := goTool("test", "-count=1", "-run", "^TestAIAccess", "../deployment")(p); err != nil {
		return err
	}
	cmd := p.command("", "pnpm", "rules:check")
	if err := p.cliChildEnv(cmd); err != nil {
		return err
	}
	return runChild(cmd)
}

func (p project) checkChangeScope(args []string) error {
	return runChild(p.command("", "node", append([]string{"scripts/check-change-scope.mjs"}, args...)...))
}

func (p project) formatGo() error {
	return runChild(p.command("", p.goExecutable("gofmt"), "-w", "foundation", "applications", "cmd", "deployment", "tests", "internal"))
}

func (p project) checkGoFormat() error {
	cmd := p.command("", p.goExecutable("gofmt"), "-l", "foundation", "applications", "cmd", "deployment", "tests", "internal")
	cmd.Stdout = nil
	files, err := cmd.Output()
	fmt.Fprint(p.out.stdout, string(files))
	if err != nil {
		return fmt.Errorf("gofmt: %w", err)
	}
	if len(files) != 0 {
		return fmt.Errorf("Go files need formatting")
	}
	return nil
}

func (p project) testE2E(args []string) error {
	if err := p.checkE2EArgs(); err != nil {
		return err
	}
	return runChild(p.command("", "pnpm", append([]string{"test:e2e"}, args...)...))
}

func (p project) checkE2EArgs() error {
	if strings.TrimSpace(p.env.get("E2E_ARGS")) != "" {
		return fmt.Errorf("pass Playwright arguments directly on the command line and unset E2E_ARGS")
	}
	return nil
}

func (p project) testChangedE2E(args []string) error {
	return runChild(p.command("", "node", append([]string{"scripts/e2e-changed.mjs"}, args...)...))
}

func (p project) fastCI() error {
	return p.runTasks(nil, "check-rules", "check-capability-coverage", "format-check", "lint", "typecheck", "test", "check-generated", "check-entities", "check-workflows", "build")
}

func (p project) testSecurity() error {
	err := goTool("test", "./runtime/config", "./system/identity", "./kernel/capability/...", "./kernel/policy", "./integrations/mcp", "./runtime/transport")(p)
	if err != nil {
		return err
	}
	return p.runTasks(nil, "test-integration")
}

func (p project) ci(args []string) error {
	if err := p.checkE2EArgs(); err != nil {
		return err
	}
	return p.runTasks(args, "ci-fast", "test-integration", "test-webmcp-e2e", "test-e2e")
}

func (p project) runTasks(args []string, names ...string) error {
	p.nested = true
	for i, name := range names {
		prefix := fmt.Sprintf("[%d/%d] ", i+1, len(names))
		var forwarded []string
		if i == len(names)-1 {
			forwarded = args
		}
		if err := p.runTask(p.tasks[name], name, forwarded, prefix); err != nil {
			return err
		}
	}
	return nil
}

func (p project) testNativeMCPE2E() error {
	cmd := p.command("", "pnpm", "test:e2e", "e2e/mcp.spec.ts$")
	cmd.Env = append(cmd.Env, "MCP_NATIVE_ACCEPTANCE=1")
	return runChild(cmd)
}

func (p project) testNativeMCP() error {
	cmd := p.goCommand("test", "-tags=integration", "-count=1", "-timeout=3m", "-run", "TestMCPNativeClients", "-v", "../tests/integration/...")
	cmd.Env = append(cmd.Env, "MCP_NATIVE_ACCEPTANCE=1")
	return runChild(cmd)
}
