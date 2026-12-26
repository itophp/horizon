package identityapp

import (
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"horizon/applications/identity/port"
	c "horizon/foundation/kernel/capability/contracts"
	"horizon/internal/repository/dbgen/identitydb"
)

type directorySnapshot struct {
	Tenant, Connection, Corp string
	Actor                    int64
	Departments              []port.Department
}

type departmentChange struct {
	port.Department
	local  identitydb.WecomLocalDepartmentsRow
	action string
}

func number(id int64) string { return strconv.FormatInt(id, 10) }

func planDepartments(snapshot directorySnapshot, local []identitydb.WecomLocalDepartmentsRow) ([]departmentChange, string, error) {
	// A visible branch must not silently become a new root if its parent is hidden.
	remote := append([]port.Department(nil), snapshot.Departments...)
	sort.Slice(remote, func(i, j int) bool { return remote[i].ID < remote[j].ID })
	children := map[int64][]port.Department{}
	seen := map[int64]bool{}
	for _, d := range remote {
		if d.ID <= 0 || seen[d.ID] || strings.TrimSpace(d.Name) == "" || utf8.RuneCountInString(d.Name) > 100 {
			return nil, "", c.Invalid("wecomDirectoryTree", "departments", "")
		}
		seen[d.ID] = true
		children[d.ParentID] = append(children[d.ParentID], d)
	}
	queue := children[0]
	for i := 0; i < len(queue); i++ {
		queue = append(queue, children[queue[i].ID]...)
	}
	if len(queue) == 0 || len(queue) != len(remote) {
		return nil, "", c.Invalid("wecomDirectoryTree", "departments", "")
	}
	byExternal := map[int64]identitydb.WecomLocalDepartmentsRow{}
	codes, names := map[string]bool{}, map[string]bool{}
	for _, row := range local {
		codes[row.Code] = true
		if row.ExternalID > 0 {
			byExternal[row.ExternalID] = row
		} else {
			names[row.Name] = true
		}
	}
	var changes []departmentChange
	for _, d := range queue {
		row, exists := byExternal[d.ID]
		action := "unchanged"
		switch {
		case !exists:
			action = "create"
			if names[d.Name] || codes["WX-D-"+number(d.ID)] {
				action = "conflict"
			}
		case row.CorpKey != "" && row.CorpKey != snapshot.Corp:
			action = "conflict"
		case row.Name != d.Name || row.ParentID != byExternal[d.ParentID].ID || (d.ParentID != 0 && byExternal[d.ParentID].ID == 0):
			action = "update"
		case row.CorpKey == "":
			action = "verify"
		}
		changes = append(changes, departmentChange{d, row, action})
	}
	for _, row := range local {
		if row.ExternalID > 0 && !seen[row.ExternalID] {
			changes = append(changes, departmentChange{port.Department{ID: row.ExternalID, Name: row.Name}, row, "missing"})
		}
	}
	snapshot.Departments = remote
	return changes, c.Digest(c.Input{"remote": snapshot, "local": local}), nil
}

func (ch departmentChange) item() map[string]any {
	return map[string]any{"departmentId": number(ch.ID), "parentId": number(ch.ParentID), "name": ch.Name, "action": ch.action,
		"localId": ch.local.ID, "previousName": ch.local.Name, "previousParentId": ch.local.ParentID}
}
