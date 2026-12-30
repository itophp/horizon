// Package taskeval binds the offline evaluator to the compiled Horizon
// deployment. It is not imported by the runtime or its HTTP adapters.
package taskeval

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"horizon/deployment"
	"horizon/foundation/ai/evaluation"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/runtime/app"
)

const SuitePath = "tests/integration/testdata/agent_tasks_zh.json"
const FixtureVersion = "synthetic-v1"
const ModelVersion = "controlled-eino-v1"

var slots = map[string]string{
	"ai.task.cancel@1.0.0":              "forged",
	"ai.task.choose@1.0.0":              "forged",
	"ai.task.get@1.0.0":                 "foreign",
	"ai.task.request@1.0.0":             "clarify device",
	"application.runtime.list@1.0.0":    "apps",
	"application.runtime.resolve@1.0.0": "apps",
	"example.record.archive@1.0.0":      "record",
	"example.record.create@1.0.0":       "new",
	"example.record.get@1.0.0":          "created",
	"identity.session.list@1.0.0":       "devices",
	"knowledge.list@1.0.0":              "index",
	"knowledge.query@1.0.0":             "keyword older",
	"knowledge.read@1.0.0":              "document foreign",
	"mail.mailbox.get@1.0.0":            "foreign",
	"mail.mailbox.list@1.0.0":           "index",
	"mail.mailbox.onboard@1.0.0":        "mailbox-a mailbox-b",
	"mail.message.flag.update@1.0.0":    "message",
	"mail.message.get@1.0.0":            "foreign message",
	"mail.message.list@1.0.0":           "inbox sent",
	"mail.message.unread.count@1.0.0":   "count",
	"notification.inbox.read@1.0.0":     "inbox",
	"notification.preview.read@1.0.0":   "recipient",
	"notification.send@1.0.0":           "recipient",
	"project.get@1.0.0":                 "foreign project unpublished",
	"project.list@1.0.0":                "keyword page-two",
	"project.member.add@1.0.0":          "choice new",
	"project.member.list@1.0.0":         "project",
	"project.member.search@1.0.0":       "people",
	"project.plan.get@1.0.0":            "plan",
	"project.plan.list@1.0.0":           "project",
	"project.task.assign.batch@1.0.0":   "partial selected",
	"project.task.assign@1.0.0":         "first second stale",
	"project.task.create@1.0.0":         "invalid new",
	"project.task.get@1.0.0":            "first foreign second",
	"project.task.list@1.0.0":           "page-two todo",
}

func Hash(data any) string {
	raw, err := json.Marshal(data)
	if err != nil {
		panic(err)
	}
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

func Load(path string) (evaluation.TaskSuite, *registry.Registry, error) {
	var empty evaluation.TaskSuite
	entries := (app.CapabilityModules{Registration: deployment.Register(nil)}).Entries()
	cat := registry.New(entries)
	if err := cat.Err(); err != nil {
		return empty, nil, err
	}
	allowed := map[string]bool{}
	for key := range slots {
		name, version, _ := strings.Cut(key, "@")
		_, allowed[key] = cat.Resolve(name, version)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return empty, nil, err
	}
	suite, err := evaluation.LoadTaskSuite(raw, allowed)
	if err != nil {
		return empty, nil, err
	}
	for i, c := range suite.Cases {
		if !validScript(c) {
			return empty, nil, fmt.Errorf("cases[%d] has an unsupported action sequence", i)
		}
		for j, step := range c.Steps {
			if !slices.Contains(strings.Fields(slots[step.Ref]), step.Slot) {
				return empty, nil, fmt.Errorf("cases[%d].steps[%d] has no fixture alias", i, j)
			}
		}
	}
	return suite, cat, nil
}

// The driver understands a closed set of human protocols. Reject a
// mismatched script before creating identities or starting model requests.
func validScript(c evaluation.TaskCase) bool {
	human := func(actions string) bool { return slices.Contains(strings.Fields(actions), c.Human) }
	slots := func(want ...string) bool {
		if len(want) != len(c.Steps) {
			return false
		}
		for i, s := range c.Steps {
			if s.Slot != want[i] {
				return false
			}
		}
		return true
	}
	if c.Entry == "mcp" && c.Human != "" && c.Scenario != "approval" {
		return false
	}
	switch c.Scenario {
	case "choice":
		return human("choose restart") && slots("people", "clarify", "choice") || human("choose-stale cancel expire") && slots("people", "clarify")
	case "device":
		return c.Human == "device" && slots("devices", "device")
	case "dual":
		return human("approve-cancel approve-both") && slots("mailbox-a", "mailbox-b")
	case "secure":
		return human("accept approve-replay different-session cancel expire reject") && slots("mailbox-a")
	case "approval", "stale-child":
		return human("accept approve-replay reject") && (slots("record") || slots("recipient") || slots("recipient", "recipient"))
	case "page":
		return c.Entry == "assistant" && c.Page == "browser" && human("page-return page-replay")
	case "duplicate":
		return c.Human == "" && len(c.Steps) == 1
	}
	return c.Human == ""
}

// Reject non-local databases before creating any fixture. The test helper
// creates a fresh schema per trial and drops it even when an assertion fails.
func LocalDatabase(dsn string) error {
	if dsn == "" {
		return errors.New("TEST_DATABASE_URL is required for the isolated task evaluator")
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		return errors.New("invalid test database configuration")
	}
	local := func(host string) bool { return host == "127.0.0.1" || host == "::1" || host == "localhost" }
	if !local(config.Host) {
		return errors.New("only a loopback test database is supported")
	}
	for _, f := range config.Fallbacks {
		if !local(f.Host) {
			return errors.New("test database has a non-local fallback")
		}
	}
	return nil
}
