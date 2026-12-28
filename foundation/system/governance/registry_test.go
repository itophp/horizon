package governance

import (
	"runtime"
	"slices"
	"testing"
	"weak"

	"horizon/foundation/system/identity"
)

func TestDiscardedCoresAreCollectible(t *testing.T) {
	var refs []weak.Pointer[Core]
	for range 3 {
		iam := identity.New(nil, false)
		core := New(nil, iam, Options{})
		iam.Policies = core
		core.RegisterDefinitions(*FindDefinition("display.language"))
		refs = append(refs, weak.Make(core))
	}
	runtime.GC()
	for i, ref := range refs {
		if ref.Value() != nil {
			t.Errorf("discarded Core %d is still reachable", i)
		}
	}
}

func TestRegisterDefinitionsOnlyUpdatesCurrentCore(t *testing.T) {
	original := Registry
	Registry = slices.Clone(original)
	t.Cleanup(func() { Registry = original })

	current := New(nil, nil, Options{})
	other := New(nil, nil, Options{})
	local := Definition{Key: "storage.test.directory", Default: `"local"`}
	current.Definitions = append(current.Definitions, local)
	plugin := Definition{Key: "test.limit", Kind: "integer", Default: "10"}
	duplicate := plugin
	duplicate.Default = "20"
	current.RegisterDefinitions(plugin, duplicate, Definition{Key: "assistant.token"})
	current.RegisterDefinitions(plugin)

	if other.Definition(plugin.Key) != nil {
		t.Fatal("registration changed a different Core")
	}
	if def := current.Definition(local.Key); def == nil || def.Default != local.Default || FindDefinition(local.Key) != nil {
		t.Fatal("instance-specific setting was lost or published")
	}
	if def := FindDefinition(plugin.Key); def == nil || def.Default != plugin.Default || len(Registry) != len(original)+1 {
		t.Fatal("shared registry must keep the first definition for each key")
	}
	other.RegisterDefinitions(duplicate)
	for _, core := range []*Core{current, other, New(nil, nil, Options{})} {
		count := 0
		for _, def := range core.Definitions {
			if def.Key == plugin.Key {
				count++
				if def.Default != plugin.Default {
					t.Errorf("duplicate changed the registered default to %q", def.Default)
				}
			}
		}
		if count != 1 || core.Definition("assistant.token") != nil {
			t.Errorf("expected one plugin setting and no AI credentials, got %d plugin settings", count)
		}
	}
}
