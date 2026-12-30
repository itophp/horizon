package attendance

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"horizon/applications/attendance/engine"
	"horizon/applications/attendance/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen"
)

// A rule's scope is immutable. Corrections append a new effective version.
// Configuration contains working-time policy, never channel credentials.
type schedulePolicy struct {
	FlexibleUntil                                                              string
	OvertimeAfter                                                              int
	MandatoryPay                                                               bool
	ID                                                                         int64
	Name, PayType, EffectiveDate, Windows, Breaks, Weekend, Mode               string
	StandardMinutes, FreeCount, GapMinutes, OutingDays, OvertimeStart          int
	PaidOvertime, SharedLimit, Disabled                                        bool
	CorrectionDays, CorrectionLimit, ExtraCorrectionDays, ExtraCorrectionLimit int
	EmployeeID, DepartmentID, JobID, WecomGroupID                              int64
	EmployeeName, DepartmentName, JobName, ScopeName                           string
}

func (r schedulePolicy) scope() string {
	return fmt.Sprintf("%d/%d/%d", r.EmployeeID, r.DepartmentID, r.JobID)
}
func clockMinutes(v string) (int, error) {
	t, err := time.Parse("15:04", v)
	if err != nil || t.Format("15:04") != v {
		return 0, c.Invalid("attendanceSplit", "time", "")
	}
	return t.Hour()*60 + t.Minute(), nil
}
func parseWindows(s string) ([]engine.Window, error) {
	if s == "" {
		return nil, nil
	}
	var used [1440]bool
	var result []engine.Window
	for _, v := range strings.Split(s, ",") {
		a, b, ok := strings.Cut(strings.TrimSpace(v), "-")
		start, e1 := clockMinutes(strings.TrimSpace(a))
		end, e2 := clockMinutes(strings.TrimSpace(b))
		if !ok || e1 != nil || e2 != nil || start == end {
			return nil, c.Invalid("attendanceWindow", "windows", "")
		}
		for i := start; i != end; i = (i + 1) % 1440 {
			if used[i] {
				return nil, c.Invalid("attendanceWindow", "windows", "")
			}
			used[i] = true
		}
		result = append(result, engine.Window{Start: start, End: end})
	}
	return result, nil
}

func (r schedulePolicy) timing() (engine.WorkRule, error) {
	win, err := parseWindows(r.Windows)
	if err != nil {
		return engine.WorkRule{}, err
	}
	rest, err := parseWindows(r.Breaks)
	if err != nil {
		return engine.WorkRule{}, err
	}
	if r.Mode == "fixed" && len(win) == 0 || r.Mode == "free" && r.FreeCount < 1 {
		return engine.WorkRule{}, c.Invalid("attendanceWindow", "windows", "")
	}
	rule := engine.WorkRule{StandardMinutes: r.StandardMinutes, Windows: win, Breaks: rest, Alternating: r.Weekend == "alternating", OvertimeStart: r.OvertimeStart, PaidOvertime: r.PayType == "monthly" && r.PaidOvertime}
	rule.OvertimeAfter, rule.MandatoryPay = r.OvertimeAfter, r.MandatoryPay
	if r.FlexibleUntil != "" {
		rule.FlexibleUntil, err = clockMinutes(r.FlexibleUntil)
		if err != nil {
			return engine.WorkRule{}, c.Invalid("attendanceWindow", "flexibleUntil", "")
		}
	}
	if r.Mode == "free" {
		rule.FreePunches = r.FreeCount
		rule.MinGapMinutes = r.GapMinutes
		rule.RequiredMinutes = r.StandardMinutes
	}
	return rule, nil
}
func policyInput(in c.Input) (schedulePolicy, error) {
	r := schedulePolicy{Name: str(in, "name"), PayType: str(in, "payType"), EffectiveDate: str(in, "effectiveDate"), Mode: str(in, "mode"), Windows: str(in, "windows"), Breaks: str(in, "breaks"), Weekend: str(in, "weekend"),
		EmployeeID: integer(in, "employeeId"), DepartmentID: integer(in, "departmentId"), JobID: integer(in, "jobId"), WecomGroupID: integer(in, "wecomGroupId"),
		StandardMinutes: int(integer(in, "standardMinutes")), FreeCount: int(integer(in, "freeCount")), GapMinutes: int(integer(in, "gapMinutes")), OutingDays: int(integer(in, "outingDays")),
		CorrectionDays: int(integer(in, "correctionDays")), CorrectionLimit: int(integer(in, "correctionLimit")), ExtraCorrectionDays: int(integer(in, "extraCorrectionDays")), ExtraCorrectionLimit: int(integer(in, "extraCorrectionLimit"))}
	r.PaidOvertime, _ = in["paidOvertime"].(bool)
	r.MandatoryPay, _ = in["mandatoryPay"].(bool)
	r.FlexibleUntil = str(in, "flexibleUntil")
	r.OvertimeAfter = int(integer(in, "overtimeAfter"))
	r.SharedLimit, _ = in["sharedLimit"].(bool)
	if r.Name == "" {
		return r, c.Invalid("required", "name", "")
	}
	if r.EmployeeID != 0 && (r.DepartmentID != 0 || r.JobID != 0) || r.PayType == "hourly" && r.PaidOvertime || r.MandatoryPay && !r.PaidOvertime {
		return r, c.Invalid("attendancePolicy", "name", "")
	}
	start, err := clockMinutes(str(in, "overtimeStart"))
	if err != nil {
		return r, c.Invalid("attendanceWindow", "overtimeStart", "")
	}
	r.OvertimeStart = start
	_, err = r.timing()
	return r, err
}

func (r schedulePolicy) output() object {
	return object{"id": strconv.FormatInt(r.ID, 10), "name": r.Name, "effectiveDate": r.EffectiveDate, "payType": r.PayType, "mode": r.Mode, "windows": r.Windows, "breaks": r.Breaks,
		"standardMinutes": r.StandardMinutes, "weekend": r.Weekend, "overtimeStart": fmt.Sprintf("%02d:%02d", r.OvertimeStart/60, r.OvertimeStart%60),
		"flexibleUntil": r.FlexibleUntil, "overtimeAfter": r.OvertimeAfter, "mandatoryPay": r.MandatoryPay,
		"outingDays": r.OutingDays, "freeCount": r.FreeCount, "gapMinutes": r.GapMinutes, "paidOvertime": r.PaidOvertime, "correctionDays": r.CorrectionDays, "correctionLimit": r.CorrectionLimit,
		"extraCorrectionDays": r.ExtraCorrectionDays, "extraCorrectionLimit": r.ExtraCorrectionLimit, "sharedLimit": r.SharedLimit,
		"employeeId": r.EmployeeID, "jobId": r.JobID, "departmentId": r.DepartmentID, "wecomGroupId": r.WecomGroupID, "employeeName": r.EmployeeName, "departmentName": r.DepartmentName, "jobName": r.JobName,
		"scopeName": r.ScopeName, "revision": r.ID, "disabled": r.Disabled}
}
func (p Plugin) checkAccess(action string) c.Executor {
	return func(ctx context.Context, _ c.Input) (c.Output, error) {
		if _, err := p.authorize(ctx, action); err != nil {
			return c.Output{}, err
		}
		return c.Output{Data: object{"allowed": true}}, nil
	}
}

func readPolicies(ctx context.Context, db dbgen.DBTX, s access) ([]schedulePolicy, error) {
	rows, err := db.Query(ctx, `SELECT id,config,disabled,effective_date::text FROM attendance_policies
 WHERE tenant_id=$1 AND organization_id=$2 ORDER BY effective_date DESC,id DESC`, s.tenant, s.org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var all []schedulePolicy
	for rows.Next() {
		var r schedulePolicy
		var id int64
		var disabled bool
		var date string
		if err = rows.Scan(&id, &r, &disabled, &date); err != nil {
			return nil, err
		}
		r.ID = id
		r.Disabled = disabled
		r.EffectiveDate = date
		all = append(all, r)
	}
	return all, rows.Err()
}

func (p Plugin) listPolicies(ctx context.Context, _ c.Input) (c.Output, error) {
	s, err := p.authorize(ctx, "attendance.policy.list")
	if err != nil {
		return c.Output{}, err
	}
	all, err := readPolicies(ctx, p.Core.Pool, s)
	if err != nil {
		return c.Output{}, err
	}
	items := make([]object, 0, len(all))
	seen := map[string]bool{}
	for _, r := range all {
		key := r.PayType + r.scope()
		if !seen[key] {
			items = append(items, r.output())
			seen[key] = true
		}
	}
	return c.Output{Data: object{"items": items}}, nil
}

func choosePolicy(sorted []schedulePolicy, v port.Posting) (schedulePolicy, bool) {
	// Rows ordered by effective date then revision descending. A disabled
	// version masks only its own scope, never a different employee's rule.
	seen := map[string]bool{}
	highest := -1
	var best schedulePolicy
	for _, r := range sorted {
		if r.PayType != v.PayType || r.EffectiveDate > v.Date || r.EmployeeID != 0 && r.EmployeeID != v.EmployeeID || r.DepartmentID != 0 && r.DepartmentID != v.DepartmentID || r.JobID != 0 && r.JobID != v.JobID {
			continue
		}
		k := r.scope()
		if seen[k] {
			continue
		}
		seen[k] = true
		if r.Disabled {
			continue
		}
		priority := 0
		switch {
		case r.EmployeeID != 0:
			priority = 4
		case r.DepartmentID != 0 && r.JobID != 0:
			priority = 3
		case r.JobID != 0:
			priority = 2
		case r.DepartmentID != 0:
			priority = 1
		}
		if priority > highest {
			best = r
			highest = priority
		}
	}
	return best, highest >= 0
}
func effectivePolicies(ctx context.Context, db dbgen.DBTX, s access, people []port.Posting) (map[dayKey]schedulePolicy, error) {
	all, err := readPolicies(ctx, db, s)
	if err != nil {
		return nil, err
	}
	matched := make(map[dayKey]schedulePolicy, len(people))
	for _, v := range people {
		if r, ok := choosePolicy(all, v); ok {
			matched[dayKey{v.EmployeeID, v.Date}] = r
		}
	}
	return matched, nil
}

func (p Plugin) writePolicy(disable bool) c.TxExecutor {
	return func(ctx context.Context, tx pgx.Tx, in c.Input) (c.Output, error) {
		action, event := "policy.save", policyPublished
		if disable {
			action, event = "policy.disable", policyDisabled
		}
		s, err := p.writeScope(ctx, tx, action)
		if err != nil {
			return c.Output{}, err
		}
		date := str(in, "effectiveDate")
		if err = openDate(ctx, tx, s, date); err != nil {
			return c.Output{}, err
		}
		var r schedulePolicy
		if !disable {
			r, err = policyInput(in)
			if err != nil {
				return c.Output{}, err
			}
		}
		id := str(in, "id")
		if id != "" {
			var old schedulePolicy
			err = tx.QueryRow(ctx, `SELECT config FROM attendance_policies WHERE tenant_id=$1 AND organization_id=$2 AND id::text=$3`, s.tenant, s.org, id).Scan(&old)
			if errors.Is(err, pgx.ErrNoRows) {
				return c.Output{}, c.Problem("not_found")
			}
			if err != nil {
				return c.Output{}, err
			}
			if disable {
				r = old
				r.Disabled = true
				r.EffectiveDate = date
			}
			if old.PayType != r.PayType || old.scope() != r.scope() {
				return c.Output{}, c.Invalid("attendancePolicy", "name", "")
			}
		}
		var prev, first string
		var inactive bool
		err = tx.QueryRow(ctx, `SELECT id::text,effective_date::text,disabled FROM attendance_policies
  WHERE tenant_id=$1 AND organization_id=$2 AND pay_type=$3 AND scope_key=$4 ORDER BY effective_date DESC,id DESC LIMIT 1`, s.tenant, s.org, r.PayType, r.scope()).Scan(&prev, &first, &inactive)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return c.Output{}, err
		}
		if prev != id || date < first || disable && inactive {
			return c.Output{}, c.Problem("conflict")
		}
		if !disable {
			if err = resolvePolicyNames(ctx, tx, s, &r); err != nil {
				return c.Output{}, err
			}
		}
		var created int64
		err = tx.QueryRow(ctx, `INSERT INTO attendance_policies(tenant_id,organization_id,pay_type,scope_key,effective_date,disabled,config,created_by)
    VALUES($1,$2,$3,$4,$5::text::date,$6,$7,$8) RETURNING id`, s.tenant, s.org, r.PayType, r.scope(), date, disable, r, s.actor).Scan(&created)
		if err != nil {
			return c.Output{}, err
		}
		return receipt(created, policyEntity, event), nil
	}
}
