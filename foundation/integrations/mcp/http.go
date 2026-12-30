package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func (s *Service) Handler(core *governance.Core) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, splitErr := net.SplitHostPort(r.RemoteAddr)
		if splitErr != nil {
			host = r.RemoteAddr
		}
		if !s.limits.allow("ip:"+host, 600, 100) {
			http.Error(w, "rate_limited", http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if s.identity != nil && s.identity.SecureCookies {
			expected, e := url.Parse(core.Options.PublicURL)
			if e != nil || expected.Scheme != "https" || !strings.EqualFold(expected.Host, r.Host) {
				http.Error(w, "forbidden", 403)
				return
			}
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, e := url.Parse(origin)
			if e != nil || (s.identity != nil && s.identity.SecureCookies && u.Scheme != "https") || u.Host != r.Host || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
				http.Error(w, "forbidden", 403)
				return
			}
		}
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		scoped := strings.HasPrefix(raw, "amcp_")
		if !ok || len(r.Header.Values("Authorization")) != 1 || len(raw) != 69 || (!scoped && !strings.HasPrefix(raw, "bmcp_")) || s.pool == nil {
			http.Error(w, "unauthenticated", 401)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		q := dbgen.New(s.pool)
		row, err := q.MCPAuthenticateToken(ctx, hash(raw))
		if err != nil || scoped != (row.AllowedCapabilities != nil) || subtle.ConstantTimeCompare([]byte(row.TokenHash), []byte(hash(raw))) != 1 {
			http.Error(w, "unauthenticated", 401)
			return
		}
		if !s.limits.allow("token:"+strconv.FormatInt(row.ID, 10), 120, 30) || !s.limits.allow("account:"+row.TenantID+":"+strconv.FormatInt(row.AccountID, 10), 240, 60) {
			http.Error(w, "rate_limited", 429)
			return
		}
		p, err := s.identity.PrincipalForBoundTask(ctx, row.TenantID, row.AccountID, row.IdentityBindingID)
		if err != nil {
			http.Error(w, "unauthenticated", 401)
			return
		}
		if s.gateway == nil {
			http.Error(w, "unavailable", 503)
			return
		}
		principalCtx := identity.WithPrincipal(ctx, p)
		app := r.Header.Get("X-Horizon-App") == "1"
		var definitions []contracts.Definition
		var defaults map[string]string
		if app {
			definitions, defaults, err = s.gateway.AgentVersions(gateway.WithRemoteMCP(principalCtx))
		} else {
			definitions, err = s.gateway.AgentDefinitions(principalCtx)
		}
		if err != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		definitions = restrictCatalog(definitions, row.AllowedCapabilities)
		var refs []string
		for _, d := range definitions {
			if !credentialTool(d.Name) {
				refs = append(refs, d.Key())
			}
		}
		if err = q.MCPTouchToken(ctx, row.ID); err != nil {
			http.Error(w, "unavailable", 503)
			return
		}
		server := sdk.NewServer(&sdk.Implementation{Name: "baseline-business", Version: "1.0.0"}, &sdk.ServerOptions{Capabilities: &sdk.ServerCapabilities{Tools: &sdk.ToolCapabilities{ListChanged: false}}})
		for _, definition := range definitions {
			d := definition
			server.AddTool(remoteTool(d, app, defaults[d.Name]), func(callctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
				started := time.Now()
				input := contracts.Input{}
				var err error
				if len(req.Params.Arguments) > 0 {
					err = json.Unmarshal(req.Params.Arguments, &input)
				}
				if err != nil || input == nil {
					err = contracts.Invalid("type", "input", "JSON object")
				}
				key := ""
				if err == nil && d.Idempotency.Required {
					if value, exists := req.Params.Meta["idempotencyKey"]; exists {
						supplied, ok := value.(string)
						if !ok || strings.TrimSpace(supplied) == "" || len(supplied) > 128 {
							err = contracts.Invalid("idempotencyKeyFormat", "_meta.idempotencyKey", "128")
						} else {
							digest := sha256.Sum256([]byte(supplied))
							key = fmt.Sprintf("mcp:%d:%s:%x", p.Account.ID, p.IdentityBindingID, digest)
							if scoped {
								key = fmt.Sprintf("app:%d:%x", row.ID, digest)
							}
						}
					} else if app {
						err = contracts.Invalid("required", "_meta.idempotencyKey", "")
					} else {
						var raw [16]byte
						_, err = rand.Read(raw[:])
						key = "mcp:" + hex.EncodeToString(raw[:])
					}
				}
				var result *contracts.Result
				if err == nil {
					if scoped {
						callctx = gateway.WithRemoteTargets(callctx, refs)
					}
					if app && (d.Name == "mcp.invocation.get" || d.Name == "mcp.invocation.list") {
						callctx = withInvocationAccess(callctx, row.ID, refs)
					}
					result, err = s.gateway.Invoke(identity.WithPrincipal(callctx, p), gateway.Request{Name: d.Name, Version: d.Version, Input: input, IdempotencyKey: key, Origin: contracts.OriginAgent})
				}
				code := "ok"
				if err != nil {
					code = contracts.Code(err)
					if code == "" {
						code = "operation_failed"
					}
				}
				if err == nil && result.Status != contracts.StatusSucceeded {
					code = string(result.Status)
					if result.ErrorCode != "" {
						code = result.ErrorCode
					}
				}
				auditCtx, cancel := context.WithTimeout(context.WithoutCancel(callctx), 2*time.Second)
				var invocationID string
				if result != nil {
					invocationID = result.InvocationID
				}
				auditErr := q.MCPInsertAudit(auditCtx, dbgen.MCPInsertAuditParams{TenantID: row.TenantID, AccountID: row.AccountID, TokenID: row.ID, InvocationID: invocationID, Tool: d.ToolName(), ResultCode: code, DurationMs: time.Since(started).Milliseconds(), RequestID: w.Header().Get("X-Request-ID")})
				cancel()
				if auditErr != nil {
					return nil, errors.New("audit_unavailable")
				}
				if err != nil {
					if issue := contracts.IssueOf(err); issue != nil {
						problem := map[string]any{"code": code, "issue": issue}
						body, encErr := json.Marshal(problem)
						if encErr != nil {
							return nil, encErr
						}
						return &sdk.CallToolResult{IsError: true, StructuredContent: problem, Content: []sdk.Content{&sdk.TextContent{Text: string(body)}}}, nil
					}
					return &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: code}}}, nil
				}
				data, err := json.Marshal(result)
				if err != nil {
					return nil, errors.New("operation_failed")
				}
				if len(data) > 512*1024 {
					receipt := contracts.Result{InvocationID: result.InvocationID, TraceID: result.TraceID, Status: result.Status,
						Replayed: result.Replayed, ApprovalID: result.ApprovalID, ErrorCode: "result_too_large"}
					return &sdk.CallToolResult{IsError: true, StructuredContent: receipt, Content: []sdk.Content{&sdk.TextContent{Text: "result_too_large"}}}, nil
				}
				return &sdk.CallToolResult{StructuredContent: result, Content: []sdk.Content{&sdk.TextContent{Text: string(data)}}}, nil
			})
		}
		handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, &sdk.StreamableHTTPOptions{Stateless: true})
		r = r.WithContext(ctx)
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		handler.ServeHTTP(w, r)
	})
}
