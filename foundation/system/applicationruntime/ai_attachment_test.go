package applicationruntime

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"github.com/cloudwego/eino/components/tool"
	"horizon/foundation/ai/attachment"
	"horizon/foundation/ai/configuration"
	"os"
	"slices"
	"strings"
	"testing"

	"horizon/foundation/ai/automation"
	gen "horizon/foundation/gen/identity"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/contracts"
)

func TestRuntimeAIFormUsesAttachmentContent(t *testing.T) {
	app := automation.RuntimeApplication()
	module := &Module{Definitions: map[string]contracts.Definition{}}
	definitions := []contracts.Definition{}
	for _, entry := range automation.New(nil).Entries() {
		module.Definitions[entry.Definition.Key()] = entry.Definition
		definitions = append(definitions, entry.Definition)
	}
	principal := permissionPrincipal(t, &gen.AccountRecord{ID: 1}, "test-tenant",
		[]*gen.PermissionGrant{{Permission: "automation.task.create", Effect: "allow", Scope: "ALL"}, {Permission: "automation.task.update", Effect: "allow", Scope: "ALL"}}, definitions...)
	component, bindings := ar.FindAIComponent(app.Protocol.Pages[0].Root, "automation-task-list")
	input := contracts.Input{
		"sceneId": "automation.task.form", "mode": "create", "recordId": 0, "draft": map[string]any{},
	}
	const suggestion = `{"suggestions":[{"field":"description","value":"Summarize weekly sales."}]}`
	var modelData map[string]any
	module.ResolveAgent = func(context.Context, string, string) (configuration.Agent, bool, error) {
		return configuration.Agent{ID: "test", Version: 1, AllTools: true}, true, nil
	}
	module.GenerateAgent = func(_ context.Context, _ configuration.Agent, _, data string, images []attachment.Image, _ []tool.BaseTool) (string, error) {
		if len(images) != 0 {
			t.Fatal("text attachment supplied as image")
		}
		if err := json.Unmarshal([]byte(data), &modelData); err != nil {
			t.Fatal(err)
		}
		return suggestion, nil
	}

	var word bytes.Buffer
	writer := zip.NewWriter(&word)
	for name, content := range map[string]string{
		"[Content_Types].xml": "<Types/>",
		"word/document.xml":   `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Weekly sales</w:t></w:r></w:p></w:body></w:document>`,
	} {
		part, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	excel, err := os.ReadFile("../../ai/workbook/testdata/projects-ai-import.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []struct {
		name string
		raw  []byte
		want string
	}{
		{"weekly.docx", word.Bytes(), "Weekly sales"},
		{"weekly.xlsx", excel, "WEEK-201"},
		{"fake.docx", []byte("not a document"), ""},
	} {
		t.Run(file.name, func(t *testing.T) {
			modelData = nil
			input["attachment"] = map[string]any{
				"name": file.name, "content": base64.StdEncoding.EncodeToString(file.raw),
			}
			_, err := module.suggestAI(t.Context(), principal, app, component, bindings, input)
			if file.want == "" {
				if err == nil || modelData != nil {
					t.Fatal("invalid file reached the model")
				}
				return
			}
			content, _ := modelData["attachmentText"].(string)
			if err != nil || !strings.Contains(content, file.want) {
				t.Fatalf("model received %v, suggestion failed with %v", modelData, err)
			}
		})
	}

	t.Run("multimodal image", func(t *testing.T) {
		const png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/l0QAAAAASUVORK5CYII="
		input["attachment"] = map[string]any{"name": "chart.png", "content": png}
		called := false
		module.GenerateAgent = func(_ context.Context, _ configuration.Agent, _, data string, images []attachment.Image, _ []tool.BaseTool) (string, error) {
			called = true
			if len(images) != 1 || images[0].MIME != "image/png" || images[0].Content != png || strings.Contains(data, png) || strings.Contains(data, "attachmentText") {
				t.Fatal("model did not receive the attached image")
			}
			return suggestion, nil
		}
		if _, err := module.suggestAI(t.Context(), principal, app, component, bindings, input); err != nil || !called {
			t.Fatalf("image generation failed: %v", err)
		}
	})
}

func TestRuntimeAIForwardsPageImagesSeparately(t *testing.T) {
	pages := []attachment.Image{
		{MIME: "image/jpeg", Content: "cGFnZTE="},
		{MIME: "image/jpeg", Content: "cGFnZTI="},
	}
	module := &Module{}
	called := false
	module.GenerateAgent = func(_ context.Context, _ configuration.Agent, _, data string, images []attachment.Image, _ []tool.BaseTool) (string, error) {
		called = true
		if !slices.Equal(images, pages) || data != `{"sourceText":"Check both pages"}` {
			t.Fatal("page images must be separate from JSON and in the original order")
		}
		return `{"summary":"ok"}`, nil
	}
	resultSchema := contracts.Object(map[string]*contracts.Schema{"summary": contracts.Text()}, "summary")
	_, err := module.generateAIWithAgent(t.Context(), "Read pages", "en", map[string]any{"sourceText": "Check both pages"}, resultSchema, pages, &configuration.Agent{}, nil)
	if err != nil || !called {
		t.Fatalf("multimodal generation failed: %v", err)
	}
}
