//go:build integration

package tests

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	c "horizon/foundation/kernel/capability/contracts"
)

func twoPageResume() string {
	objects := []string{
		"<</Type /Catalog /Pages 2 0 R>>",
		"<</Type /Pages /Kids [4 0 R 6 0 R] /Count 2 /MediaBox [0 0 240 160] /Resources <</Font <</F1 3 0 R>>>>>>",
		"<</Type /Font /Subtype /Type1 /BaseFont /Helvetica>>",
	}
	for _, lines := range [][]string{
		{"Example Candidate 13800000000", "2020/1 2021/6 Alpha Operator", "Inspect parts", "Record defects",
			"2021/7 2024/8 Beta Planner", "Schedule orders", "Review capacity"},
		{"Example College", "2022/1 2022/6 Line Upgrade", "Lead", "Launch pilot line"},
	} {
		stream := "BT /F1 10 Tf 12 140 Td 16 TL (" + strings.Join(lines, ") Tj T* (") + ") Tj ET\n"
		objects = append(objects, fmt.Sprintf("<</Type /Page /Parent 2 0 R /Contents %d 0 R>>", len(objects)+2),
			fmt.Sprintf("<</Length %d>>\nstream\n%sendstream", len(stream), stream))
	}
	var pdf, offsets strings.Builder
	pdf.WriteString("%PDF-1.4\n")
	for i, obj := range objects {
		fmt.Fprintf(&offsets, "%010d 00000 n \n", pdf.Len())
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n%s", len(objects)+1, offsets.String())
	fmt.Fprintf(&pdf, "trailer\n<</Size %d /Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return base64.StdEncoding.EncodeToString([]byte(pdf.String()))
}

func pdfResumeReply(body string) string {
	const pageOne = `
		{"group":"personal","values":{"name":"Example Candidate","mobile":"13800000000"},"evidence":"Example Candidate 13800000000","page":1},
		{"group":"experience","values":{"start":"2020/1","end":"2021/6","employer":"Alpha","position":"Operator","responsibility":"Inspect parts\nRecord defects"},
		 "evidence":"2020/1 2021/6 Alpha Operator\nInspect parts\nRecord defects","page":1},
		{"group":"experience","values":{"start":"2021/7","end":"2024/8","employer":"Beta","position":"Planner","responsibility":"Schedule orders\nReview capacity"},
		 "evidence":"2021/7 2024/8 Beta Planner\nSchedule orders\nReview capacity","page":1}`
	const pageTwo = `
		{"group":"education","values":{"school":"Example College"},"evidence":"Example College","page":2},
		{"group":"projects","values":{"start":"2022/1","end":"2022/6","projectName":"Line Upgrade","role":"Lead","description":"Launch pilot line"},
		 "evidence":"2022/1 2022/6 Line Upgrade\nLead\nLaunch pilot line","page":2}`
	var parts []json.RawMessage
	if json.Unmarshal([]byte(body), &parts) == nil && len(parts) == 2 {
		return `{"items":[` + pageTwo + `]}`
	}
	return `{"items":[` + pageOne + "," + pageTwo + `]}`
}

func (f *hireFixture) verifyPDFResume(t *testing.T, ref *c.RuntimeReference, chats <-chan string, invoke func(*testing.T, string, hrObj) hrObj, counts func(*testing.T) [3]int) {
	if os.Getenv("HORIZON_PDFTOPPM") == "" {
		if _, err := exec.LookPath("pdftoppm"); err != nil {
			t.Skip("pdftoppm is not installed")
		}
	}
	readPages := func(numbers string, count int) []string {
		t.Helper()
		var parts []struct {
			Type, Text string
			Image      struct{ URL string } `json:"image_url"`
		}
		if len(chats) != 1 || json.Unmarshal([]byte(<-chats), &parts) != nil || len(parts) != count+1 ||
			parts[0].Type != "text" || parts[0].Text != `{"pageNumbers":`+numbers+`}` {
			t.Fatalf("expected one image request with page numbers %s only", numbers)
		}
		var pages []string
		for _, part := range parts[1:] {
			content, ok := strings.CutPrefix(part.Image.URL, "data:image/jpeg;base64,")
			if !ok || part.Type != "image_url" || part.Text != "" || !strings.HasPrefix(content, "/9j/") {
				t.Fatal("expected a JPEG image part")
			}
			pages = append(pages, content)
		}
		return pages
	}
	ref.PageID = "hr.workspace"
	upload := hrObj{"name": "private.pdf", "content": twoPageResume()}
	before := counts(t)
	suggestions := invoke(t, "hr.resume.recognize", upload)
	images := readPages("[1,2]", 2)
	items := suggestions["items"].([]any)
	if counts(t) != before || suggestions["contacts"].(hrObj)["mobile"] != "13800000000" || len(items) != 5 || items[0].(hrObj)["page"] != float64(1) {
		t.Fatal("expected only transient PDF suggestions and page evidence")
	}
	wantJobs := []any{
		hrObj{"start": "2020-01", "end": "2021-06", "employer": "Alpha", "position": "Operator", "responsibility": "Inspect parts\nRecord defects"},
		hrObj{"start": "2021-07", "end": "2024-08", "employer": "Beta", "position": "Planner", "responsibility": "Schedule orders\nReview capacity"},
	}
	wantProjects := []any{hrObj{"start": "2022-01", "end": "2022-06", "projectName": "Line Upgrade", "role": "Lead", "description": "Launch pilot line"}}
	profile := hrObj{}
	for _, raw := range items {
		item := raw.(hrObj)
		group := item["group"].(string)
		if group == "personal" {
			for key, value := range item["values"].(hrObj) {
				profile[key] = value
			}
			continue
		}
		rows, _ := profile[group].([]any)
		profile[group] = append(rows, item["values"])
	}
	if !reflect.DeepEqual(profile["experience"], wantJobs) || !reflect.DeepEqual(profile["projects"], wantProjects) {
		t.Fatal("expected two jobs with their own multiline duties and a separate project")
	}
	ref.PageID = "hr.dossier"
	draft := f.run(t, "hr.onboarding.create", hrObj{"profile": hrObj{}})
	file := f.run(t, "hr.document.upload", hrObj{"id": draft["id"], "revision": draft["revision"], "category": "resume", "name": upload["name"], "content": upload["content"]})
	preview := f.run(t, "hr.resume.prepare", file)
	pages := preview["pages"].([]any)
	if len(chats) != 0 || preview["lines"] != nil || len(pages) != 2 || pages[0] == pages[1] || pages[0] != images[0] || pages[1] != images[1] {
		t.Fatal("expected both original pages in order without calling the model")
	}
	file["lines"] = []any{2}
	extracted := invoke(t, "hr.resume.extract", file)
	selected := extracted["items"].([]any)
	if readPages("[2]", 1)[0] != pages[1] || len(selected) != 2 || selected[0].(hrObj)["page"] != float64(2) ||
		selected[1].(hrObj)["page"] != float64(2) || selected[1].(hrObj)["group"] != "projects" || !reflect.DeepEqual(selected[1].(hrObj)["values"], wantProjects[0]) {
		t.Fatal("extraction must send only the selected second page and preserve its number")
	}
	saved := f.run(t, "hr.onboarding.save", hrObj{"id": draft["id"], "revision": file["revision"], "profile": profile})
	current := f.run(t, "hr.onboarding.get", hrObj{"id": draft["id"]})
	stored := current["profile"].(hrObj)
	if current["revision"] != saved["revision"] || !reflect.DeepEqual(stored["experience"], wantJobs) ||
		!reflect.DeepEqual(stored["projects"], wantProjects) || len(chats) != 0 {
		t.Fatal("saved profile must preserve jobs, multiline duties and independent projects without another model call")
	}
}
