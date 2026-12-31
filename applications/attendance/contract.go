package attendance

import (
	"maps"
	"slices"
	"strconv"

	c "horizon/foundation/kernel/capability/contracts"
	"horizon/foundation/kernel/capability/registry"
)

const version = "1.0.0"

type object = map[string]any
type fields = map[string]*c.Schema

func number() *c.Schema           { return c.Int(1, 1<<53-1) }
func count() *c.Schema            { return c.Int(0, 1<<53-1) }
func many(s *c.Schema) *c.Schema  { return &c.Schema{Type: "array", Items: s} }
func dateSchema() *c.Schema       { return &c.Schema{Type: "string", Format: "date"} }
func required(f fields) *c.Schema { return c.Object(f, slices.Sorted(maps.Keys(f))...) }
func periods() *c.Schema          { return c.Enum("am", "pm", "full", "none") }

func entry(name, title, permission string, input, output *c.Schema, handler c.Handler, events ...string) registry.Entry {
	d := c.Definition{Name: name, Version: version, Domain: "attendance", Title: title, Description: title + " within the current attendance scope.", Layer: c.LayerAtomic, Kind: c.KindSQL, Executor: "go:" + name, Input: input, Output: output,
		Risk: c.RiskLow, Approval: c.ApprovalAuto, ReadOnly: true, TransientResult: true, Tags: []string{"attendance", "read"}}
	if permission == "" {
		d.Authorization = c.AuthorizationAuthenticated
	} else {
		d.Permission = "attendance:" + permission
	}
	if len(events) > 0 {
		d.SuccessEvents = events
		d.Tags = []string{"attendance", "write"}
		d.ReadOnly = false
		d.TransientResult = false
		d.Idempotency = c.Idempotency{Required: true, Scope: "tenant+operation+key"}
		d.Risk = c.RiskMedium
	}
	return registry.Entry{Definition: d, Handler: handler}
}
func private(e registry.Entry, parent string) registry.Entry {
	d := &e.Definition
	d.Permission = ""
	d.Authorization = ""
	d.Risk = c.RiskLow
	d.Tags = []string{"internal-only", "parent:" + parent + "@" + version}
	d.AllowedOrigins = []c.Origin{c.OriginCapability}
	return e
}
func composite(e registry.Entry) registry.Entry {
	e.Definition.Layer = c.LayerOrchestration
	e.Definition.Kind = c.KindExternal
	return e
}
func (p Plugin) Entries() []registry.Entry {
	entries := append(p.mainEntries(), p.intakeEntries()...)
	entries = append(entries, p.requestEntries()...)
	entries = append(entries, p.resultEntries()...)
	entries = append(entries, p.policyEntries()...)
	entries = append(entries, p.checkinRuleEntries()...)
	for i := range entries {
		d := &entries[i].Definition
		if d.Permission != "" || d.Authorization == c.AuthorizationAuthenticated {
			d.Tags = append(d.Tags, c.TagPrivateContext)
		}
		if len(d.Entities) == 0 && d.Entity != "" {
			d.Entities = []string{d.Entity}
		}
	}
	return entries
}
func listInput(search bool) *c.Schema {
	rules := map[string]c.ListFilterRule{"date": {Value: dateSchema(), Conditions: []string{"eq", "gte", "lte"}}}
	if search {
		rules["keyword"] = c.ListFilterRule{Value: c.Str(1, 160), Conditions: []string{"contains"}}
	}
	return c.Object(fields{"filters": c.ListFilters(rules), "page": number(), "pageSize": c.Int(1, 200)})
}
func paged(f fields) *c.Schema {
	return required(fields{"items": c.ConfidentialField(many(required(f))), "page": number(), "pageSize": number(), "total": count()})
}
func receipt(id int64, entity, event string) c.Output {
	return c.Output{Data: object{"id": id}, Events: []c.Event{{Type: event, AggregateType: entity, AggregateID: strconv.FormatInt(id, 10), Payload: object{"id": id}}}}
}

func (p Plugin) mainEntries() []registry.Entry {
	var out []registry.Entry
	add := func(entity string, e registry.Entry) {
		e.Definition.Entity = entity
		out = append(out, e)
	}
	ack := required(fields{"id": number()})
	date := dateSchema()
	text := c.Text()
	reason := c.ConfidentialField(c.Str(1, 1000))
	for _, calendar := range []struct {
		save, list string
		period     *c.Schema
	}{
		{"calendar.save", "calendar.list", periods()},
		{"calendar.revise", "calendar.entries", c.Enum("am", "pm", "full", "none", "makeup")},
	} {
		holiday := fields{"date": date, "period": calendar.period, "label": c.Str(1, 160), "revision": number()}
		add(holidayEntity, entry("attendance."+calendar.save, "Record a company holiday revision", "manage", c.Object(holiday, "date", "label", "period"), ack, c.Handler{ExecuteTx: p.saveHoliday(calendar.save)}, holidayEvent))
		holidayRow := maps.Clone(holiday)
		holidayRow["id"] = text
		add(holidayEntity, entry("attendance."+calendar.list, "List company holidays", "manage", listInput(false), paged(holidayRow), c.Handler{Execute: p.listHolidays(calendar.list)}))
	}
	add(coverageEntity, entry("attendance.coverage.confirm", "Confirm attendance source completeness for a date", "review", required(fields{"date": date, "reason": reason}), ack, c.Handler{ExecuteTx: p.cover}, coverageEvent))
	add(punchEntity, entry("attendance.records.list", "Inspect original attendance records", "read", listInput(true), paged(fields{"id": text, "date": date, "displayName": text, "employeeNo": text, "source": c.Enum("device", "wecom"), "direction": c.Enum("in", "out", "unknown"), "time": text}), c.Handler{Execute: p.records}))
	payType := c.Enum("monthly", "hourly", "pending")
	base := fields{"id": text, "employeeNo": text, "displayName": text, "payType": payType, "date": date, "punches": text, "holiday": periods(), "issue": c.Enum("not_due", "pending", "hourly_pending", "exempt", "clear", "no_card", "missing_in", "missing_out", "review")}
	self := maps.Clone(base)
	self["remind"] = c.Bool()
	personal := paged(self)
	personal.Properties["reminders"] = c.ConfidentialField(many(required(fields{
		"id": text, "date": date, "punches": text, "issue": c.Enum("missing_in", "missing_out", "no_card"),
	})))
	personal.Required = append(personal.Required, "reminders")
	add(punchEntity, entry("attendance.self.list", "Check my daily records and missing punches", "", listInput(false), personal, c.Handler{Execute: p.daysList("")}))
	for _, kind := range []string{"monthly", "hourly"} {
		rule := fields{"effectiveDate": date, "description": c.Str(1, 1000)}
		if kind == "monthly" {
			rule["splitTime"] = c.Str(5, 5)
		}
		row := maps.Clone(rule)
		row["id"] = text
		row["revision"] = number()
		add(ruleEntity, entry("attendance.rule."+kind+"List", "List "+kind+" attendance rule versions", "manage", c.Object(fields{}), required(fields{"items": many(required(row))}), c.Handler{Execute: p.listRules(kind)}))
		add(ruleEntity, entry("attendance.rule."+kind+"Save", "Publish a "+kind+" attendance rule version", "manage", required(rule), ack, c.Handler{ExecuteTx: p.saveRule(kind)}, ruleEvent))
		input := fields{"employeeId": number(), "date": date, "revision": count(), "reason": reason, "basis": c.Str(64, 64)}
		if kind == "monthly" {
			input["attendance"] = periods()
			input["holidayWork"] = periods()
		} else {
			input["minutes"] = count()
			input["holidayMinutes"] = count()
		}
		review := maps.Clone(base)
		maps.Copy(review, input)
		review["attendance"] = periods()
		review["holidayWork"] = periods()
		review["minutes"] = count()
		review["holidayMinutes"] = count()
		review["ready"] = c.Bool()
		review["reason"] = text
		add(recognitionEntity, entry("attendance."+kind+".list", "Review "+kind+" attendance evidence", "review", listInput(true), paged(review), c.Handler{Execute: p.daysList(kind)}))
		add(recognitionEntity, entry("attendance."+kind+".confirm", "Record a "+kind+" determination", "review", required(input), ack, c.Handler{ExecuteTx: p.confirm(kind)}, recognitionEvent))
	}
	month := c.Str(7, 7)
	state := c.Enum("open", "calculated", "closed", "stale")
	summary := required(fields{"month": month, "latestMonth": text, "version": count(), "state": state, "items": c.ConfidentialField(many(required(fields{
		"id": text, "displayName": text, "employeeNo": text, "payType": payType, "department": text, "days": text, "saturdays": text, "target": text, "delta": text, "holidayWork": text, "hours": text, "holidayHours": text, "state": state, "pending": count(),
	})))})
	add(periodEntity, entry("attendance.period.list", "Inspect monthly attendance results", "settle", c.Object(fields{"month": month}), summary, c.Handler{Execute: p.monthList(false)}))
	add(periodEntity, entry("attendance.period.mine", "Read my closed monthly results", "", c.Object(fields{"month": month}), summary, c.Handler{Execute: p.monthList(true)}))
	add(periodEntity, entry("attendance.period.calculate", "Save a monthly attendance calculation", "settle", required(fields{"month": month}), ack, c.Handler{ExecuteTx: p.calculate}, calculatedEvent))
	closeEntry := entry("attendance.period.close", "Close a verified monthly attendance version", "settle", required(fields{"month": month, "version": number()}), ack, c.Handler{ExecuteTx: p.closePeriod}, closedEvent)
	closeEntry.Definition.Risk = c.RiskHigh
	closeEntry.Definition.Approval = c.ApprovalConfirm
	add(periodEntity, closeEntry)
	return out
}
