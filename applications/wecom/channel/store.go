package channel

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
)

// Store reads published workspace settings only. A transaction sees its own
// snapshot. Cache entries are reused only for identical sealed values.
type Store struct {
	Core  *governance.Core
	cache sync.Map
}
type snapshot struct {
	digest [32]byte
	cfg    *Config
}

type Issue string

func (i Issue) Error() string { return "wecom: invalid " + string(i) }

func (s *Store) Resolve(ctx context.Context, db dbgen.DBTX, tenant string) (*Config, error) {
	return s.resolve(ctx, db, tenant, "wecom.secret")
}

func (s *Store) ResolveWriter(ctx context.Context, db dbgen.DBTX, tenant string) (*Connection, error) {
	cfg, err := s.resolve(ctx, db, tenant, "wecom.directorySecret")
	if err != nil {
		return nil, err
	}
	return cfg.Directory(), nil
}

func (s *Store) resolve(ctx context.Context, db dbgen.DBTX, tenant, secretKey string) (*Config, error) {
	values, err := s.Core.ValuesWith(ctx, dbgen.New(db), tenant, []string{"workspace:0"})
	if err != nil {
		return nil, err
	}
	sealed := map[string]string{}
	for _, k := range []string{"wecom.corpId", "wecom.agentId", secretKey, "display.timezone"} {
		sealed[k] = values[k].Raw
	}
	encoded, err := json.Marshal(sealed)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(encoded)
	cacheKey := [2]string{tenant, secretKey}
	if hit, ok := s.cache.Load(cacheKey); ok && hit.(snapshot).digest == digest {
		return hit.(snapshot).cfg, nil
	}
	raw := map[string]string{}
	for key, value := range sealed {
		v, err := governance.String(value)
		if err != nil {
			return nil, err
		}
		if d := s.Core.Definition(key); d.Secret && v != "" {
			decrypted, err := s.Core.Unseal(tenant, "workspace:0", key, v)
			if err != nil {
				return nil, err
			}
			v, err = governance.String(decrypted)
			if err != nil {
				return nil, err
			}
		}
		if key == secretKey {
			raw["secret"] = v
		} else {
			raw[strings.TrimPrefix(key, "wecom.")] = v
		}
	}
	cfg, err := parseSettings(tenant, raw)
	if err != nil {
		s.cache.Delete(cacheKey)
		return nil, err
	}
	s.cache.Store(cacheKey, snapshot{digest, cfg})
	return cfg, nil
}

func parseSettings(tenant string, v map[string]string) (*Config, error) {
	if tenant == "" {
		return nil, ErrConnection
	}
	for _, field := range []string{"corpId", "agentId", "secret"} {
		if strings.TrimSpace(v[field]) == "" {
			return nil, Issue(field)
		}
	}
	zone, err := time.LoadLocation(v["display.timezone"])
	if err != nil {
		return nil, Issue("timezone")
	}
	// The application identity pins publications and orders across secret rotation.
	key := fmt.Sprintf("wecom:%x", sha256.Sum256([]byte(tenant+"\x00"+v["corpId"]+"\x00"+v["agentId"])))
	cfg := &Config{}
	cfg.timezone = zone
	cfg.workspace = newConnection(settings{Tenant: tenant, Key: key, Revision: 1, Corp: v["corpId"], Agent: v["agentId"]}, v["secret"])
	return cfg, nil
}

// Discover configured tenants without decrypting credentials in the polling loop.
func (s *Store) SyncTenants(ctx context.Context) ([]string, error) {
	rows, err := s.Core.Pool.Query(ctx, `SELECT tenant_id FROM gov_values
 WHERE scope_key='workspace:0' AND config_key IN ('wecom.corpId','wecom.agentId','wecom.secret')
 AND value_json::jsonb <> '""'::jsonb
 GROUP BY tenant_id HAVING count(DISTINCT config_key)=3 ORDER BY tenant_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var t string
		if err := rows.Scan(&t); err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}

func (s *Store) Check(ctx context.Context, tenant string) error {
	_, err := s.Resolve(ctx, s.Core.Pool, tenant)
	return err
}
func (s *Store) ExpireTokens(now time.Time) {
	s.cache.Range(func(_, value any) bool { value.(snapshot).cfg.ExpireTokens(now); return true })
}
