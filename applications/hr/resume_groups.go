package hr

import (
	"slices"
	"strings"
	"unicode/utf8"

	c "horizon/foundation/kernel/capability/contracts"
)

const resumeGroupingPrompt = "Return items in document order. One item per education or qualification. " +
	"Use experience only for employment (工作经历). For each distinct employer, position and employment period, " +
	"put the heading and ALL its duties and achievements in ONE item. Copy each bullet on a separate line of the same responsibility string. " +
	"Use projects for project experience (项目经历), even if dates overlap employment. One item per project, " +
	"with projectName, role, start, end and all details and outcomes in description. Never use a project name as an employer. " +
	"Do not turn individual bullets into jobs or projects. Keep separate positions and periods distinct. "

// Group only after checking each value against its own source. A continuation
// cannot reach back past another record or a gap in the selected PDF pages.
func resumeSuggestions(items []any, field string) (c.Output, error) {
	rows := make([]any, 0, len(items))
	for _, raw := range items {
		row := raw.(object)
		values := row["values"].(object)
		var name, detail string
		switch row["group"] {
		case "experience":
			name, detail = "employer", "responsibility"
		case "projects":
			name, detail = "projectName", "description"
		default:
			rows = append(rows, row)
			continue
		}
		if len(rows) > 0 {
			prev := rows[len(rows)-1].(object)
			if prev["group"] == row["group"] && continuesResumeRow(prev, row, name, detail) {
				if !appendResumeDetail(prev, row, detail) {
					return c.Output{}, c.Invalid("hrModelEvidence", field, "")
				}
				continue
			}
		}
		if str(values, name) == "" && str(values, "position") == "" {
			return c.Output{}, c.Invalid("hrModelEvidence", field, "")
		}
		rows = append(rows, row)
	}
	return c.Output{Data: object{"items": rows}}, nil
}

func continuesResumeRow(prev, row object, name, detail string) bool {
	before, values := prev["values"].(object), row["values"].(object)
	if str(values, detail) == "" {
		return false
	}
	// A repeated heading needs the same dated job or project. In particular,
	// returning to an employer or changing positions starts another record.
	if len(values) > 1 {
		if str(values, name) == "" || str(values, "start") == "" {
			return false
		}
		for _, key := range []string{name, "start", "end", "position", "role", "department", "leavingReason"} {
			if str(before, key) != str(values, key) {
				return false
			}
		}
	}
	if page := integer(row, "page"); page > 0 {
		last := max(integer(prev, "page"), integer(prev, "endPage"))
		return page == last || page == last+1
	}
	lines, next := array(prev, "lines"), array(row, "lines")
	last, first := lines[len(lines)-1].(float64), next[0].(float64)
	return first == last || first == last+1
}

func appendResumeDetail(prev, row object, detail string) bool {
	values := prev["values"].(object)
	var parts []string
	for _, text := range []string{str(values, detail), str(row["values"].(object), detail)} {
		for _, line := range strings.Split(text, "\n") {
			if s := strings.TrimSpace(line); s != "" && !slices.Contains(parts, s) {
				parts = append(parts, s)
			}
		}
	}
	joined := strings.Join(parts, "\n")
	if utf8.RuneCountInString(joined) > profileTextLimit {
		return false
	}
	values[detail] = joined
	if page, ok := row["page"]; ok {
		if page != prev["page"] {
			prev["endPage"] = page
		}
	} else {
		prev["lines"] = slices.Compact(append(array(prev, "lines"), array(row, "lines")...))
	}
	if str(prev, "evidence") != str(row, "evidence") {
		prev["evidence"] = str(prev, "evidence") + "\n" + str(row, "evidence")
	}
	return true
}
