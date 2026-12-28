package main

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"text/tabwriter"

	"horizon/foundation/kernel/capability/contracts"
)

func (q catalogQuery) writeCatalog(out output, c catalog) error {
	items := make([]item, 0, len(c.Items))
	for _, e := range c.Items {
		if !q.matches(e) {
			continue
		}
		if q.format == "json" && !q.full && len(q.fields) == 0 {
			e.Definition = nil
		}
		items = append(items, e)
	}
	if q.format == "json" && len(q.fields) == 0 {
		c.Items = items
		return out.writeJSON(c)
	}
	if q.full {
		return writeJSONLines(out.stdout, items)
	}
	rows := make([]map[string]any, 0, len(items))
	for _, e := range items {
		rows = append(rows, e.summary(q.fields))
	}
	switch q.format {
	case "json":
		// Keep the compiled catalog metadata when projecting individual columns.
		return out.writeJSON(struct {
			catalog
			Items []map[string]any `json:"items"`
		}{c, rows})
	case "jsonl":
		return writeJSONLines(out.stdout, rows)
	default:
		return writeTable(out.stdout, q.columns(), rows)
	}
}

func (e item) summary(fields []string) map[string]any {
	row := e.identity()
	if e.Title != "" {
		row["title"] = e.Title
	}
	if e.Description != "" {
		row["description"] = e.Description
	}
	if e.Route != "" {
		row["route"] = e.Route
	}
	if len(e.Tags) > 0 {
		row["tags"] = e.Tags
	}
	if d, ok := e.Definition.(contracts.Definition); ok {
		row["domain"], row["layer"], row["executor"] = d.Domain, d.Layer, d.Executor
		row["risk"], row["readOnly"] = d.Risk, d.ReadOnly
		row["authorization"] = d.AuthorizationMode()
		row["permission"], row["approval"] = d.Permission, d.Approval
	}
	if len(fields) > 0 {
		for name := range row {
			if !slices.Contains(fields, name) {
				delete(row, name)
			}
		}
	}
	return row
}

func (q catalogQuery) columns() []string {
	if len(q.fields) > 0 {
		return q.fields
	}
	switch q.kind {
	case "capability":
		return []string{"id", "version", "domain", "layer", "risk", "readOnly", "title"}
	case "workflow", "graph":
		return []string{"id", "version", "description"}
	case "application", "page":
		return []string{"id", "version", "route", "title"}
	default:
		return []string{"kind", "id", "version", "title"}
	}
}

func (q catalogQuery) writeReferences(out output, refs []reference) error {
	switch q.format {
	case "json":
		return out.writeJSON(refs)
	case "jsonl":
		return writeJSONLines(out.stdout, refs)
	default:
		rows := make([]map[string]any, 0, len(refs))
		for _, ref := range refs {
			rows = append(rows, map[string]any{"kind": ref.Kind, "owner": ref.Owner, "location": ref.Location, "target": ref.Target})
		}
		return writeTable(out.stdout, []string{"kind", "owner", "location", "target"}, rows)
	}
}

func writeJSONLines[T any](w io.Writer, records []T) error {
	enc := json.NewEncoder(w)
	for _, record := range records {
		if err := enc.Encode(record); err != nil {
			return err
		}
	}
	return nil
}

func writeTable(w io.Writer, columns []string, rows []map[string]any) error {
	t := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(t, strings.ToUpper(strings.Join(columns, "\t")))
	for _, row := range rows {
		cells := make([]string, len(columns))
		for i, key := range columns {
			switch v := row[key].(type) {
			case nil:
				cells[i] = "-"
			case []string:
				cells[i] = strings.Join(v, ",")
			default:
				cells[i] = fmt.Sprint(v)
			}
			cells[i] = strings.Join(strings.Fields(cells[i]), " ")
		}
		fmt.Fprintln(t, strings.Join(cells, "\t"))
	}
	return t.Flush()
}
