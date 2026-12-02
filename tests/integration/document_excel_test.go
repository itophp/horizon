//go:build integration

package tests

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"horizon/deployment"
	"horizon/foundation/ai/workbook"
	gen "horizon/foundation/gen/capability"
	businessmcp "horizon/foundation/integrations/mcp"
	"horizon/foundation/system/identity"
)

func TestDocumentExcelGeneration(t *testing.T) {
	handler, pool, _ := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	input := map[string]any{
		"version": "1.0.0", "idempotencyKey": "generate-workbook",
		"input": map[string]any{
			"filename": "月报",
			"sheets": []any{map[string]any{
				"name": "汇总",
				"rows": [][]map[string]any{{{"text": "=1+1"}, {"number": 42}}},
			}},
		},
	}
	type generated struct {
		ID          int64  `json:"id"`
		Filename    string `json:"filename"`
		DownloadURL string `json:"downloadUrl"`
	}
	const endpoint = "/api/capabilities/document.excel.generate"
	result := decodeData[generated](t, owner.request(t, "POST", endpoint, input, true))
	if result.ID <= 0 || result.Filename != "月报.xlsx" || result.DownloadURL != fmt.Sprintf("/documents/download/%d", result.ID) {
		t.Fatalf("invalid generated artifact: %+v", result)
	}
	if replay := decodeData[generated](t, owner.request(t, "POST", endpoint, input, true)); replay != result {
		t.Fatalf("idempotent replay returned a different artifact: %+v", replay)
	}

	fileID := map[string]any{"id": result.ID}
	metadataInput := map[string]any{"id": result.ID, "metadataOnly": true}
	metadata := decodeData[map[string]any](t, owner.invoke(t, "document.artifact.download", metadataInput, true))
	if metadata["filename"] != result.Filename || metadata["mime"] != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" {
		t.Fatalf("unexpected artifact metadata: %+v", metadata)
	}
	if _, present := metadata["content"]; present {
		t.Fatal("metadata response included file contents")
	}
	got := decodeData[struct {
		Content string `json:"content"`
	}](t, owner.invoke(t, "document.artifact.download", fileID, true))
	data, err := base64.StdEncoding.DecodeString(got.Content)
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := workbook.Parse(t.Context(), data, "汇总")
	if err != nil || len(sheet.Rows) != 1 || len(sheet.Rows[0].Cells) != 2 ||
		sheet.Rows[0].Cells[0].Type != "text" || sheet.Rows[0].Cells[0].Value != "=1+1" ||
		sheet.Rows[0].Cells[1].Value != "42" {
		t.Fatalf("unexpected workbook: %+v (%v)", sheet, err)
	}
	assertNotFound := func(response *httptest.ResponseRecorder) {
		t.Helper()
		checkStatus(t, response, http.StatusOK)
		result := decodeBody[gen.CapabilityResult](t, response)
		if result.Status != "failed" || result.ErrorCode != "not_found" {
			t.Fatalf("expected hidden file, got %s", response.Body)
		}
	}
	assertNotFound(owner.invoke(t, "file.content.read", fileID, true))
	if _, err := identity.BootstrapWithTenantProvisioning(t.Context(), pool, "tenant-b", "second-root", "TestOnly!2026Secure", deployment.ProvisionIdentityTenant); err != nil {
		t.Fatal(err)
	}
	other := loginTenantIAM(t, handler, "second-root", "tenant-b")
	assertNotFound(other.invoke(t, "document.artifact.download", fileID, true))
	assertNotFound(other.invoke(t, "document.artifact.download", metadataInput, true))

	token := decodeData[businessmcp.MCPTokenCreated](t, owner.invoke(t, "mcp.token.create", map[string]any{
		"name": "Excel test", "password": "TestOnly!2026Secure", "days": 1,
	}, true))
	server := httptest.NewServer(handler)
	defer server.Close()
	client, err := sdk.NewClient(&sdk.Implementation{Name: "excel-test", Version: "1"}, nil).Connect(t.Context(),
		&sdk.StreamableClientTransport{
			Endpoint: server.URL + "/mcp", HTTPClient: &http.Client{Transport: workflowBearer{token: token.Secret}},
			DisableStandaloneSSE: true, MaxRetries: -1,
		}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	response, err := client.CallTool(t.Context(), &sdk.CallToolParams{
		Name: "document_excel_generate", Arguments: input["input"],
	})
	if err != nil || response.IsError {
		t.Fatalf("MCP workbook generation failed: %+v (%v)", response, err)
	}
}
