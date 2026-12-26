package approval

import "testing"

func TestTemplateIconLibrary(t *testing.T) {
	for _, name := range []string{"calendar", "package", "lucide:calendar", "lucide:factory", "lucide:triangles-centerline-dashed-horizontal"} {
		if err := templateIconSchema().ValidateValue(name); err != nil {
			t.Fatalf("icon contract rejected %q: %v", name, err)
		}
		if err := validateTemplatePresentation(map[string]any{"icon": name}); err != nil {
			t.Fatalf("template rejected %q: %v", name, err)
		}
	}
	for _, name := range []string{"lucide:", "lucide:unknown-icon", "https://example.com/icon.svg", "../file", "constructor"} {
		if err := validateTemplatePresentation(map[string]any{"icon": name}); err == nil {
			t.Fatalf("accepted an icon outside the library: %q", name)
		}
	}
}
