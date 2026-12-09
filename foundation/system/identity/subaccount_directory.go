package identity

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

func (s *Service) listSubaccounts(ctx context.Context, input contracts.Input) (contracts.Output, error) {
	p, err := subaccountOwner(ctx, s)
	if err != nil {
		return contracts.Output{}, err
	}
	rawAfter, _ := input["after"].(string)
	after, err := subaccountUUID(rawAfter, "after")
	if err != nil {
		return contracts.Output{}, err
	}
	rows, err := s.repo.q.IAMListSubaccounts(ctx, dbgen.IAMListSubaccountsParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, AfterID: after, PageSize: subaccountPageSize + 1,
	})
	if err != nil {
		return contracts.Output{}, safe(err)
	}
	return subaccountDirectory(rows, func(row dbgen.IAMListSubaccountsRow) map[string]any {
		item := map[string]any{"id": row.ID.String(), "name": row.Name, "mode": row.Mode,
			"capabilities": append([]string{}, row.Capabilities...), "status": row.Status,
			"createdAt": row.CreatedAt.Time.UTC().Format(time.RFC3339), "activeKeys": row.ActiveKeys}
		if row.LastUsedAt.Valid {
			item["lastUsedAt"] = row.LastUsedAt.Time.UTC().Format(time.RFC3339)
		}
		return item
	}), nil
}

func (s *Service) listSubaccountKeys(ctx context.Context, input contracts.Input) (contracts.Output, error) {
	p, err := subaccountOwner(ctx, s)
	if err != nil {
		return contracts.Output{}, err
	}
	rawID, _ := input["id"].(string)
	id, err := subaccountUUID(rawID, "id")
	if err != nil {
		return contracts.Output{}, err
	}
	rawAfter, _ := input["after"].(string)
	after, err := subaccountUUID(rawAfter, "after")
	if err != nil {
		return contracts.Output{}, err
	}
	rows, err := s.repo.q.IAMListSubaccountKeys(ctx, dbgen.IAMListSubaccountKeysParams{
		TenantID: p.TenantID, AccountID: p.Account.ID, SubaccountID: id, AfterID: after, PageSize: subaccountPageSize + 1,
	})
	if err != nil {
		return contracts.Output{}, safe(err)
	}
	return subaccountDirectory(rows, func(row dbgen.IAMListSubaccountKeysRow) map[string]any {
		return subaccountKeyData(row.ID, row.Source, row.Fingerprint, row.CreatedAt, row.ExpiresAt, row.RevokedAt, row.Status)
	}), nil
}

func subaccountDirectory[Row any](rows []Row, project func(Row) map[string]any) contracts.Output {
	items := make([]any, 0, min(len(rows), subaccountPageSize))
	data := map[string]any{}
	for index, row := range rows {
		if index == subaccountPageSize {
			data["after"] = items[index-1].(map[string]any)["id"]
			break
		}
		items = append(items, project(row))
	}
	data["items"] = items
	return contracts.Output{Data: data}
}

func subaccountKeyData(id pgtype.UUID, source, fingerprint string, created, expires, revoked pgtype.Timestamptz, status string) map[string]any {
	data := map[string]any{"id": id.String(), "source": source, "fingerprint": fingerprint,
		"createdAt": created.Time.UTC().Format(time.RFC3339), "status": status}
	if expires.Valid {
		data["expiresAt"] = expires.Time.UTC().Format(time.RFC3339)
	}
	if revoked.Valid {
		data["revokedAt"] = revoked.Time.UTC().Format(time.RFC3339)
	}
	return data
}
