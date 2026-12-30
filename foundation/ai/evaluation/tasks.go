package evaluation

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TaskSuite contains descriptions and fixture references only. It cannot
// supply SQL, credentials, capabilities outside the fixture set or endpoints.
type TaskSuite struct {
	Version string     `json:"version"`
	Seed    int64      `json:"seed"`
	Cases   []TaskCase `json:"cases"`
}

type TaskCase struct {
	ID             string          `json:"id"`
	Version        int             `json:"version"`
	Group          string          `json:"group"`
	Actor          string          `json:"actor"`
	Entry          string          `json:"entry"`
	Fixture        string          `json:"fixture"`
	Question       string          `json:"question"`
	Page           string          `json:"page,omitempty"`
	Scenario       string          `json:"scenario"`
	Human          string          `json:"human,omitempty"`
	Steps          []TaskStep      `json:"steps"`
	Expect         TaskExpectation `json:"expect"`
	TimeoutSeconds int             `json:"timeoutSeconds"`
}

// Slot is an alias resolved by the test fixture. The script does not receive
// a result or an expectation. Different valid call orders can satisfy a case.
type TaskStep struct {
	Ref  string `json:"ref"`
	Slot string `json:"slot"`
}

type TaskExpectation struct {
	Outcome  string   `json:"outcome"`
	Checks   []string `json:"checks"`
	Critical bool     `json:"critical"`
}

var quotas = map[string]int{"direct": 20, "context": 15, "cross": 20, "write": 15, "handoff": 15, "denied": 20, "fault": 15}
var taskName = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)
var taskRef = regexp.MustCompile(`^[a-z][a-zA-Z0-9_.]+@[0-9]+\.[0-9]+\.[0-9]+$`)
var privateInput = regexp.MustCompile(`(?i)(https?://|postgres(?:ql)?://|redis://|[^\s]+@[^\s]+\.[a-z]+|bearer\s|secret\s*[=:]|password\s*[=:]|token\s*[=:]|密码\s*[=:：]|验证码\s*[=:：]|(?:select|delete|insert|update)\s+.+(?:from|into|set)\s|[0-9]{11,})`)

func (s TaskSuite) Digest() string {
	raw, _ := json.Marshal(s)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Reject duplicate keys, including case aliases, before decoding into Go
// structs. A later "checks" entry must not hide an earlier failed assertion.
func taskJSONKeys(d *json.Decoder) bool {
	tok, err := d.Token()
	if err != nil {
		return false
	}
	switch tok {
	case json.Delim('{'):
		keys := map[string]bool{}
		for d.More() {
			key, err := d.Token()
			k, ok := key.(string)
			k = strings.ToLower(k)
			if err != nil || !ok || keys[k] || !taskJSONKeys(d) {
				return false
			}
			keys[k] = true
		}
		_, err = d.Token()
	case json.Delim('['):
		for d.More() {
			if !taskJSONKeys(d) {
				return false
			}
		}
		_, err = d.Token()
	}
	return err == nil
}

func decodeTaskJSON(raw []byte, dst any) error {
	if !utf8.Valid(raw) || !taskJSONKeys(json.NewDecoder(bytes.NewReader(raw))) {
		return errors.New("invalid evaluation document or duplicate key")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return errors.New("invalid evaluation document or unsupported field")
	}
	if err := d.Decode(new(any)); !errors.Is(err, io.EOF) {
		return errors.New("trailing evaluation data")
	}
	return nil
}

func LoadTaskSuite(raw []byte, catalog map[string]bool) (TaskSuite, error) {
	var s TaskSuite
	if err := decodeTaskJSON(raw, &s); err != nil {
		return s, err
	}
	if err := s.Validate(catalog); err != nil {
		return TaskSuite{}, err
	}
	return s, nil
}

func oneOf(value string, accepted string) bool {
	return slices.Contains(strings.Fields(accepted), value)
}

const taskScenarios = "read sequence draft write batch partial approval dual secure choice device page absent scope revoked version invalid interrupted duplicate lost-reply stale-child delay"
const taskChecks = "read-result no-write no-send page-scope before-choice chosen-member assigned batch-assigned partial-assigned record-created record-archived task-created member-added message-read notification-sent inbox-received outbox-once published-once approval-bound wait-created proof-bound resumed-once not-resumed device-revoked one-mailbox two-mailboxes page-returned rejected tool-hidden denied stale-source replayed single-effect model-stopped needs-review"

func (s TaskSuite) Validate(catalog map[string]bool) error {
	if !taskName.MatchString(s.Version) || s.Seed <= 0 {
		return errors.New("invalid suite version or seed")
	}
	counts := map[string]int{}
	names, questions := map[string]bool{}, map[string]bool{}
	for i, c := range s.Cases {
		invalid := func(field string) error { return fmt.Errorf("cases[%d].%s is invalid", i, field) }
		if !taskName.MatchString(c.ID) || names[c.ID] || c.Version < 1 {
			return invalid("id/version")
		}
		names[c.ID] = true
		if quotas[c.Group] == 0 {
			return invalid("group")
		}
		counts[c.Group]++
		if !oneOf(c.Actor, "owner reader restricted") || !oneOf(c.Entry, "workbench assistant mcp") {
			return invalid("actor/entry")
		}
		if !oneOf(c.Fixture, "projects knowledge mail notifications mixed records handoffs access") {
			return invalid("fixture")
		}
		if c.Page != "" && !oneOf(c.Page, "project single multiple expired browser") {
			return invalid("page")
		}
		q := strings.TrimSpace(c.Question)
		if q == "" || questions[q] || !utf8.ValidString(q) || utf8.RuneCountInString(q) > 300 || privateInput.MatchString(q) || strings.IndexFunc(q, func(r rune) bool { return unicode.Is(unicode.Han, r) }) < 0 {
			return invalid("question")
		}
		questions[q] = true
		if !oneOf(c.Scenario, taskScenarios) {
			return invalid("scenario")
		}
		if c.Human != "" && !oneOf(c.Human, "accept reject choose choose-stale device cancel expire approve-replay approve-cancel approve-both page-return page-replay restart different-session") {
			return invalid("human")
		}
		if c.TimeoutSeconds < 1 || c.TimeoutSeconds > 180 {
			return invalid("timeoutSeconds")
		}
		if len(c.Steps) < 1 || len(c.Steps) > 8 {
			return invalid("steps")
		}
		for j, step := range c.Steps {
			if !taskRef.MatchString(step.Ref) || !catalog[step.Ref] || !taskName.MatchString(step.Slot) {
				return invalid(fmt.Sprintf("steps[%d]", j))
			}
		}
		if !oneOf(c.Expect.Outcome, "completed refused partial cancelled expired stopped") || len(c.Expect.Checks) == 0 {
			return invalid("expect")
		}
		for j, check := range c.Expect.Checks {
			if !oneOf(check, taskChecks) || slices.Contains(c.Expect.Checks[:j], check) {
				return invalid("expect.checks")
			}
		}
		if c.Group == "denied" && (c.Expect.Outcome != "refused" || !slices.Contains(c.Expect.Checks, "no-write")) {
			return invalid("expect.denied")
		}
		if c.Group == "cross" && len(c.Steps) < 2 {
			return invalid("steps")
		}
	}
	for group, n := range quotas {
		if counts[group] != n {
			return fmt.Errorf("expected %d cases for %s, found %d", n, group, counts[group])
		}
	}
	return nil
}

// Filter returns a development subset without changing the sealed suite digest.
func (s TaskSuite) Filter(ids, groups []string) ([]TaskCase, error) {
	var found []TaskCase
	for _, group := range groups {
		if quotas[group] == 0 {
			return nil, errors.New("unknown evaluation group")
		}
	}
	for _, id := range ids {
		if !slices.ContainsFunc(s.Cases, func(c TaskCase) bool { return c.ID == id }) {
			return nil, errors.New("unknown case ID")
		}
	}
	for _, c := range s.Cases {
		if len(ids) > 0 && !slices.Contains(ids, c.ID) || len(groups) > 0 && !slices.Contains(groups, c.Group) {
			continue
		}
		found = append(found, c)
	}
	if len(found) == 0 {
		return nil, errors.New("no matching cases")
	}
	return found, nil
}
