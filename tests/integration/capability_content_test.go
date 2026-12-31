//go:build integration

package tests

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"testing"

	"github.com/cloudwego/eino/components/tool"
	"github.com/jackc/pgx/v5/pgxpool"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	genidentity "horizon/foundation/gen/identity"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/files"
)

func testFileContentPages(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner iamClient, ownerID int64, index map[string]tool.InvokableTool, remote *sdk.ClientSession, handler http.Handler) {
	t.Helper()
	upload := func(name string, data []byte) int64 {
		return decodeData[files.ManagedFile](t, owner.invoke(t, "file.upload", contracts.Input{"purpose": "attachment", "name": name, "content": base64.StdEncoding.EncodeToString(data)}, true)).ID
	}
	data := bytes.Repeat([]byte("abcd"), 125000)
	id := upload("pages.txt", data)
	in := contracts.Input{"id": id}
	full := decodeData[files.FileContent](t, owner.invoke(t, "file.content.read", in, true))
	if !bytes.Equal(full.Content, data) {
		t.Fatal("default file content changed")
	}
	large := agentCall(t, ctx, index, "file_content_read", in)
	if large.Status != contracts.StatusSucceeded || large.InvocationID == "" || large.ErrorCode != "" ||
		!bytes.Equal(decodePayload[files.FileContent](t, large.Data).Content, full.Content) {
		t.Fatal("agent lost the authorized file content or its receipt")
	}
	raw, err := remote.CallTool(ctx, &sdk.CallToolParams{Name: "file_content_read", Arguments: in})
	if err != nil || raw.IsError {
		t.Fatalf("MCP lost the authorized file: %v", err)
	}
	receipt := decodePayload[contracts.Result](t, raw.StructuredContent)
	if receipt.Status != contracts.StatusSucceeded || receipt.InvocationID == "" || receipt.ErrorCode != "" ||
		!bytes.Equal(decodePayload[files.FileContent](t, receipt.Data).Content, full.Content) {
		t.Fatal("MCP lost the authorized file content or its receipt")
	}
	// Each part has independent base64 padding, including when the requested
	// number of bytes is not a multiple of three.
	in["contentPage"] = map[string]any{"bytes": 6001}
	var joined []byte
	for page := 0; ; page++ {
		var part map[string]any
		switch page {
		case 0:
			part = agentCall(t, ctx, index, "file_content_read", in).Data.(map[string]any)
		case 1:
			part = decodeData[map[string]any](t, owner.invoke(t, "file.content.read", in, true))
		default:
			in["contentPage"].(map[string]any)["bytes"] = 250001
			part = remoteCall(t, ctx, remote, "file_content_read", in, "").Data.(map[string]any)
		}
		raw, err := base64.StdEncoding.DecodeString(part["content"].(string))
		if err != nil || len(raw) == 0 || part["name"] != full.Name || part["mime"] != full.Mime || len(joined)+len(raw) > len(data) {
			t.Fatalf("bad page %d: %v", page, err)
		}
		joined = append(joined, raw...)
		next := part["nextContentPage"]
		if next == nil {
			break
		}
		in["contentPage"] = next
		if page == 0 {
			other := upload("different.txt", []byte("other content"))
			changed := agentCall(t, ctx, index, "file_content_read", contracts.Input{"id": other, "contentPage": next})
			if changed.Status != contracts.StatusFailed || changed.ErrorCode != "conflict" || changed.Data != nil {
				t.Fatalf("mixed file revisions: %s %s", changed.Status, changed.ErrorCode)
			}
			readerID := createIAMGovernanceUser(t, owner, "content-page-reader")
			seedTenantRole(t, pool, "tenant-a", "read-own-content", ownerID, readerID, []*genidentity.PermissionGrant{{Permission: "file.content.read", Effect: "allow", Scope: "OWN"}})
			reader := loginTenantIAM(t, handler, "content-page-reader", "tenant-a")
			denied := decodeBody[contracts.Result](t, reader.invoke(t, "file.content.read", in, true))
			if denied.Status != contracts.StatusFailed || denied.ErrorCode != "not_found" || denied.Data != nil {
				t.Fatalf("cursor crossed ownership: %s/%s", denied.Status, denied.ErrorCode)
			}
		}
	}
	if !bytes.Equal(data, joined) {
		t.Fatalf("file changed during cross-channel read: %d of %d bytes", len(joined), len(data))
	}
}
