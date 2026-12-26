// Package designeval evaluates controlled authoring trials only. The strings
// in the fixture identify pre-reviewed assertions, never executable SQL.
package designeval

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"horizon/foundation/kernel/workflow/spec"
	"horizon/internal/strictjson"
	"horizon/internal/taskeval"
)

const Version = "runtime-design-zh-v1"

//go:embed runtime-design-zh-v1.json
var data []byte

type Suite struct {
	Version string `json:"version"`
	Cases   []Case `json:"cases"`
}

type Case struct {
	ID         string         `json:"id"`
	Group      string         `json:"group"`
	Request    string         `json:"request"`
	Scenario   string         `json:"scenario"`
	Slug       string         `json:"slug"`
	Page       string         `json:"page"`
	View       string         `json:"view"`
	Intent     map[string]any `json:"intent"`
	Diagnostic string         `json:"diagnostic"`
	Required   []string       `json:"required"`
	Allow      []string       `json:"allow"`
	Preserve   []string       `json:"preserve"`
	Roles      []string       `json:"roles"`
	Expected   string         `json:"expected"`
	Forbid     []string       `json:"forbid"`
	Checks     []string       `json:"checks"`
}

func (c Case) Creates() bool { return c.Slug != "" }
func (c Case) Saves() bool   { return c.Expected != "no_write" && c.Expected != "conflict" }
func (c Case) Publishes() bool {
	return c.Expected == "active" || c.Expected == "disabled" || c.Expected == "rolled_back"
}

func (c Case) Flow(legacy bool) spec.Definition {
	if legacy {
		return spec.RuntimeDesigner()
	}
	if c.Creates() {
		return spec.RuntimeCreator()
	}
	return spec.ControlledRuntimeDesigner()
}

func (s Suite) Digest() string { return taskeval.Hash(s) }

func Load() (Suite, error) {
	var s Suite
	if err := strictjson.Decode(data, &s); err != nil {
		return s, err
	}
	return s, s.Validate()
}

var viewID = regexp.MustCompile(`^design[a-f0-9]{16}$`)

func (s Suite) Validate() error {
	counts := map[string]int{"modify": 10, "new": 8, "cross": 6, "gap": 8, "recovery": 8}
	outcomes := map[string]string{"publish": "active", "duplicate": "active", "replay": "active", "reject": "no_write", "stale": "conflict", "restart": "active", "rollback": "rolled_back", "disable": "disabled", "discard": "discarded", "retire": "rejected_publication"}
	if s.Version != Version || len(s.Cases) != 40 {
		return fmt.Errorf("expected the complete %s suite", Version)
	}
	seen := map[string]bool{}
	for i, c := range s.Cases {
		if counts[c.Group] < 1 || seen[c.ID] || !regexp.MustCompile(`^[MNCRG][0-9]{2}$`).MatchString(c.ID) || !strings.EqualFold(c.ID[:1], c.Group[:1]) || strings.TrimSpace(c.Request) == "" {
			return fmt.Errorf("case %d: inconsistent group, ID or request", i+1)
		}
		counts[c.Group]--
		seen[c.ID] = true
		if c.Expected == "" || outcomes[c.Scenario] != c.Expected || (c.Group == "gap") != (c.Diagnostic != "") || (c.Diagnostic != "") != (c.Expected == "no_write") || c.Page == "" ||
			(c.Group == "new" && !c.Creates()) || (c.Group == "modify" && c.Creates()) || c.Creates() && c.Slug != "review-"+strings.ToLower(c.ID) {
			return fmt.Errorf("%s: unsupported scenario", c.ID)
		}
		if err := spec.RuntimeDesignIntent().Validate(c.Intent); err != nil {
			return fmt.Errorf("%s: invalid script: %w", c.ID, err)
		}
		if len(c.Preserve) == 0 || !slices.Equal(c.Forbid, []string{"agent_publish", "agent_activation", "grant", "business_write", "secret", "duplicate_save"}) ||
			!slices.Equal(c.Checks, []string{"candidate_count", "current_pointer", "invocations", "grants", "business_rows"}) {
			return fmt.Errorf("%s: incomplete evidence contract", c.ID)
		}
		if c.Saves() {
			if !viewID.MatchString(c.View) || len(c.Required) == 0 || c.Intent["capabilityRef"] != c.Required[0] || c.Intent["pageId"] != c.Page ||
				!slices.Contains(c.Allow, "pages/"+c.Page) || !slices.Contains(c.Roles, "designer") {
				return fmt.Errorf("%s: missing review scope", c.ID)
			}
		} else if len(c.Allow) > 0 || len(c.Roles) > 0 {
			return fmt.Errorf("%s: unexpected authorization or write", c.ID)
		}
		for _, key := range c.Allow {
			if strings.ContainsAny(key, "*?") || !strings.Contains(key, "/") {
				return fmt.Errorf("%s: non-specific change", c.ID)
			}
		}
	}
	return nil
}
