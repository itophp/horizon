package hr

import (
	"testing"

	"horizon/foundation/system/navigation"
)

func TestPersonnelMenuPositions(t *testing.T) {
	var contributor navigation.PositionContributor = Plugin{}
	positions := contributor.MenuPositions()
	app := RuntimeApplication()
	for _, item := range app.Protocol.Navigation {
		key := app.ID + "/" + item.PageID
		pos, ok := positions[key]
		if !ok || pos.Workspace != "applications" || pos.Domain != "hr" || pos.Group == "" || pos.GroupLabel.ZhCN == "" || pos.GroupLabel.En == "" {
			t.Errorf("missing HR menu placement for %s", key)
		}
		delete(positions, key)
	}
	for key := range positions {
		t.Errorf("unknown HR menu key %s", key)
	}
}
