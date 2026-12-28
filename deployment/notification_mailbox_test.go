package deployment

import (
	"strings"
	"testing"

	"horizon/foundation/kernel/plugin"
	"horizon/foundation/system/governance"
	"horizon/foundation/system/identity"
)

func TestNotificationMailboxRequiresMailPlugin(t *testing.T) {
	// Offline catalogs must expose each management action exactly once and
	// use its own permission, independently of notification.send.
	iam := identity.New(nil, false)
	found := map[string]string{}
	for _, entry := range Register(nil).Entries {
		d := entry.Definition
		if strings.HasPrefix(d.Name, "notification.mailbox.") {
			if _, duplicate := found[d.Name]; duplicate {
				t.Fatalf("duplicate registration for %s", d.Name)
			}
			if group, _, module := iam.CapabilityPermissionGroup(d); group != "system" || module != "notification" {
				t.Errorf("%s assigned to %s/%s", d.Name, group, module)
			}
			found[d.Name] = d.Authority()
		}
	}
	for _, action := range []string{"list", "onboard", "update", "credential.replace", "connection.test", "enable", "disable", "bind", "send"} {
		name := "notification.mailbox." + action
		if authority, ok := found[name]; !ok || authority != name {
			t.Errorf("expected %s with its own authority, got %q", name, authority)
		}
	}
	core := governance.New(nil, identity.New(nil, false), governance.Options{})
	manager := plugin.New()
	if err := manager.Register(t.Context()); err != nil {
		t.Fatal(err)
	}
	without := WithPlugins(core, manager)
	if core.MailTransport != nil {
		t.Fatal("mail transport registered without the mail plugin")
	}
	for _, entry := range without.Entries {
		if strings.HasPrefix(entry.Definition.Name, "notification.mailbox.") {
			t.Fatalf("unexpected capability %s without mail plugin", entry.Definition.Name)
		}
	}
}
