package hr

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
	"horizon/foundation/system/files"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
	"horizon/internal/repository/dbgen"
	"horizon/internal/repository/dbgen/hrdb"
)

const purpose = "hr_document"

func (p Plugin) fileEntries() []registry.Entry {
	uploaded := ack()
	uploaded.Properties["fileId"] = number()
	entries := []registry.Entry{
		entry(uploadName, "Attach a private HR document", "write", changeInput(fields{"name": c.ConfidentialField(c.Str(1, 255)), "category": c.Enum(registration.Materials...), "content": c.ConfidentialField(c.Text())}, "name", "category", "content"), uploaded, c.Handler{ExecuteTx: p.upload}, "hr.document.uploaded"),
		entry(downloadName, "Read the original document of an authorized dossier", "original", c.Object(fields{"id": caseKey(), "fileId": number()}, "id", "fileId"), c.Object(fields{"name": c.ConfidentialField(c.Text()), "mime": c.Text(), "content": c.ConfidentialField(c.Text())}, "name", "mime", "content"), c.Handler{Execute: p.download}),
		entry(inspectName, "Verify a supporting document or request replacement", "original", changeInput(fields{"fileId": number(), "verification": c.Enum("verified", "replace")}, "fileId", "verification"), ack(), c.Handler{ExecuteTx: p.inspect}, "hr.document.verified"),
	}
	return append(entries, p.aiEntries()...)
}
func (p Plugin) upload(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.current(ctx, tx, uploadName, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.stage == "cancelled" {
		return c.Output{}, c.Problem("conflict")
	}
	fileID, cleanup, err := p.newHRFile(ctx, tx, in, r.actor, purpose)
	if err != nil {
		return c.Output{}, err
	}
	category := str(in, "category")
	err = hrdb.New(tx).BindDocument(ctx, hrdb.BindDocumentParams{TenantID: r.tenant, OnboardingID: r.id, FileID: fileID, Category: category})
	var out c.Output
	if err == nil {
		out, err = r.store(ctx, tx, "hr.document.uploaded", object{"fileId": fileID, "category": category})
	}
	if err != nil {
		return c.Output{}, errors.Join(err, cleanup(context.WithoutCancel(ctx)))
	}
	out.Data.(object)["fileId"] = fileID
	return out, nil
}

func (p Plugin) newHRFile(ctx context.Context, tx pgx.Tx, in c.Input, actorID int64, filePurpose string) (int64, func(context.Context) error, error) {
	store, actor, data, err := p.readHRUpload(ctx, tx, in, actorID)
	if err != nil {
		return 0, nil, err
	}
	name := str(in, "name")
	mime, err := files.ValidateAttachment(name, data)
	if err != nil {
		return 0, nil, err
	}
	row, cleanup, err := store.CreateBoundInTx(ctx, tx, actor, name, mime, filePurpose, data)
	if err != nil {
		return 0, nil, err
	}
	return row.ID, cleanup, nil
}

// Recognition checks the same upload policy without creating a file. A later
// submission checks the current policy inside the transaction that binds it.
func (p Plugin) readHRUpload(ctx context.Context, tx pgx.Tx, in c.Input, actorID int64) (*files.Service, *identity.Principal, []byte, error) {
	store, ok := p.Core.Logos.(*files.Service)
	if !ok {
		return nil, nil, nil, c.Problem("unavailable")
	}
	actor, s, err := store.Identity.Authorize(ctx, "file.upload", true)
	if err != nil {
		return nil, nil, nil, err
	}
	if !s.All && s.OwnID != actorID && !governance.HasInt(s.OrgIDs, actor.Account.OrganizationID) && !governance.HasInt(s.DeptIDs, actor.Account.DepartmentID) {
		return nil, nil, nil, c.Problem("forbidden")
	}
	setting := func(key string) (string, error) {
		if tx == nil {
			return store.Setting(ctx, actor, key)
		}
		return store.SettingInTx(ctx, tx, actor, key)
	}
	name := str(in, "name")
	raw, err := setting("files.extensions")
	if err != nil {
		return nil, nil, nil, err
	}
	var allowed []string
	if err = json.Unmarshal([]byte(raw), &allowed); err != nil {
		return nil, nil, nil, err
	}
	if !governance.Has(allowed, strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")) {
		return nil, nil, nil, c.Invalid("blockedExtension", "name", "")
	}
	raw, err = setting("files.maxBytes")
	if err != nil {
		return nil, nil, nil, err
	}
	limit, err := governance.Number(raw)
	if err != nil {
		return nil, nil, nil, err
	}
	data, err := base64.StdEncoding.DecodeString(in["content"].(string))
	if err != nil {
		return nil, nil, nil, c.Invalid("fileContentMismatch", "content", "")
	}
	if int64(len(data)) > limit {
		return nil, nil, nil, c.Invalid("maxBytes", "content", strconv.FormatInt(limit, 10))
	}
	return store, actor, data, nil
}

func (p Plugin) original(ctx context.Context, r record, id int64, resume bool) (string, string, []byte, error) {
	store, ok := p.Core.Logos.(*files.Service)
	if !ok {
		return "", "", nil, c.Problem("unavailable")
	}
	file, err := hrdb.New(p.Core.Pool).DocumentFile(ctx, hrdb.DocumentFileParams{TenantID: r.tenant, OnboardingID: r.id, FileID: id})
	if err != nil {
		return "", "", nil, readError(err)
	}
	if resume && file.Category != "resume" {
		return "", "", nil, c.Invalid("hrResumeRequired", "fileId", "")
	}
	// The owner comes exclusively from the tenant + case + purpose join. Cross-HR
	// reads are authorized on the business record, never on an unbound file ID.
	row, err := dbgen.New(p.Core.Pool).GovOwnedFileByPurpose(ctx, dbgen.GovOwnedFileByPurposeParams{TenantID: r.tenant, OwnerID: file.OwnerID, ID: id, Purpose: purpose})
	if err != nil {
		return "", "", nil, readError(err)
	}
	data, err := store.ReadBound(ctx, r.tenant, dbgen.GovFileRow(row))
	return row.Name, row.Mime, data, err
}
func (p Plugin) download(ctx context.Context, in c.Input) (c.Output, error) {
	r, err := p.load(ctx, p.Core.Pool, downloadName, str(in, "id"), false)
	if err != nil {
		return c.Output{}, err
	}
	name, mime, data, err := p.original(ctx, r, integer(in, "fileId"), false)
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"name": name, "mime": mime, "content": base64.StdEncoding.EncodeToString(data)}}, nil
}
func (p Plugin) inspect(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	r, err := p.current(ctx, tx, inspectName, in)
	if err != nil {
		return c.Output{}, err
	}
	if r.stage == "cancelled" {
		return c.Output{}, c.Problem("conflict")
	}
	id, v := integer(in, "fileId"), str(in, "verification")
	n, err := hrdb.New(tx).VerifyDocument(ctx, hrdb.VerifyDocumentParams{TenantID: r.tenant, OnboardingID: r.id, FileID: id, Verification: v, VerifiedBy: r.actor})
	if err != nil {
		return c.Output{}, err
	}
	if n != 1 {
		return c.Output{}, c.Problem("conflict")
	}
	return r.store(ctx, tx, "hr.document.verified", object{"fileId": id, "verification": v})
}

func (p Plugin) aiUser(ctx context.Context, in c.Input, action string) (*identity.Principal, record, error) {
	r, err := p.load(ctx, p.Core.Pool, action, str(in, "id"), false)
	if err != nil {
		return nil, r, err
	}
	if r.revision != integer(in, "revision") || r.stage == "cancelled" || r.stage == "confirmed" {
		return nil, r, c.Problem("conflict")
	}
	a, err := identity.Current(ctx)
	if err != nil {
		return nil, r, err
	}
	if !a.CanPermanent("assistant:use") {
		return nil, r, c.Problem("forbidden")
	}
	for _, name := range []string{getName, saveName} {
		s, err := p.authorize(ctx, name)
		if err != nil {
			return nil, r, err
		}
		if !s.all && r.owner != s.actor {
			return nil, r, c.Problem("forbidden")
		}
	}
	return a, r, nil
}
