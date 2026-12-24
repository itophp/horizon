package usage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"horizon/foundation/system/governance"
	"horizon/internal/repository/dbgen"
)

const (
	exchangeRetention = 30 * 24 * time.Hour
	exchangePrefix    = "horizon-ai-v1-"
	exchangeTime      = "20060102T150405.000000Z"
)

// PostgreSQL timestamps have microsecond precision. Use that same UTC instant
// before insertion and after lookup, including in the authenticated file name.
func exchangeName(start time.Time, id string) string {
	return exchangePrefix + start.UTC().Format(exchangeTime) + "-" + id + ".enc"
}

func exchangeScope(account, department, organization int64, binding, portal string) string {
	return fmt.Sprintf("ai-exchange:%d:%d:%d:%q:%q", account, department, organization, binding, portal)
}

// A local trace key must never unlock settings or other protected material.
func exchangeProtector(core *governance.Core) *governance.Core {
	if key := core.Options.LocalAITraceKey; key != nil {
		return &governance.Core{Options: governance.Options{EncryptionKey: key}}
	}
	return core
}

func saveExchange(core *governance.Core, row dbgen.AIModelUsageStartParams, value exchange) error {
	if core.Options.AITraceDir == "" {
		return nil
	}
	name := exchangeName(row.StartedAt.Time, row.ID.String())
	scope := exchangeScope(row.AccountID, row.DepartmentID, row.OrganizationID, row.IdentityBindingID, row.Portal)
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	sealed, err := exchangeProtector(core).Seal(row.TenantID, scope, name, string(raw))
	if err != nil {
		return err
	}
	root, err := os.OpenRoot(core.Options.AITraceDir)
	if err != nil {
		return err
	}
	defer root.Close()
	tmp := name + ".tmp"
	file, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = file.WriteString(sealed); err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err == nil {
		err = root.Rename(tmp, name)
	}
	if err != nil {
		return errors.Join(err, root.Remove(tmp))
	}
	return nil
}

// The usage row must already be authorized for the caller's current identity.
func loadExchange(core *governance.Core, row dbgen.AiModelUsage) (*exchange, string, error) {
	if core.Options.AITraceDir == "" {
		return nil, "disabled", nil
	}
	if !time.Now().Before(row.StartedAt.Time.Add(exchangeRetention)) {
		return nil, "expired", nil
	}
	root, err := os.OpenRoot(core.Options.AITraceDir)
	if err != nil {
		return nil, "", err
	}
	defer root.Close()
	name := exchangeName(row.StartedAt.Time, row.ID.String())
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "missing", nil
	}
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", errors.New("invalid model exchange file")
	}
	sealed, err := root.ReadFile(name)
	if err != nil {
		return nil, "", err
	}
	scope := exchangeScope(row.AccountID, row.DepartmentID, row.OrganizationID, row.IdentityBindingID, row.Portal)
	raw, err := exchangeProtector(core).Unseal(row.TenantID, scope, name, string(sealed))
	if err != nil {
		return nil, "", err
	}
	var value exchange
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return nil, "", err
	}
	return &value, "available", nil
}

// Only remove our exact file names, including interrupted atomic writes.
// File modification time can change during restore and is not the expiry clock.
func exchangeExpired(name string, cutoff time.Time) bool {
	name = strings.TrimSuffix(name, ".tmp")
	stamp, id, ok := strings.Cut(strings.TrimPrefix(name, exchangePrefix), "-")
	if !ok {
		return false
	}
	start, err := time.Parse(exchangeTime, stamp)
	if err != nil || start.After(cutoff) {
		return false
	}
	request, err := uuid.Parse(strings.TrimSuffix(id, ".enc"))
	return err == nil && exchangeName(start, request.String()) == name
}

// PurgeExchanges sweeps only regular files directly in the private trace root.
func PurgeExchanges(ctx context.Context, dir string, now time.Time) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.Open(".")
	if err != nil {
		return err
	}
	defer f.Close()
	cutoff := now.Add(-exchangeRetention)
	var failure error
	for {
		if err := ctx.Err(); err != nil {
			return errors.Join(failure, err)
		}
		files, err := f.ReadDir(256)
		if errors.Is(err, io.EOF) {
			return failure
		}
		if err != nil {
			return errors.Join(failure, err)
		}
		for _, file := range files {
			if file.Type().IsRegular() && exchangeExpired(file.Name(), cutoff) {
				if err := root.Remove(file.Name()); err != nil && !errors.Is(err, os.ErrNotExist) && failure == nil {
					failure = err
				}
			}
		}
	}
}
