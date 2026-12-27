package hr

import (
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	agreementListName = "hr.agreement.list"
	agGet             = "hr.agreement.get"
	agMine            = "hr.agreement.mine"
	agRequest         = "hr.agreement.request"
	agCancel          = "hr.agreement.cancel"
	agUpload          = "hr.agreement.upload"
	agDownload        = "hr.agreement.download"
	agDownloadMine    = "hr.agreement.downloadMine"
	agTemplate        = "hr.agreement.template"
	agPreview         = "hr.agreement.preview"
	agStore           = "hr.agreement.storePreview"
	agSubmit          = "hr.agreement.submit"
	agReserve         = "hr.agreement.reserve"
	agRelease         = "hr.agreement.release"
	agApply           = "hr.agreement.apply"
	agRecord          = "hr.agreement.record"
)

func (p Plugin) agreementEntries() []registry.Entry {
	request := changeInput(fields{
		"previousId": caseKey(), "kind": c.Enum("sign", "renew", "amend", "terminate"),
		"agreementNo": c.ConfidentialField(c.Str(1, 255)), "category": c.Str(1, 255), "employer": c.Str(1, 255),
		"startDate": dateSchema(), "endDate": dateSchema(), "effectiveDate": dateSchema(), "note": c.ConfidentialField(c.Str(0, 2000)),
	}, "kind", "effectiveDate")
	versions := c.Object(fields{"items": c.ConfidentialField(many(c.FreeObject())), "today": dateSchema()}, "items", "today")
	download := c.Object(fields{"id": caseKey(), "fileId": number()}, "id", "fileId")
	original := c.Object(fields{"name": c.ConfidentialField(c.Text()), "mime": c.Text(), "content": c.ConfidentialField(c.Text())}, "name", "mime", "content")
	entries := []registry.Entry{
		p.agreementListEntry(),
		entry(agGet, "Read agreement versions and approval status for one employee", "dossier", c.Object(fields{"id": caseKey()}, "id"), versions, c.Handler{Execute: p.employeeAgreements}),
		entry(agMine, "Read my signed agreements and their history", "", c.Object(fields{}), versions, c.Handler{Execute: p.myAgreements}),
		entry(agRequest, "Prepare a contract signing, renewal, amendment or termination", "write", request, ack(), c.Handler{ExecuteTx: p.requestAgreement}, "hr.agreement.requested"),
		entry(agCancel, "Close an unapplied contract proposal", "write", changeInput(nil), ack(), c.Handler{ExecuteTx: p.cancelAgreement}, "hr.agreement.cancelled"),
		entry(agUpload, "Bind a signed original to an agreement version", "write", changeInput(fields{"name": c.ConfidentialField(c.Str(1, 255)), "content": c.ConfidentialField(c.Text())}, "name", "content"), ack(), c.Handler{ExecuteTx: p.uploadAgreement}, "hr.agreement.uploaded"),
		entry(agDownload, "Download an authorized agreement original", "original", download, original, c.Handler{Execute: p.downloadAgreement}),
		entry(agDownloadMine, "Download my own signed agreement original", "", download, original, c.Handler{Execute: p.downloadMyAgreement}),
		composite(entry(agTemplate, "Prepare the contract approval template draft", "template", c.Object(fields{"hrManagerId": number()}, "hrManagerId"), c.Object(fields{"templateCode": c.Text(), "revision": number()}, "templateCode", "revision"), c.Handler{Execute: p.agreementTemplate}, "hr.agreement.templatePrepared")),
		composite(entry(agPreview, "Preview the contract approval route", "write", changeInput(fields{"applicantDepartmentId": number()}, "applicantDepartmentId"), ack(), c.Handler{Execute: p.previewAgreement}, "hr.agreement.previewed")),
		private(entry(agStore, "Bind the contract preview", "write", changeInput(fields{"binding": c.ConfidentialField(c.FreeObject())}, "binding"), ack(), c.Handler{ExecuteTx: p.storeAgreementPreview}, "hr.agreement.previewBound"), agPreview),
		humanDecision(composite(entry(agSubmit, "Submit the reviewed agreement proposal", "write", changeInput(fields{"previewId": caseKey()}, "previewId"), ack(), c.Handler{Execute: p.submitAgreement}, "hr.agreement.submissionChecked"))),
		private(entry(agReserve, "Reserve a contract approval submission", "write", changeInput(fields{"previewId": caseKey(), "submissionKey": c.Text()}, "previewId", "submissionKey"), ack(), c.Handler{ExecuteTx: p.reserveAgreement}, "hr.agreement.reserved"), agSubmit),
		private(entry(agRelease, "Release an unclaimed contract submission", "write", changeInput(fields{"submissionKey": c.Text()}, "submissionKey"), ack(), c.Handler{ExecuteTx: p.releaseAgreement}, "hr.agreement.released"), agSubmit),
		humanDecision(composite(entry(agApply, "Confirm a signed and approved agreement version", "confirm", changeInput(fields{"signedDate": dateSchema()}, "signedDate"), ack(), c.Handler{Execute: p.applyAgreement}, "hr.agreement.confirmed"))),
		private(entry(agRecord, "Make the approved agreement version effective", "confirm", changeInput(fields{"signedDate": dateSchema(), "instance": caseKey(), "sequence": number()}, "signedDate", "instance", "sequence"), ack(), c.Handler{ExecuteTx: p.recordAgreement}, "hr.agreement.applied"), agApply),
	}
	for i := range entries {
		d := &entries[i].Definition
		d.Entity, d.Entities = agreementEntity, []string{agreementEntity, employee}
		switch d.Name {
		case agGet, agMine, agUpload, agDownload, agDownloadMine:
			d.Entities = append(d.Entities, agreementFileEntity, "file")
		}
		if d.Name == agMine || d.Name == agDownloadMine {
			d.Permission = ""
			d.Authorization = c.AuthorizationAuthenticated
			d.Tags = append(d.Tags, c.AuthenticatedProviderTag)
		}
	}
	return entries
}
