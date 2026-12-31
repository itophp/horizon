//go:build integration

package tests

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"io"
	"strings"
	"testing"

	"horizon/applications/hr"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestHRTemporaryWorkers(t *testing.T) {
	var personnel hr.Plugin
	f := newHire(t, func(p *hr.Plugin) { personnel = *p })
	const worker = "hr.temporaryWorker."
	input := hrObj{"employeeNo": "L0034", "startDate": "2020-01-01", "departmentId": f.production, "profile": hrObj{"name": "=TEST", "phone": "00123456", "idNumber": "012345678910123456", "address": "Home & office", "company": "Plant", "dormitory": "yes"}}
	result, err := f.callWith(t, f.root, worker+"create", input, "temp-worker-create", c.OriginHumanUI)
	succeeded(t, result, err)
	replay, err := f.callWith(t, f.root, worker+"create", input, "temp-worker-create", c.OriginHumanUI)
	if err != nil || !replay.Replayed || len(result.EventIDs) != 1 {
		t.Fatal("creation replay", replay, err)
	}
	id := decodePayload[hrObj](t, result.Data)["id"]
	detail := f.run(t, worker+"get", hrObj{"id": id})
	if detail["address"] != "Home & office" || detail["employeeNo"] != "L0034" {
		t.Fatal("detail", detail)
	}
	input["employeeNo"] = "l0034"
	if _, err = f.call(t, f.root, worker+"create", input); err == nil {
		t.Fatal("duplicate number")
	}
	row := hrObj{"rowId": 1, "values": hrObj{"employeeNo": "l0034", "name": "Regular", "actualDate": "2020-02-02", "departmentId": f.production, "supervisorId": f.manager, "job": "Operator", "employment": "Permanent", "category": "Production"}}
	failed, err := f.call(t, f.root, "hr.employee.import", hrObj{"rows": []any{row}})
	rejected(t, failed, err, "conflict")
	if f.run(t, "hr.employee.list", hrObj{"view": "staff"})["total"] != float64(0) || f.writer.creates != 0 {
		t.Fatal("temporary worker leaked into employee register")
	}
	row["values"].(hrObj)["employeeNo"] = "staff-01"
	f.run(t, "hr.employee.import", hrObj{"rows": []any{row}})
	// Simulate upgrading a register that predates the shared number index.
	if _, err = f.pool.Exec(t.Context(), "DELETE FROM hr_person_numbers WHERE tenant_id='tenant-a' AND NOT temporary AND employee_no='staff-01'"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = personnel.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	input["employeeNo"] = "STAFF-01"
	if _, err = f.call(t, f.root, worker+"create", input); err == nil {
		t.Fatal("accepted existing employee number")
	}
	input["employeeNo"] = "0007"
	f.run(t, worker+"create", input)
	filter := []any{hrObj{"key": "company", "condition": "contains", "value": "plant"}}
	list := f.run(t, worker+"list", hrObj{"view": "active", "pageSize": 1, "filters": filter})
	items := list["items"].([]any)
	if len(items) != 1 || list["total"] != float64(2) {
		t.Fatal(list)
	}
	masked := items[0].(hrObj)
	if masked["phone"] != "****3456" || masked["idNumber"] != "****3456" || masked["address"] != nil {
		t.Fatal("sensitive projection", masked)
	}
	export := f.run(t, worker+"export", hrObj{"view": "active", "filters": filter})
	if export["count"] != float64(2) {
		t.Fatal("export paginated")
	}
	data, err := base64.StdEncoding.DecodeString(export["content"].(string))
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := z.Open("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer sheet.Close()
	body, err := io.ReadAll(sheet)
	if err != nil || !strings.Contains(string(body), "0007") || !strings.Contains(string(body), "Home &amp; office") || !strings.Contains(string(body), "012345678910123456") || strings.Contains(string(body), "<f>") {
		t.Fatal("invalid Excel data", err)
	}
	noDetail := f.account(t, "temporary-export-only", worker+"list", worker+"export")
	if _, err = f.call(t, noDetail, worker+"export", hrObj{"view": "all"}); err == nil {
		t.Fatal("exported without dossier access")
	}
	limited := f.account(t, "temporary-list", worker+"list")
	f.ok(t, limited, worker+"list", hrObj{"view": "active"})
	for action, params := range map[string]hrObj{"get": {"id": id}, "export": {"view": "active"}, "end": {"id": id, "revision": 1, "endDate": "2020-04-01"}} {
		if _, err = f.call(t, limited, worker+action, params); err == nil {
			t.Fatal("read-only account allowed", action)
		}
	}
	editor := f.account(t, "temporary-edit-only", worker+"get", worker+"update")
	if _, err = f.call(t, editor, worker+"update", hrObj{"id": id, "revision": 1, "startDate": "2020-01-01", "endDate": "2020-03-01", "profile": hrObj{"name": "Renamed"}}); err == nil {
		t.Fatal("edit permission bypassed end permission")
	}
	other := f.foreignHR(t)
	if _, err = f.call(t, other, worker+"get", hrObj{"id": id}); err == nil {
		t.Fatal("cross tenant")
	}
	f.run(t, worker+"update", hrObj{"id": id, "revision": 1, "startDate": "2020-01-01", "endDate": "", "profile": hrObj{"name": "Renamed"}})
	for _, r := range []hrObj{{"id": id, "revision": 1, "endDate": "2020-02-01"}, {"id": id, "revision": 2, "endDate": "2019-01-01"}} {
		if _, err = f.call(t, f.root, worker+"end", r); err == nil {
			t.Fatal("invalid end", r)
		}
	}
	f.run(t, worker+"end", hrObj{"id": id, "revision": 2, "endDate": "2020-01-01"})
	if f.run(t, worker+"list", hrObj{"view": "departed"})["total"] != float64(1) {
		t.Fatal("departure")
	}
	f.run(t, worker+"create", hrObj{"employeeNo": "007", "startDate": "2099-01-01", "profile": hrObj{"name": "Future"}})
	if f.run(t, worker+"export", hrObj{"view": "all"})["count"] != float64(3) {
		t.Fatal("all states export omitted workers")
	}
	if f.run(t, worker+"list", hrObj{"view": "upcoming"})["total"] != float64(1) {
		t.Fatal("missing future worker")
	}
	// Race both inserts at the database boundary, independently of UI prechecks.
	results := make(chan error, 2)
	for _, stmt := range []string{
		`INSERT INTO hr_temporary_workers(tenant_id,organization_id,owner_id,employee_no,profile,start_date)
		  SELECT tenant_id,organization_id,owner_id,'Race-7',profile,start_date FROM hr_temporary_workers WHERE tenant_id='tenant-a' LIMIT 1`,
		`INSERT INTO hr_employees(tenant_id,organization_id,owner_id,confirmed_by,employee_no,assignment,provision,actual_date)
		 SELECT tenant_id,organization_id,owner_id,confirmed_by,'RACE-7',assignment,provision,actual_date FROM hr_employees WHERE tenant_id='tenant-a' LIMIT 1`,
	} {
		go func() { _, err := f.pool.Exec(t.Context(), stmt); results <- err }()
	}
	first, second := <-results, <-results
	if (first == nil) == (second == nil) {
		t.Fatalf("expected exactly one successful reservation: %v / %v", first, second)
	}
	var owners int
	if err = f.pool.QueryRow(t.Context(), `SELECT count(*) FROM hr_person_numbers WHERE tenant_id='tenant-a' AND lower(employee_no)='race-7'`).Scan(&owners); err != nil || owners != 1 {
		t.Fatal("reservation", owners, err)
	}
	if f.run(t, worker+"get", hrObj{"id": id})["name"] != "Renamed" {
		t.Fatal("lost history")
	}
}
