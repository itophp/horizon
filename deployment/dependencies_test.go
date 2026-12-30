package deployment

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"horizon/foundation/runtime/app"
)

func TestFoundationDoesNotDependOnApplications(t *testing.T) {
	command := exec.Command("go", "list", "-deps", "-test", "./foundation/...")
	command.Dir = ".."
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("list foundation dependencies: %v\n%s", err, output)
	}
	for _, dependency := range strings.Fields(string(output)) {
		if strings.HasPrefix(dependency, "horizon/applications/") || dependency == "horizon/deployment" {
			t.Errorf("foundation depends on %s", dependency)
		}
	}
}

// The Go import graph alone cannot catch a dependency introduced in shared SQL.
func TestProjectMemoryOwnedByApplication(t *testing.T) {
	raw, err := os.ReadFile("../foundation/db/query/memory.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, term := range []string{"project_members", "project_tasks", "projects ", "'project.", "'project_task'"} {
		if strings.Contains(strings.ToLower(string(raw)), term) {
			t.Errorf("shared memory SQL refers to the project domain: %s", term)
		}
	}
	count := func(registration app.Registration) int {
		n := 0
		for _, e := range (app.CapabilityModules{Registration: registration}).Entries() {
			if strings.HasPrefix(e.Definition.Name, "memory.project.") {
				n++
			}
		}
		return n
	}
	if n := count(app.Registration{}); n != 0 {
		t.Fatalf("foundation exposes %d project memory entries without a plugin", n)
	}
	// Each of the eight operations has one public action and a private data step.
	if n := count(Register(nil)); n != 16 {
		t.Fatalf("unexpected project memory entries in deployment: %d", n)
	}
}
