package navigation

import (
	"context"
	"encoding/json"
	"slices"

	"horizon/foundation/kernel/capability/contracts"
)

type HomeWidgetData struct {
	Count *int64    `json:"count,omitempty"`
	Rows  []HomeRow `json:"rows,omitzero"`
}

type HomeRow struct {
	Title   string `json:"title"`
	Status  string `json:"status"`
	DueDate string `json:"dueDate"`
}

func homeWidgetDefinition() contracts.Definition {
	d := homeReadDefinition()
	d.Name = "navigation.home.widget"
	d.Executor = "go:" + d.Name
	d.Title = "Read home widget data"
	d.Description = "Read a visible widget through its registered application provider."
	d.Layer = contracts.LayerOrchestration
	d.Reads = runtimeCatalogEntities()
	d.Entities = d.Reads
	d.Entity = d.Reads[0]
	d.Input = contracts.Object(map[string]*contracts.Schema{"key": contracts.Text(), "version": contracts.Text()}, "key", "version")
	row := contracts.Object(map[string]*contracts.Schema{"title": contracts.Text(), "status": contracts.Text(), "dueDate": contracts.Text()}, "title", "status", "dueDate")
	d.Output = contracts.Object(map[string]*contracts.Schema{"count": {Type: "integer"}, "rows": {Type: "array", Items: row}})
	return d
}

func (m *Module) readWidget(ctx context.Context, in contracts.Input) (contracts.Output, error) {
	p, err := homePrincipal(ctx)
	if err != nil {
		return contracts.Output{}, err
	}
	widgets, err := m.visibleWidgets(ctx, p, m.Pool)
	if err != nil {
		return contracts.Output{}, err
	}
	i := slices.IndexFunc(widgets, func(w HomeWidget) bool { return w.Key == in["key"] && w.Version == in["version"] })
	if i < 0 {
		return contracts.Output{}, contracts.Problem("forbidden")
	}
	if m.invoke == nil {
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	c := m.widgets[widgets[i].Key]
	result, err := m.invoke(ctx, c.Capability.Name, c.Capability.Version, c.Input)
	if err != nil {
		return contracts.Output{}, err
	}
	if result.Status != contracts.StatusSucceeded {
		if result.ErrorCode != "" {
			return contracts.Output{}, result.Problem()
		}
		return contracts.Output{}, contracts.Problem("unavailable")
	}
	data, err := c.project(result.Data)
	if err != nil {
		return contracts.Output{}, err
	}
	return homeOutput(data)
}

func (c WidgetContribution) project(data any) (HomeWidgetData, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return HomeWidgetData{}, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return HomeWidgetData{}, err
	}
	var summary HomeWidgetData
	if c.Renderer == "count" {
		if err := json.Unmarshal(fields[c.Field], &summary.Count); err != nil || summary.Count == nil {
			return HomeWidgetData{}, contracts.Problem("internal")
		}
		return summary, nil
	}
	var rows []map[string]any
	if err := json.Unmarshal(fields[c.Field], &rows); err != nil || rows == nil {
		return HomeWidgetData{}, contracts.Problem("internal")
	}
	summary.Rows = make([]HomeRow, len(rows))
	for i, row := range rows {
		dst := &summary.Rows[i]
		for _, column := range []struct {
			name  string
			field *string
		}{{c.TitleField, &dst.Title}, {c.StatusField, &dst.Status}, {c.DueDateField, &dst.DueDate}} {
			if column.name == "" {
				continue
			}
			value, ok := row[column.name].(string)
			if !ok {
				return HomeWidgetData{}, contracts.Problem("internal")
			}
			*column.field = value
		}
	}
	return summary, nil
}
