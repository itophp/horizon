package attendance

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// Only private children of the synchronous orchestrator exchange this
// snapshot. Neither the operator nor a tool supplies identities or punches.
type checkinSnapshot struct {
	Tenant, From, Until, Zone, Connection string
	Actor, Org                            int64
	RosterDigest                          string
	Records                               []port.Checkin
}

func (p Plugin) syncWecom(ctx context.Context, in c.Input) (c.Output, error) {
	snapshot, err := p.child(ctx, wecomFetchName, in)
	if err != nil {
		return c.Output{}, err
	}
	reply, err := p.child(ctx, wecomRecordName, snapshot)
	if err != nil {
		return c.Output{}, err
	}
	return batchOutput(reply, "attendance.wecom.synchronized"), nil
}

func (p Plugin) checkinRoster(ctx context.Context, db dbgen.DBTX, s access, b intakeBatch) ([]port.Person, port.CheckinFeed, error) {
	people, err := p.People.List(ctx, db, s.tenant, s.org, b.from, b.until)
	if err != nil {
		return nil, port.CheckinFeed{}, err
	}
	ids := make([]int64, 0, len(people))
	for _, e := range people {
		if e.AccountID != 0 {
			ids = append(ids, e.AccountID)
		}
	}
	feed, err := p.Checkins.CheckinFeed(ctx, db, s.tenant, s.org, ids)
	return people, feed, err
}

func (p Plugin) fetchWecom(ctx context.Context, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, wecomSyncName)
	if err != nil {
		return c.Output{}, err
	}
	b, err := p.intakeWindow(ctx, p.Core.Pool, s, in, "wecom")
	if err != nil {
		return c.Output{}, err
	}
	from, end, err := b.window()
	if err != nil {
		return c.Output{}, err
	}
	people, feed, err := p.checkinRoster(ctx, p.Core.Pool, s, b)
	if err != nil {
		return c.Output{}, err
	}
	rows, err := feed.Read(ctx, from, end)
	if err != nil {
		return c.Output{}, err
	}
	data, err := json.Marshal(checkinSnapshot{Tenant: s.tenant, Org: s.org, Actor: s.actor, From: b.from, Until: b.until, Zone: b.zone.String(),
		Connection: feed.Connection, RosterDigest: checkinRosterDigest(people, feed.Members), Records: rows})
	if err != nil {
		return c.Output{}, err
	}
	return c.Output{Data: object{"snapshot": string(data)}}, nil
}

// Keep the HR directory and member links out of Gateway payloads. Recheck
// the identities and the applicable employment intervals before committing.
func checkinRosterDigest(people []port.Person, members map[int64]string) string {
	return c.Digest(c.Input{"roster": people, "links": members})
}

func (b *intakeBatch) loadWecom(people []port.Person, members map[int64]string, records []port.Checkin) error {
	accounts := map[int64]string{}
	for _, e := range people {
		if members[e.AccountID] == "" {
			b.lines = append(b.lines, intakeLine{Line: len(b.lines) + 1, EmployeeNo: e.EmployeeNo, Direction: "unknown", Status: "error", Issue: "unbound"})
		} else {
			accounts[e.AccountID] = e.EmployeeNo
		}
	}
	for _, item := range records {
		no, ok := accounts[item.AccountID]
		if !ok {
			return c.Problem("conflict")
		}
		b.lines = append(b.lines, intakeLine{Line: len(b.lines) + 1, EmployeeNo: no, PersonNo: members[item.AccountID],
			PunchedAt: item.At.In(b.zone).Format(time.RFC3339Nano), Direction: item.Direction, SourceType: item.Kind,
			Detail: checkinDetail{Exception: item.Exception, StandardTime: item.StandardTime, GroupID: item.GroupID, ScheduleID: item.ScheduleID, TimelineID: item.TimelineID}})
	}
	b.match(people)
	return nil
}

func (p Plugin) recordWecom(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, wecomSyncName)
	if err != nil {
		return c.Output{}, err
	}
	var snap checkinSnapshot
	if err = json.Unmarshal([]byte(str(in, "snapshot")), &snap); err != nil {
		return c.Output{}, err
	}
	if snap.Tenant != s.tenant || snap.Org != s.org || snap.Actor != s.actor {
		return c.Output{}, c.Problem("forbidden")
	}
	if err = lockOrg(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	zone, err := p.zone(ctx, tx, s.tenant)
	if err != nil {
		return c.Output{}, err
	}
	b := intakeBatch{source: "wecom", zone: zone, from: snap.From, until: snap.Until, connection: snap.Connection, lines: []intakeLine{}}
	people, feed, err := p.checkinRoster(ctx, tx, s, b)
	if err != nil {
		return c.Output{}, err
	}
	if snap.Zone != zone.String() || feed.Connection != snap.Connection || snap.RosterDigest != checkinRosterDigest(people, feed.Members) {
		return c.Output{}, c.Problem("conflict")
	}
	if err = b.loadWecom(people, feed.Members, snap.Records); err != nil {
		return c.Output{}, err
	}
	if err = b.classify(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	if err = b.create(ctx, tx, s, "committed"); err != nil {
		return c.Output{}, err
	}
	if err = b.insertPunches(ctx, tx, s); err != nil {
		return c.Output{}, err
	}
	return batchOutput(b.result("committed"), "attendance.wecom.recorded"), nil
}
