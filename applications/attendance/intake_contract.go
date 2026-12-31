package attendance

import (
	"maps"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const (
	devicePreviewName = "attendance.device.preview"
	deviceCommitName  = "attendance.device.commit"
	wecomSyncName     = "attendance.wecom.sync"
	wecomFetchName    = "attendance.wecom.fetch"
	wecomRecordName   = "attendance.wecom.record"
	hrmSyncName       = "attendance.hrm.sync"
	hrmFetchName      = "attendance.hrm.fetch"
	hrmRecordName     = "attendance.hrm.record"
	hrmListName       = "legacyHrm.attLog.list"
	batchListName     = "attendance.batch.list"
	batchGetName      = "attendance.batch.get"
)

func (p Plugin) intakeEntries() []registry.Entry {
	n := count()
	fieldsOut := fields{"id": number(), "status": c.Enum("preview", "committed"), "total": n, "matched": n, "duplicates": n, "conflicts": n, "errors": n}
	result := required(maps.Clone(fieldsOut))
	maps.Copy(fieldsOut, fields{"source": c.Enum("device", "wecom"), "from": dateSchema(), "until": dateSchema(), "devices": c.Text(), "createdAt": c.Text()})
	summary := required(maps.Clone(fieldsOut))
	line := required(fields{"line": number(), "employeeNo": c.Text(), "deviceId": c.Text(), "personNo": c.Text(), "punchedAt": c.Text(), "direction": c.Enum("in", "out", "unknown"), "sourceNo": c.Text(), "sourceType": c.Text(),
		"status": c.Enum("new", "duplicate", "conflict", "error"), "issue": c.Enum("ok", "columns", "device", "person", "time", "direction", "mapping", "employee", "changed", "outside", "unbound")})
	fieldsOut["items"] = c.BusinessField(many(line))
	detail := required(fieldsOut)
	dates := required(fields{"from": dateSchema(), "until": dateSchema()})
	device := required(fields{"from": dateSchema(), "until": dateSchema(), "devices": c.Text(), "csv": c.BusinessField(c.Text())})
	snapshot := required(fields{"snapshot": c.BusinessField(c.Text())})
	legacySource := func(c.Input) ([]c.Activation, error) {
		return []c.Activation{{Installation: "builtin:legacyhrm", Application: "legacyhrm"}}, nil
	}
	entries := []registry.Entry{
		composite(entry(hrmSyncName, "Read time clock punches from the original HRM system", "import", dates, result, c.Handler{Execute: p.syncHRM, ActivationSources: legacySource}, "attendance.hrm.synchronized")),
		private(entry(hrmFetchName, "Read eligible employees for HRM punch synchronization", "import", dates, snapshot, c.Handler{Execute: p.fetchHRM}), hrmSyncName),
		private(entry(hrmRecordName, "Record an HRM device snapshot", "import", snapshot, result, c.Handler{ExecuteTx: p.recordHRM, ActivationSources: legacySource}, "attendance.hrm.recorded"), hrmSyncName),
		entry(devicePreviewName, "Review device punches, duplicates and employee links", "import", device, result, c.Handler{ExecuteTx: p.previewDevice}, "attendance.device.previewed"),
		entry(deviceCommitName, "Import an unchanged device preview", "import", c.Object(fields{"batchId": number()}, "batchId"), result, c.Handler{ExecuteTx: p.commitDevice}, "attendance.device.imported"),
		composite(entry(wecomSyncName, "Synchronize observed WeCom punches", "import", dates, result, c.Handler{Execute: p.syncWecom}, "attendance.wecom.synchronized")),
		private(entry(wecomFetchName, "Read a verified WeCom check-in snapshot", "import", dates, snapshot, c.Handler{Execute: p.fetchWecom}), wecomSyncName),
		private(entry(wecomRecordName, "Record a verified check-in snapshot", "import", snapshot, result, c.Handler{ExecuteTx: p.recordWecom}, "attendance.wecom.recorded"), wecomSyncName),
		entry(batchListName, "Review attendance import coverage and exceptions", "import", c.Object(fields{"source": c.Enum("device", "wecom")}), required(fields{"items": many(summary), "total": n}), c.Handler{Execute: p.listBatches}),
		entry(batchGetName, "Inspect the source rows of an attendance batch", "import", c.Object(fields{"id": c.Text()}, "id"), detail, c.Handler{Execute: p.batchDetail}),
	}
	for i := range entries {
		d := &entries[i].Definition
		d.Entity = batchEntity
		d.Entities = []string{batchEntity}
		switch d.Name {
		case batchGetName:
			d.ObjectKey = batchEntity
		case hrmFetchName:
			d.Entities = append(d.Entities, "hr_employee")
			d.Kind = c.KindService
		case wecomFetchName:
			d.Kind = c.KindService
		case devicePreviewName, deviceCommitName, wecomRecordName, wecomSyncName, hrmRecordName, hrmSyncName:
			d.ObjectKey = batchEntity
			d.ObjectEvents = d.SuccessEvents
			d.Entities = append(d.Entities, punchEntity, "hr_employee")
		}
	}
	return append(entries, p.ruleFeedEntries()...)
}
