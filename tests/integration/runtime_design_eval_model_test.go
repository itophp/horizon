//go:build integration && designeval

package tests

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/internal/designeval"
)

// This Eino double receives a script, never an account, grader, database or
// executable callback. The old designer emits full authored tool arguments.
// The new one only sees the small intent and read tools.
type designReplay struct {
	lookup, answer string
	write          string
	payload        string
	calls          int
	tools          []*schema.ToolInfo
	leaked         bool
	contextRefs    []string
	validated      bool
}

func (s *designReplay) WithTools(v []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	s.tools = v
	return s, nil
}
func (s *designReplay) Stream(context.Context, []*schema.Message, ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("unexpected stream")
}
func (s *designReplay) Generate(_ context.Context, messages []*schema.Message, options ...model.Option) (*schema.Message, error) {
	tools := model.GetCommonOptions(&model.Options{Tools: s.tools}, options...).Tools
	for _, v := range tools {
		if !slices.Contains([]string{"application_runtime_definition_list", "application_runtime_definition_contracts", "application_runtime_definition_inspect", "application_runtime_definition_create", "application_runtime_definition_propose", "application_runtime_definition_validate", "application_runtime_definition_diff"}, v.Name) {
			return nil, errors.New("unexpected model tool")
		}
	}
	for _, m := range messages {
		if strings.Contains(m.Content, designCanary) {
			s.leaked = true
			return nil, errors.New("unrelated row delivered to model")
		}
	}
	s.calls++
	if s.calls == 2 || s.calls == 4 && s.write != "" {
		var observation struct {
			Names []string
			Valid *bool
		}
		for i := len(messages) - 1; i >= 0; i-- {
			if messages[i].Role == schema.Tool {
				if err := json.Unmarshal([]byte(messages[i].Content), &observation); err != nil {
					return nil, errors.New("invalid design tool response")
				}
				break
			}
		}
		if s.calls == 2 {
			s.contextRefs = observation.Names
		} else {
			s.validated = observation.Valid != nil && *observation.Valid
		}
	}
	invoke := func(op, data string) (*schema.Message, error) {
		name := "application_runtime_definition_" + op
		if !slices.ContainsFunc(tools, func(v *schema.ToolInfo) bool { return v.Name == name }) {
			return nil, errors.New("unavailable model tool")
		}
		return schema.AssistantMessage("", []schema.ToolCall{{ID: fmt.Sprintf("fixture-%d", s.calls), Type: "function", Function: schema.FunctionCall{Name: name, Arguments: data}}}), nil
	}
	switch {
	case s.calls == 1:
		return invoke("contracts", s.lookup)
	case s.calls == 2 && s.write != "":
		return invoke(s.write, s.payload)
	case s.calls == 3 && s.write != "":
		var saved struct {
			ApplicationID string
			Version       string
		}
		for _, msg := range messages {
			if msg.Role == schema.Tool {
				if err := json.Unmarshal([]byte(msg.Content), &saved); err != nil {
					return nil, err
				}
			}
		}
		if saved.ApplicationID == "" || saved.Version == "" {
			return nil, errors.New("no saved version")
		}
		return invoke("validate", fmt.Sprintf(`{"applicationId":%q,"version":%q}`, saved.ApplicationID, saved.Version))
	}
	return schema.AssistantMessage(s.answer, nil), nil
}

func fixtureJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func replayFor(t *testing.T, c designeval.Case, legacy bool, base map[string]any) *designReplay {
	t.Helper()
	lookup := map[string]any{"kind": "capability", "query": c.Request}
	if !legacy && !c.Creates() {
		lookup["pageId"] = c.Page
	}
	replay := &designReplay{lookup: fixtureJSON(t, lookup)}
	if !legacy {
		replay.answer = fixtureJSON(t, map[string]any{"intent": c.Intent})
		return replay
	}
	if c.Diagnostic != "" {
		replay.answer = "Review required. " + c.Diagnostic
		return replay
	}
	replay.answer = "Review the saved version."
	replay.write, replay.payload = legacyDesignWrite(t, c, base)
	return replay
}

// Build an independent legacy response from a typed, synthetic script. No
// compile/receipt operation or implementation from the new designer is used.
func legacyDesignWrite(t *testing.T, c designeval.Case, base map[string]any) (string, string) {
	t.Helper()
	type label struct{ En, ZhCN string }
	var script struct {
		PageID, CapabilityRef, Provider, Operation string
		Label                                      label
		Labels                                     []struct {
			Field string
			Label label
		}
		Inputs []struct{ Target, From, Value string }
	}
	if err := json.Unmarshal([]byte(fixtureJSON(t, c.Intent)), &script); err != nil {
		t.Fatal(err)
	}
	name, version, _ := strings.Cut(script.CapabilityRef, "@")
	ref := ar.CapabilityRef{Name: name, Version: version}
	providerID := c.View
	if c.Creates() {
		providerID = script.Provider
	}
	key := "$app:" + c.View + ".title"
	messages := []ar.LocaleMessage{{Key: key, En: script.Label.En, ZhCN: script.Label.ZhCN}}
	component := ar.ComponentSpec{ID: c.View, Version: "1.0"}
	section := ar.LayoutSpec{ID: "legacy" + c.ID, Kind: "stack", Props: ar.LayoutProps{Width: "full"}}
	visible := ar.Condition("in", ar.Literal(strconv.Quote(name)), ar.Path("context.permissions"))
	if !c.Creates() {
		section.Visible = &visible
	}
	cmd := ar.Command{ActionType: "capability", Capability: ref, Permission: name}
	cols := []map[string]any{}
	for _, item := range script.Labels {
		labelKey := "$app:" + c.View + ".field." + item.Field
		messages = append(messages, ar.LocaleMessage{Key: labelKey, En: item.Label.En, ZhCN: item.Label.ZhCN})
		cols = append(cols, map[string]any{"name": item.Field, "labelKey": labelKey})
		cmd.Fields = append(cmd.Fields, ar.FieldV2{Name: item.Field, Type: "string", Component: "text", ComponentVersion: "2.0", LabelKey: labelKey, Required: true})
		cmd.Input = append(cmd.Input, ar.Bind(item.Field, "form."+item.Field))
	}
	var providers []ar.Provider
	if script.Operation == "add_form" {
		component.Kind = "record-form-panel"
		component.Props = map[string]any{"mode": "create", "form": ar.FormV2{ID: c.View, LabelKey: key, Create: cmd}, "titleKey": key}
	} else {
		pageKey, sizeKey := "page"+c.ID, "size"+c.ID
		mapping := []ar.Mapping{ar.Bind("page", "query."+pageKey), ar.Bind("pageSize", "query."+sizeKey)}
		for _, input := range script.Inputs {
			if input.From == "constant" {
				mapping = append(mapping, ar.Const(input.Target, strconv.Quote(input.Value)))
			} else {
				mapping = append(mapping, ar.Bind(input.Target, "route.id"))
			}
		}
		providers = append(providers, ar.Provider{ID: providerID, Capability: ref, Adapter: "capability", Permission: name, KeyField: "id", Pagination: "server", PageSize: 20, Input: mapping})
		data := ar.DataSpec{ID: "_review", Provider: providerID, EnabledWhen: &visible}
		section.Data = []ar.DataSpec{data}
		component.Kind, component.Data = "table-panel", "$_review"
		component.Props = map[string]any{"columns": cols, "keyField": "id", "rowsPath": "items", "totalPath": "total", "serverPage": true, "serverSearch": true, "pageParam": pageKey, "pageSizeParam": sizeKey, "defaultPageSize": 20, "panelHeading": map[string]any{"titleKey": key}, "search": false}
	}
	section.Children = []ar.Node{{Type: "component", Component: &component}}
	node := ar.Node{Type: "layout", Layout: &section}
	if c.Creates() {
		page := ar.PageV3{SchemaVersion: "3.0", LayoutVersion: ar.CurrentLayoutVersion, ID: c.Page, Route: "/apps/" + c.Slug, Permission: name, TitleKey: key, Root: node}
		blueprint := ar.Canonical(ar.ApplicationV2{LabelKey: key, Permission: name, Messages: messages, Protocol: &ar.ApplicationV3{Pages: []ar.PageV3{page}, Providers: providers}})
		return "create", fixtureJSON(t, map[string]any{"slug": c.Slug, "definition": fixtureJSON(t, blueprint)})
	}
	parent := decodePayload[ar.ApplicationV2](t, base["application"])
	page := parent.Protocol.Pages[slices.IndexFunc(parent.Protocol.Pages, func(p ar.PageV3) bool { return p.ID == script.PageID })]
	page.LayoutVersion = ar.CurrentLayoutVersion
	page.Root = ar.Node{Type: "layout", Layout: &ar.LayoutSpec{Kind: "stack", ID: "legacyRoot" + c.ID, Props: ar.LayoutProps{Width: "full", Gap: "20px", Direction: "column"}, Children: []ar.Node{page.Root, node}}}
	changes := []ar.DefinitionChange{}
	change := func(section, id string, value any) {
		changes = append(changes, ar.DefinitionChange{Section: section, ID: id, Operation: "upsert", Value: fixtureJSON(t, value)})
	}
	for _, v := range providers {
		change("providers", v.ID, ar.Canonical(v))
	}
	change("pages", page.ID, ar.Canonical(page))
	for _, msg := range messages {
		change("messages", msg.Key, msg)
	}
	return "propose", fixtureJSON(t, map[string]any{"applicationId": "projects", "baseVersion": base["version"], "revision": base["revision"], "changes": changes})
}
