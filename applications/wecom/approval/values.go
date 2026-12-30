package approval

import (
	"strings"

	"horizon/applications/approval/port"
	"horizon/applications/wecom/channel"
	c "horizon/foundation/kernel/capability/contracts"
)

// Freeze authorized directory mappings before digesting the plan. File IDs
// are resolved later during upload, so encode the same plan again at submit.
type mappedContacts struct {
	members, departments map[int64]string
}

func (m mappedContacts) resolve(fields []port.Content) error {
	for _, f := range fields {
		for _, ref := range f.Contacts {
			if f.Kind == "member" {
				if m.members[ref.ID] == "" {
					return c.Invalid("wecomFormMember", "values", "member")
				}
			} else if m.departments[ref.ID] == "" {
				return c.Invalid("approvalMapping", "values", "department")
			}
		}
		for _, row := range f.Rows {
			if err := m.resolve(row); err != nil {
				return err
			}
		}
	}
	return nil
}

// Punch corrections and shift changes are displayed on ordinary approval
// forms. Their structured values stay in the local submission snapshot.
func attendanceText(f port.Content) string {
	var lines []string
	add := func(label, value string) {
		if strings.TrimSpace(value) != "" {
			lines = append(lines, label+"："+value)
		}
	}
	if p := f.Punch; p != nil {
		add("补卡时间", strings.Replace(p.Time, "T", " ", 1))
		add("打卡方向", map[string]string{"in": "上班", "out": "下班"}[p.Direction])
		add("补卡原因", p.Reason)
	}
	if s := f.Shift; s != nil {
		add("调班日期", s.Date)
		add("原班次", s.From)
		add("新班次", s.To)
		add("调班原因", s.Reason)
	}
	return strings.Join(lines, "\n")
}

func (m mappedContacts) extended(f port.Content, v *channel.Value) {
	if f.Punch != nil || f.Shift != nil {
		v.Text = attendanceText(f)
	}
	for _, ref := range f.Contacts {
		if f.Kind == "member" {
			v.Members = append(v.Members, channel.Member{UserID: m.members[ref.ID], Name: ref.Name})
		} else {
			v.Departments = append(v.Departments, channel.Department{ID: m.departments[ref.ID], Name: ref.Name})
		}
	}
	for _, no := range f.Related {
		v.Related = append(v.Related, channel.Related{Number: no})
	}
	if l := f.Location; l != nil {
		v.Location = map[string]any{"latitude": l.Latitude, "longitude": l.Longitude, "title": l.Title, "address": l.Address, "time": l.Time}
	}
	if b := f.Bank; b != nil {
		bank := map[string]any{"bank_alias": b.Bank.BankAlias}
		for k, s := range map[string]string{"bank_alias_code": b.Bank.BankAliasCode, "province": b.Bank.Province, "city": b.Bank.City, "bank_branch_name": b.Bank.BankBranchName, "bank_branch_id": b.Bank.BankBranchID} {
			if s != "" {
				bank[k] = s
			}
		}
		if b.Bank.ProvinceCode != 0 {
			bank["province_code"] = b.Bank.ProvinceCode
		}
		if b.Bank.CityCode != 0 {
			bank["city_code"] = b.Bank.CityCode
		}
		v.Bank = map[string]any{"account_type": b.AccountType, "account_name": b.AccountName, "account_number": b.AccountNumber, "bank": bank, "remark": b.Remark}
	}
	if r := f.Range; r != nil {
		precision := "hour"
		if r.Unit == "day" {
			precision = "halfday"
		}
		period := map[string]any{"type": precision, "new_begin": r.Begin.Unix(), "new_end": r.End.Unix()}
		if len(r.Days) == 0 {
			period["new_duration"] = r.Seconds
		}
		if f.Kind == "duration" {
			v.Range = period
			return
		}
		attendance := map[string]any{"type": attendanceTypes[f.Kind], "date_range": period}
		if len(r.Days) > 0 {
			days := make([]map[string]int64, len(r.Days))
			for i, d := range r.Days {
				days[i] = map[string]int64{"daytime": d.Date.Unix(), "duration": d.Seconds}
			}
			attendance["slice_info"] = map[string]any{"day_items": days}
		}
		if f.Kind == "vacation" {
			option := map[string]any{"key": r.LeaveKey, "value": titleText(r.LeaveLabel)}
			v.Vacation = map[string]any{"attendance": attendance, "selector": map[string]any{"type": "single", "options": []any{option}, "exp_type": 0}}
		} else {
			v.Attendance = attendance
		}
	}
}

func contactReferences(kind string, ids []int64, fields []port.Content) []int64 {
	for _, f := range fields {
		if f.Kind == kind {
			for _, ref := range f.Contacts {
				ids = append(ids, ref.ID)
			}
		}
		for _, row := range f.Rows {
			ids = contactReferences(kind, ids, row)
		}
	}
	return ids
}
