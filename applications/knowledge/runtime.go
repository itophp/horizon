package knowledge

import (
	ar "horizon/foundation/kernel/applicationruntime"
	"horizon/foundation/kernel/plugin"
)

const (
	title            = "knowledge:title"
	subtitle         = "knowledge:subtitle"
	listPermission   = "knowledge.query"
	readPermission   = "knowledge.read"
	createPermission = "knowledge.create"
	updatePermission = "knowledge.update"
	deletePermission = "knowledge.delete"
)

func runtimeApplication(manifest plugin.Manifest) ar.ApplicationV2 {
	withFilters := manifest.Version != "1.0.0"
	documents := ar.Provider{ID: "documents", Capability: ar.Ref(listPermission), KeyField: "id", Pagination: "none",
		Input: []ar.Mapping{ar.Bind("keyword", "data._search.keyword"), ar.Bind("beforeId", "data._search.beforeId")}}
	if withFilters {
		documents.Input = []ar.Mapping{ar.Bind("beforeId", "query.beforeId")}
		documents.Filters = []ar.ListFilterField{
			{Key: "keyword", LabelKey: "knowledge:list.search", ValueType: "string", Conditions: []string{"contains", "notContains"}, DefaultCondition: "contains", DefaultVisible: true, LegacyQuery: "keyword"},
			{Key: "source", LabelKey: "knowledge:list.sourceLabel", ValueType: "enum", Conditions: []string{"eq", "ne"}, DefaultCondition: "eq", Options: []ar.ListFilterOption{
				{Value: "manual", LabelKey: "knowledge:list.source.manual"}, {Value: "file", LabelKey: "knowledge:list.source.file"},
			}},
		}
	}
	protocol := &ar.ApplicationV3{
		SchemaVersion: "3.0", RuntimeCompatibility: "3.0",
		ID: "knowledge", Version: manifest.Version, Source: manifest.Installation,
		Route: "/knowledge", LabelKey: title, Permission: ar.AuthenticatedPermission,
		Providers: []ar.Provider{
			documents,
			{ID: "document", Capability: ar.Ref(readPermission), KeyField: "id", Pagination: "none",
				Input: []ar.Mapping{ar.Bind("id", "route.id")}},
		},
		Pages: []ar.PageV3{listPage(withFilters), detailPage()},
	}
	return ar.ApplicationV2{
		SchemaVersion: "3.0", RuntimeCompatibility: "3.0", Protocol: protocol,
		ID: protocol.ID, Version: protocol.Version, PluginVersion: manifest.Version, Source: protocol.Source,
		Route: protocol.Route, LabelKey: protocol.LabelKey, Permission: protocol.Permission,
	}
}

func listPage(withFilters bool) ar.PageV3 {
	searchProps := map[string]any{}
	paginationProps := map[string]any{}
	if withFilters {
		searchProps["providerFilters"] = true
		paginationProps["urlCursor"] = true
		paginationProps["listFilters"] = false
	}
	search := component("knowledge-search", "knowledge-search", "$_search", searchProps,
		ar.EventBinding{Event: "search", Action: "setData", Target: "_search"},
		ar.EventBinding{Event: "reindex", Action: "invoke", Target: "knowledge.reindex@1.0.0",
			ResultTarget: "_rebuilt", Result: expression(ar.Path("event.data.documents"))})
	pagination := component("knowledge-pagination", "knowledge-pagination", "$documents", paginationProps,
		ar.EventBinding{Event: "page", Action: "setData", Target: "_search"})
	table := component("knowledge-documents", "table-panel", "$documents", map[string]any{
		"rowsPath": "documents", "search": false, "cursorPagination": true,
		"columns": []map[string]any{
			{"name": "title", "labelKey": "knowledge:create.name", "className": "whitespace-normal break-words min-w-40"},
			{"name": "source", "labelKey": "knowledge:list.sourceLabel", "display": "enumBadge", "prefixKey": "knowledge:list.source."},
			{"name": "chunks", "labelKey": "knowledge:list.fragments"},
			{"name": "createdAt", "labelKey": "admin:fields.createdAt", "display": "date"},
		},
		"eventActions": []map[string]any{{
			"id": "read", "labelKey": "knowledge:list.read", "variant": "ghost", "icon": "file",
			"permission": readPermission,
			"href":       ar.Expression{Kind: "concat", Items: []ar.Expression{ar.Literal(`"/knowledge/"`), ar.Path("record.id")}},
		}},
		"rowActions": []map[string]any{{
			"labelKey": "knowledge:delete.label", "mode": "delete", "icon": "trash", "permission": deletePermission,
		}},
		"delete":           map[string]any{"event": "delete"},
		"deleteLabelField": "title", "deleteDescriptionKey": "knowledge:delete.confirm",
		"forms":        map[string]ar.FormV2{"create": documentForm(false)},
		"dialogTitles": map[string]any{"create": formDialog("knowledge:create.title", "knowledge:create.hint", "knowledge:create.submit")},
	}, ar.EventBinding{Event: "delete", Action: "invoke", Target: "knowledge.delete@1.0.0",
		Payload: object(ar.Bind("id", "event.id"))}, suggest())
	head := component("knowledge-heading", "page-heading", "", map[string]any{
		"titleKey": title, "subtitleKey": subtitle,
		"actions": []map[string]any{{"labelKey": "knowledge:create.title", "icon": "plus", "dialog": "create", "permission": createPermission}},
	})
	return page("knowledge.list", "/knowledge", title, listPermission, []ar.DataSpec{
		{ID: "_search", Initial: map[string]any{"keyword": "", "cursors": []int{}}},
		{ID: "_rebuilt"},
		{ID: "documents", Provider: "documents", NonBlocking: true},
		{ID: "_suggestDocument", Provider: "document", EnabledWhen: expression(ar.Literal("false"))},
	}, head, search, table, pagination)
}

func detailPage() ar.PageV3 {
	head := component("knowledge-detail-heading", "page-heading", "", map[string]any{
		"titleKey": "knowledge:detail.title",
		"actions":  []map[string]any{{"labelKey": "knowledge:detail.back", "href": "/knowledge"}},
	})
	metadata := component("knowledge-document-details", "detail-panel", "$document", map[string]any{
		"titleField": "title",
		"sections": []map[string]any{{"fields": []map[string]any{
			{"name": "source", "labelKey": "knowledge:list.sourceLabel", "display": "enumBadge", "valueLabelPrefix": "knowledge:list.source."},
			{"name": "chunks", "labelKey": "knowledge:list.fragments"},
			{"name": "createdAt", "labelKey": "admin:fields.createdAt", "display": "date"},
		}}},
		"actions": []map[string]any{{
			"labelKey": "knowledge:edit.title", "mode": "dialog", "dialog": "edit", "icon": "pencil", "permission": updatePermission,
		}},
		"forms":        map[string]ar.FormV2{"edit": documentForm(true)},
		"dialogTitles": map[string]any{"edit": formDialog("knowledge:edit.title", "knowledge:edit.description", "common:actions.save")},
	})
	body := component("knowledge-document-text", "knowledge-document-text", "", nil)
	return page("knowledge.detail", "/knowledge/:id", "knowledge:detail.title", readPermission,
		[]ar.DataSpec{{ID: "document", Provider: "document", NonBlocking: true}}, head, metadata, body)
}

func documentForm(edit bool) ar.FormV2 {
	command := ar.Command{
		ActionType: "capability", Capability: ar.Ref(createPermission),
		Fields: []ar.FieldV2{
			{Name: "title", LabelKey: "knowledge:create.name", Type: "string", Component: "string", ComponentVersion: "2.0", Required: true, MinLength: 1, MaxLength: 200},
			{Name: "content", LabelKey: "knowledge:create.content", Type: "string", Component: "textarea", ComponentVersion: "2.0", Required: true, MinLength: 1, MaxLength: 100000},
		},
		Input: []ar.Mapping{ar.Bind("title", "form.title"), ar.Bind("content", "form.content")},
	}
	form := ar.FormV2{
		ID: "knowledge.create.form", LabelKey: "knowledge:create.title", Create: command,
		AIAssistant: &ar.AIFormAssistant{
			LabelKey: "knowledge:edit.suggestTitle", Action: "suggest-title",
			InputFields: []string{"title"}, TargetFields: []string{"title"},
			Prompt:      "Improve the supplied knowledge document title for clarity. Keep its language and meaning. Suggest only the title and do not invent facts.",
			CreateScope: "$_suggestDocument",
		},
	}
	if edit {
		command.Capability = ar.Ref(updatePermission)
		command.Input = append(command.Input, ar.Bind("id", "record.id"), ar.Bind("expectedVersion", "record.version"))
		form.ID, form.LabelKey = "knowledge.edit.form", "knowledge:edit.title"
		form.Create, form.Edit = ar.Command{}, command
		// The edit assistant would have to re-read the record as a nested
		// capability. knowledge.read deliberately permits direct callers only.
		form.AIAssistant = nil
	}
	return ar.Canonical(form)
}

func formDialog(titleKey, descriptionKey, submitKey string) map[string]any {
	errorKeys := map[string]string{
		"unavailable":                               "knowledge:notConfigured",
		"ai_embedding_incomplete":                   "knowledge:errors.embeddingIncomplete",
		"ai_embedding_model_required":               "knowledge:errors.embeddingIncomplete",
		"ai_model_protocol_mismatch":                "knowledge:errors.embeddingInvalid",
		"ai_embedding_dashscope_invalid":            "knowledge:errors.embeddingInvalid",
		"knowledge_embedding_authentication_failed": "knowledge:errors.embeddingAuthentication",
		"knowledge_vector_store_unavailable":        "knowledge:errors.vectorStore",
	}
	dialog := map[string]any{
		"titleKey": titleKey, "descriptionKey": descriptionKey, "submitKey": submitKey,
		"wide": true, "errorKeys": errorKeys,
	}
	if titleKey == "knowledge:edit.title" {
		errorKeys["conflict"] = "knowledge:edit.conflict"
		errorKeys["not_found"] = "knowledge:detail.notFound"
		dialog["reloadOnConflict"] = true
		dialog["savedKey"] = "knowledge:edit.saved"
	}
	if titleKey == "knowledge:create.title" {
		dialog["aiDraftField"] = "title"
	}
	return dialog
}

func suggest() ar.EventBinding {
	return ar.EventBinding{Event: "suggest-title", Action: "invoke", Target: ar.SuggestCapability + "@1.0.0"}
}

func page(id, route, titleKey, permission string, data []ar.DataSpec, children ...ar.Node) ar.PageV3 {
	return ar.PageV3{
		SchemaVersion: "3.0", ID: id, Route: route, TitleKey: titleKey, Permission: permission,
		Root: ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
			ID: id + "-root", Kind: "stack", Props: ar.LayoutProps{Gap: "16px", Width: "full"},
			Data: data, Children: children,
		}},
	}
}

func component(id, kind, data string, props map[string]any, events ...ar.EventBinding) ar.Node {
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{ID: id + "-layout", Kind: "grid", Children: []ar.Node{
		{Type: "component", Component: &ar.ComponentSpec{ID: id, Kind: kind, Version: "1.0", Data: data, Props: props, Events: events}},
	}}}
}

func expression(value ar.Expression) *ar.Expression { return &value }

func object(fields ...ar.Mapping) ar.Expression { return ar.Expression{Kind: "object", Fields: fields} }
