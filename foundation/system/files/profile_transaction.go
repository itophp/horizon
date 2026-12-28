package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path"
	"slices"
	"strings"

	"horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"

	"github.com/jackc/pgx/v5"
)

// withTx binds storage-profile and settings reads to the caller's transaction.
// The registered driver registry remains shared with the original service.
func (s *Service) withTx(tx pgx.Tx) *Service {
	core := *s.Core
	core.Q = dbgen.New(tx)
	return &Service{Core: &core, Storage: s.Storage}
}

// PrepareProfileInTx fixes the current storage configuration in an immutable
// profile within the same transaction that creates an upload session.
func (s *Service) PrepareProfileInTx(ctx context.Context, tx pgx.Tx, p *identity.Principal) (Profile, int64, error) {
	if tx == nil {
		return Profile{}, 0, governance.Problem("unavailable")
	}
	return s.withTx(tx).prepareProfile(ctx, p)
}

// ProfileInTx resolves the immutable profile chosen when the upload began.
func (s *Service) ProfileInTx(ctx context.Context, tx pgx.Tx, tenant string, id int64) (Profile, error) {
	if tx == nil {
		return Profile{}, governance.Problem("unavailable")
	}
	return s.withTx(tx).profile(ctx, tenant, id)
}

// Profile resolves a stored profile after the caller has authorized the
// associated business object. It does not itself grant file access.
func (s *Service) Profile(ctx context.Context, tenant string, id int64) (Profile, error) {
	return s.profile(ctx, tenant, id)
}

// UploadBoundInTx validates user-provided content against the same grants,
// scope and upload policy as file.upload. The caller selects a plugin-declared
// purpose and must independently authorize the business object.
func (s *Service) UploadBoundInTx(ctx context.Context, tx pgx.Tx, p *identity.Principal, payload UploadPayload) (dbgen.GovFileRow, error) {
	scope, err := s.Identity.ScopeForInTx(ctx, tx, p, "file.upload", true)
	if err != nil {
		return dbgen.GovFileRow{}, err
	}
	if !mayUpload(p, scope) || !slices.Contains(s.declared, payload.Purpose) {
		return dbgen.GovFileRow{}, contracts.Problem("forbidden")
	}
	mime, data, err := s.withTx(tx).validateUpload(ctx, p, &payload)
	if err != nil {
		return dbgen.GovFileRow{}, err
	}
	row, _, err := s.CreateBoundInTx(ctx, tx, p, payload.Name, mime, payload.Purpose, data)
	return row, err
}

// CreateArchivedInTx stores a private plugin attachment under a durable
// provenance reference. Only a worker may supply that reference. Settings are
// resolved as the worker, without impersonating or reactivating the creator.
func (s *Service) CreateArchivedInTx(ctx context.Context, tx pgx.Tx, creatorID int64, filename, mime, purpose string, data []byte) (dbgen.GovFileRow, func(context.Context) error, error) {
	p, err := identity.Current(ctx)
	if err != nil || p.Account.ID != 0 || creatorID <= 0 || !slices.Contains(s.declared, purpose) {
		return dbgen.GovFileRow{}, nil, contracts.Problem("forbidden")
	}
	return s.createBoundInTx(ctx, tx, p, creatorID, filename, mime, purpose, data)
}

// CreateBoundInTx stores one already authorized business file using the shared
// immutable storage profile under the given declared purpose. The caller
// remains responsible for the business binding and capability audit.
func (s *Service) CreateBoundInTx(ctx context.Context, tx pgx.Tx, p *identity.Principal, filename, mime, purpose string, data []byte) (dbgen.GovFileRow, func(context.Context) error, error) {
	return s.createBoundInTx(ctx, tx, p, p.Account.ID, filename, mime, purpose, data)
}

func (s *Service) createBoundInTx(ctx context.Context, tx pgx.Tx, p *identity.Principal, ownerID int64, filename, mime, purpose string, data []byte) (dbgen.GovFileRow, func(context.Context) error, error) {
	filename = strings.TrimSpace(path.Base(strings.ReplaceAll(filename, "\\", "/")))
	if tx == nil {
		return dbgen.GovFileRow{}, nil, contracts.Invalid("fileTransaction", "", "")
	}
	if filename == "" || filename == "." || filename == ".." || strings.ContainsAny(filename, "\r\n\x00") {
		return dbgen.GovFileRow{}, nil, contracts.Invalid("fileName", "name", "")
	}
	if mime == "" {
		return dbgen.GovFileRow{}, nil, contracts.Invalid("required", "mime", "")
	}
	if len(data) == 0 {
		return dbgen.GovFileRow{}, nil, contracts.Invalid("required", "content", "")
	}
	if !s.HasPurpose(purpose) {
		return dbgen.GovFileRow{}, nil, contracts.Invalid("unknownPurpose", "purpose", "")
	}
	service := s.withTx(tx)
	profile, version, err := service.prepareProfile(ctx, p)
	if err != nil {
		return dbgen.GovFileRow{}, nil, err
	}
	driver, err := service.Storage.Get(profile.Driver)
	if err != nil {
		return dbgen.GovFileRow{}, nil, err
	}
	storageKey, err := governance.Token()
	if err != nil {
		return dbgen.GovFileRow{}, nil, err
	}
	if err = driver.Write(ctx, profile, storageKey, bytes.NewReader(data)); err != nil {
		return dbgen.GovFileRow{}, nil, err
	}
	cleanup := func(cancelContext context.Context) error {
		return driver.Delete(cancelContext, profile, storageKey)
	}
	sum := sha256.Sum256(data)
	id, err := service.Q.GovCreateFile(ctx, dbgen.GovCreateFileParams{
		TenantID: p.TenantID, OwnerID: ownerID, OrganizationID: p.Account.OrganizationID,
		DepartmentID: p.Account.DepartmentID, StorageProfileID: version, StorageKey: storageKey,
		Name: filename, Mime: mime, Size: int64(len(data)), Purpose: purpose,
		Sha256: hex.EncodeToString(sum[:]),
	})
	if err != nil {
		_ = cleanup(context.WithoutCancel(ctx))
		return dbgen.GovFileRow{}, nil, err
	}
	row, err := service.boundFile(ctx, p.TenantID, ownerID, id, purpose)
	if err != nil {
		_ = cleanup(context.WithoutCancel(ctx))
		return dbgen.GovFileRow{}, nil, err
	}
	return row, cleanup, nil
}

// OwnedBoundFile loads metadata scoped to the trusted caller and the business
// purpose selected by the calling module. The module authorizes the action.
func (s *Service) OwnedBoundFile(ctx context.Context, p *identity.Principal, id int64, purpose string) (dbgen.GovFileRow, error) {
	return s.boundFile(ctx, p.TenantID, p.Account.ID, id, purpose)
}

func (s *Service) boundFile(ctx context.Context, tenant string, ownerID, id int64, purpose string) (dbgen.GovFileRow, error) {
	row, err := s.Q.GovOwnedFileByPurpose(ctx, dbgen.GovOwnedFileByPurposeParams{
		TenantID: tenant, ID: id, OwnerID: ownerID, Purpose: purpose,
	})
	return dbgen.GovFileRow(row), err
}

// ReadBound returns the bytes of a file after the calling business module has
// authorized its resource-specific binding.
func (s *Service) ReadBound(ctx context.Context, tenant string, row dbgen.GovFileRow) ([]byte, error) {
	return s.read(ctx, tenant, row)
}

// ReadBoundInTx keeps the private file's storage-profile lookup in the
// transaction that verified the business attachment and its owner.
func (s *Service) ReadBoundInTx(ctx context.Context, tx pgx.Tx, tenant string, row dbgen.GovFileRow) ([]byte, error) {
	if tx == nil {
		return nil, governance.Problem("unavailable")
	}
	return s.withTx(tx).read(ctx, tenant, row)
}

// SettingInTx reads a registered shared setting using the active transaction.
func (s *Service) SettingInTx(ctx context.Context, tx pgx.Tx, p *identity.Principal, key string) (string, error) {
	if tx == nil {
		return "", governance.Problem("unavailable")
	}
	return s.withTx(tx).Setting(ctx, p, key)
}

func (s *Service) prepareProfile(ctx context.Context, p *identity.Principal) (Profile, int64, error) {
	profile, err := s.currentProfile(ctx, p)
	if err != nil {
		return Profile{}, 0, err
	}
	driver, err := s.Storage.Get(profile.Driver)
	if err != nil {
		return Profile{}, 0, err
	}
	if err = driver.Validate(ctx, profile); err != nil {
		return Profile{}, 0, err
	}
	configRaw, err := json.Marshal(profile)
	if err != nil {
		return Profile{}, 0, err
	}
	stored := profile
	stored.Parameters = map[string]string{}
	for k, v := range profile.Parameters {
		stored.Parameters[k] = v
	}
	for _, field := range driver.Descriptor().Fields {
		if field.Secret {
			stored.Parameters[field.Key], err = s.Seal(p.TenantID, "storage-profile", field.Key, stored.Parameters[field.Key])
			if err != nil {
				return Profile{}, 0, err
			}
		}
	}
	encoded, err := json.Marshal(stored)
	if err != nil {
		return Profile{}, 0, err
	}
	version, err := s.Q.GovEnsureStorageProfile(ctx, dbgen.GovEnsureStorageProfileParams{
		TenantID: p.TenantID, Driver: profile.Driver, ConfigHash: governance.Hash(string(configRaw)), Config: encoded})
	if err != nil {
		return Profile{}, 0, err
	}
	return profile, version, nil
}
