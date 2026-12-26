package wecom

import (
	"context"
	"testing"

	"horizon/applications/identity/port"
	"horizon/applications/wecom/channel"
)

type checkContacts struct{ fail bool }

func (checkContacts) Departments(context.Context) ([]port.Department, error) {
	return []port.Department{{ID: 1}, {ID: 2}}, nil
}
func (r checkContacts) DepartmentMembers(_ context.Context, id int64) ([]channel.DirectoryMember, error) {
	if r.fail && id == 2 {
		return nil, &channel.APIError{Kind: channel.ErrRejected, Code: 60011}
	}
	return []channel.DirectoryMember{{UserID: "one", Name: "Example", Departments: []int64{1, 2}}}, nil
}
func TestDirectoryCheckSummary(t *testing.T) {
	for _, fail := range []bool{true, false} {
		out, err := probeDirectory(t.Context(), checkContacts{fail})
		if err != nil {
			t.Fatal(err)
		}
		data := out.Data.(map[string]any)
		if fail {
			if data["valid"] != false || data["code"] != 60011 || data["stage"] != "members" || len(data) != 3 {
				t.Fatal(data)
			}
		} else if data["valid"] != true || data["members"] != 1 || data["departments"] != 2 || data["mainDepartmentsAvailable"] != false || len(data) != 6 {
			t.Fatal(data)
		}
	}
}
