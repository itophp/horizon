package navigation

import "testing"

func TestPlatformMenusRequirePermissionAndPublishedPages(t *testing.T) {
	items := mergeMenuItems(nil, map[string]int{"platform/applications": 1}, func(permission string) bool {
		return permission == "knowledge.query" || permission == "dictionary.list.read"
	})
	if len(items) != 1 || items[0]["key"] != "platform/knowledge" {
		t.Fatalf("expected only the accessible knowledge menu, got %v", items)
	}
}
