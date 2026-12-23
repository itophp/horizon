// Package wecom owns the WeCom installation and the shared transport lifecycle.
package wecom

import (
	"context"
	_ "embed"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"time"

	"horizon/applications/wecom/channel"
	"horizon/foundation/ai/harness"
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/capability/gateway"
	"horizon/foundation/kernel/plugin"
	"horizon/foundation/runtime/app"
)

//go:embed plugin.yaml
var manifest []byte

type Plugin struct {
	Config  *channel.Config
	Receive func(context.Context, *gateway.Gateway, *channel.Connection, channel.Notification) error
}

func FromEnv() (Plugin, error) {
	path := os.Getenv("HORIZON_APPROVAL_CONFIG_FILE")
	if path == "" {
		return Plugin{}, nil
	}
	cfg, err := channel.Load(path)
	return Plugin{Config: cfg}, err
}
func (Plugin) Manifest() plugin.Manifest {
	m, err := plugin.ParseManifest(manifest)
	if err != nil {
		panic(err)
	}
	return m
}
func (p Plugin) Register(_ context.Context, r *plugin.Registrar) error {
	m := p.Manifest()
	// This application has no standalone workbench or configuration page.
	v := &ar.ApplicationV3{ID: "wecom", Source: m.Installation, Version: m.Version, SchemaVersion: "3.0", RuntimeCompatibility: "3.0", LabelKey: "wecom:heading", Permission: ar.AuthenticatedPermission, Route: "/wecom", Pages: []ar.PageV3{}}
	r.Applications(ar.ApplicationV2{Protocol: v, ID: v.ID, Source: v.Source, Version: v.Version, SchemaVersion: v.SchemaVersion, RuntimeCompatibility: v.RuntimeCompatibility, MetadataVersion: "1", LabelKey: v.LabelKey, Permission: v.Permission, Route: v.Route})
	return nil
}
func (Plugin) Start(context.Context) error { return nil }
func (Plugin) Stop(context.Context) error  { return nil }
func (p Plugin) Workers() []app.Worker {
	if p.Config == nil {
		return nil
	}
	return []app.Worker{func(ctx context.Context, gw *gateway.Gateway, _ *harness.Service) {
		if addr := p.Config.CallbackAddr(); addr != "" {
			server := &http.Server{Addr: addr, Handler: p.CallbackHandler(gw), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second}
			defer server.Close()
			go func() {
				if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					slog.Error("wecom callback listener unavailable", "code", "unavailable")
				}
			}()
		}
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				p.Config.ExpireTokens(now)
			}
		}
	}}
}

// CallbackHandler is a dedicated signed transport. Query parameters cannot
// supply a tenant, connection, instance or authorization grant.
func (p Plugin) CallbackHandler(gw *gateway.Gateway) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := p.Config.ForCallback(r.URL.Path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		values := r.URL.Query()
		sig := channel.Signature{Digest: values.Get("msg_signature"), Timestamp: values.Get("timestamp"), Nonce: values.Get("nonce")}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		switch r.Method {
		case http.MethodGet:
			echo, err := conn.VerifyURL(sig, values.Get("echostr"))
			if err != nil {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, echo)
		case http.MethodPost:
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			n, err := conn.DecodeNotification(sig, body)
			if err != nil {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if p.Receive == nil || p.Receive(r.Context(), gw, conn, n) != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, "success")
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
}
