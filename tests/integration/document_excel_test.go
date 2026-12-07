//go:build integration

package tests

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"horizon/deployment"
	"horizon/foundation/ai/workbook"
	gen "horizon/foundation/gen/capability"
	businessmcp "horizon/foundation/integrations/mcp"
	"horizon/foundation/system/identity"
)

func TestCapabilityValidationIssueHTTPAndReplay(t *testing.T) {
	handler, pool, _ := iamFixture(t)
	owner := loginTenantIAM(t, handler, "root-admin", "tenant-a")
	const endpoint = "/api/capabilities/document.excel.generate"
	const private = "unpublished-budget-canary"
	assertIssue := func(response *httptest.ResponseRecorder, issue *gen.ValidationIssue, reason, field string) {
		t.Helper()
		if strings.Contains(response.Body.String(), private) {
			t.Fatal("response disclosed submitted workbook data")
		}
		if issue == nil || issue.Reason != reason || issue.Field == nil || *issue.Field != field {
			t.Fatalf("expected issue %s on %s, got %s", reason, field, response.Body)
		}
	}
	schemaFailure := owner.request(t, "POST", endpoint, map[string]any{
		"idempotencyKey": "invalid-sheet-schema",
		"input": map[string]any{
			"filename": private,
			"sheets":   []any{map[string]any{"name": private}},
		},
	}, true)
	checkStatus(t, schemaFailure, http.StatusBadRequest)
	problem := decodeBody[gen.IAMProblem](t, schemaFailure)
	if problem.Code != "invalid" {
		t.Fatalf("expected invalid request, got %q", problem.Code)
	}
	assertIssue(schemaFailure, problem.Issue, "required", "input.sheets[0].rows")

	request := map[string]any{
		"idempotencyKey": "invalid-cell-types",
		"input": map[string]any{
			"filename": private,
			"sheets": []any{map[string]any{
				"name": "Summary",
				"rows": [][]map[string]any{{{"text": private, "number": 42}}},
			}},
		},
	}
	var invocationID string
	for _, replayed := range []bool{false, true} {
		response := owner.request(t, "POST", endpoint, request, true)
		checkStatus(t, response, http.StatusOK)
		result := decodeBody[gen.CapabilityResult](t, response)
		if result.Status != "failed" || result.ErrorCode != "invalid" || result.Replayed != replayed || result.InvocationID == "" {
			t.Fatalf("unexpected failure envelope (replayed=%t): %s", replayed, response.Body)
		}
		assertIssue(response, result.Issue, "cellTypes", "sheets[0].rows[0][0]")
		if replayed && result.InvocationID != invocationID {
			t.Fatal("the same idempotency key produced another invocation")
		}
		invocationID = result.InvocationID
	}
	var input, result string
	if err := pool.QueryRow(t.Context(),
		"SELECT input::text, result::text FROM cap_invocations WHERE tenant_id = $1 AND invocation_id = $2",
		"tenant-a", invocationID).Scan(&input, &result); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(input, private) || strings.Contains(result, private) {
		t.Fatal("stored invocation disclosed workbook input")
	}
}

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
