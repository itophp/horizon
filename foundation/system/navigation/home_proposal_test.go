package navigation

import (
	"slices"
	"testing"
)

func TestHomeProposalOnlyChangesRequestedSlots(t *testing.T) {
	layout := HomeLayout{Items: []HomeSlot{}, Widgets: []HomeWidget{}}
	for _, key := range []string{"a", "b", "c", "d"} {
		layout.Widgets = append(layout.Widgets, HomeWidget{Key: key, Version: "2", DefaultSize: "half", Sizes: []string{"half", "full"}})
		if key != "d" {
			layout.Items = append(layout.Items, HomeSlot{Key: key, Version: "2", Size: "half"})
		}
	}
	before := slices.Clone(layout.Items)
	change, err := parseProposal(layout, `{"actions":[{"op":"show","key":"d"},{"op":"resize","key":"d","size":"full"},{"op":"move","key":"d","position":1},{"op":"hide","key":"b"}]}`)
	want := []HomeSlot{{Key: "d", Version: "2", Size: "full"}, before[0], before[2]}
	if err != nil || !slices.Equal(change.Items, want) || change.Clarification != "" || !slices.Equal(before, layout.Items) {
		t.Fatal(change, err)
	}
	ask, err := parseProposal(layout, `{"clarification":"Which widget?"}`)
	if err != nil || ask.Clarification != "Which widget?" || ask.Items == nil || len(ask.Items) != 0 {
		t.Fatal(ask, err)
	}
	for _, raw := range []string{
		"invalid", `{"actions":[]}`, `{"clarification":"","actions":[]}`, `{"clarification":"Which?","actions":[{"op":"hide","key":"a"}]}`,
		`{"actions":[{"op":"show","key":"other"}]}`, `{"actions":[{"op":"show","key":"a"}]}`,
		`{"actions":[{"op":"hide","key":"d"}]}`, `{"actions":[{"op":"hide","key":"a","key":"b"}]}`,
		`{"actions":[{"op":"hide","key":"a","position":1}]}`, `{"actions":[{"op":"hide","key":"a","size":null}]}`,
		`{"actions":[{"op":"move","key":"a","position":0}]}`, `{"actions":[{"op":"move","key":"b","position":4}]}`,
		`{"actions":[{"op":"move","key":"a"}]}`, `{"actions":[{"op":"resize","key":"a","size":"unknown"}]}`,
		`{"actions":[{"op":"resize","key":"b"}]}`, `{"actions":[{"op":"save","key":"a"}]}`,
		`{"actions":[{"op":"hide","key":"a"},{"op":"show","key":"d","url":"other"}]}`,
		`{"actions":[{"op":"move","key":"b","position":1},{"op":"hide","key":"unknown"}]}`,
	} {
		if _, err := parseProposal(layout, raw); err == nil || !slices.Equal(layout.Items, before) {
			t.Errorf("unsafe proposal: %s", raw)
		}
	}
}
