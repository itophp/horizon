package approval

import (
	"testing"

	"horizon/applications/approval/routing"
	c "horizon/foundation/kernel/capability/contracts"
)

func TestPublicationRequiredFields(t *testing.T) {
	valid := publicationDesign{
		Title: "补卡申请", TemplateCode: "buka", OrganizationIDs: []int64{11},
		Fields: []publishedField{{Key: "reason"}}, Branches: []routing.Branch{{ID: "main"}},
	}
	if err := valid.validateRequired(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		field, reason string
		clear         func(*publicationDesign)
	}{
		{"design.title", "approvalTitleRequired", func(d *publicationDesign) { d.Title = "  " }},
		{"design.templateCode", "approvalCodeRequired", func(d *publicationDesign) { d.TemplateCode = " " }},
		{"design.organizationIds", "approvalOrganizationRequired", func(d *publicationDesign) { d.OrganizationIDs = []int64{} }},
		{"design.fields", "approvalFieldsRequired", func(d *publicationDesign) { d.Fields = nil }},
		{"design.branches", "approvalBranchesRequired", func(d *publicationDesign) { d.Branches = nil }},
	} {
		t.Run(tc.field, func(t *testing.T) {
			d := valid
			tc.clear(&d)
			issue := c.IssueOf(d.validateRequired())
			if issue == nil || issue.Field != tc.field || issue.Reason != tc.reason {
				t.Fatalf("unexpected publication issue: %+v", issue)
			}
		})
	}
}

func TestOrganizationWidePublicationConflict(t *testing.T) {
	all := routing.Branch{When: routing.Condition{OrganizationID: 11}}
	dept := routing.Branch{When: routing.Condition{OrganizationID: 11, DepartmentID: 12}}
	if !conflictingBranches(all, dept) || !conflictingBranches(dept, all) {
		t.Fatal("unconditional organization branch overlaps a department branch")
	}
	other := dept
	other.When.DepartmentID++
	if conflictingBranches(dept, other) {
		t.Fatal("different departments are independent")
	}
	all.When.OrganizationID++
	if conflictingBranches(all, dept) {
		t.Fatal("different organizations are independent")
	}
}
