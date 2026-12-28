package mail

import (
	"strconv"

	ar "horizon/foundation/kernel/applicationruntime"
)

const (
	inboxPageID      = "mail.inbox"
	sentPageID       = "mail.sent-page"
	composePageID    = "mail.compose-page"
	deliveriesPageID = "mail.delivery-page"
	mailboxPageID    = "mail.mailbox-page"
	detailPageID     = "mail.detail-page"
)

type props = map[string]any

func node(id, kind, data string, properties props, events ...ar.EventBinding) ar.Node {
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
		ID: id + "-layout", Kind: "grid", Props: ar.LayoutProps{Columns: "minmax(0, 1fr)"},
		Children: []ar.Node{{Type: "component", Component: &ar.ComponentSpec{
			ID: id, Kind: kind, Version: "1.0", Data: data, Props: properties, Events: events,
		}}},
	}}
}

func component(value ar.Node) *ar.ComponentSpec { return value.Layout.Children[0].Component }

func object(mappings ...ar.Mapping) ar.Expression {
	return ar.Expression{Kind: "object", Fields: mappings}
}

func equal(path, value string) ar.Expression {
	return ar.Condition("eq", ar.Path(path), ar.Literal(strconv.Quote(value)))
}

func permission(code string) ar.Expression {
	return ar.Condition("in", ar.Literal(strconv.Quote(code)), ar.Path("context.permissions"))
}

func invoke(event, capability string, payload ar.Expression) ar.EventBinding {
	return ar.EventBinding{Event: event, Action: "invoke", Target: capability + "@1.0.0", Payload: payload}
}

func navigate(event, page string, payload ar.Expression) ar.EventBinding {
	return ar.EventBinding{Event: event, Action: "navigate", Target: page, Payload: payload}
}

func setData(event, variable string, payload ar.Expression) ar.EventBinding {
	return ar.EventBinding{Event: event, Action: "setData", Target: variable, Payload: payload}
}

func actionButton(id, label, icon, variant string, events ...ar.EventBinding) ar.Node {
	return node(id, "button", "", props{
		"action": props{"id": id, "labelKey": label, "icon": icon, "variant": variant},
	}, events...)
}

func navigation(active string) ar.Node {
	links := []struct{ id, route, label, icon, grant string }{
		{inboxPageID, "/mail", "mail:inbox", "inbox", "mail.message.list"},
		{sentPageID, "/mail/sent", "mail:sent", "send", "mail.message.list"},
		{deliveriesPageID, "/mail/deliveries", "mail:deliveries.title", "clock", "mail.delivery.list"},
		{mailboxPageID, "/mail/mailboxes", "mail:mailboxes", "settings", "mail.mailbox.list"},
	}
	compose := pageLink(composePageID+"-link", "/mail/compose", "mail:compose.title", "pencil", "default", false)
	canCompose := permission("mail.message.send")
	component(compose).Visible = &canCompose
	children := []ar.Node{compose}
	for _, link := range links {
		variant := "ghost"
		if active == link.id {
			variant = "secondary"
		}
		linkNode := pageLink(link.id+"-link", link.route, link.label, link.icon, variant, active == link.id)
		visible := permission(link.grant)
		component(linkNode).Visible = &visible
		children = append(children, linkNode)
	}
	return mailLayout("mail-navigation", ar.LayoutProps{
		Columns: "repeat(auto-fit, minmax(min(100%, 9rem), 1fr))", Gap: "8px",
		ColumnSpan: new(12), Responsive: map[string]ar.LayoutProps{
			"lg": {Columns: "minmax(0, 1fr)", ColumnSpan: new(4)},
		},
	}, children...)
}

func pageLink(id, route, label, icon, variant string, current bool) ar.Node {
	href := ar.Literal(strconv.Quote(route))
	if route == "/mail" || route == "/mail/sent" || route == "/mail/compose" || route == "/mail/deliveries" {
		selected := ar.Path("query.mailboxId")
		href = ar.Condition("if", ar.Condition("exists", selected), ar.Condition("concat", href, ar.Literal(`"?mailboxId="`), ar.Condition("encode", selected)), href)
	}
	return node(id, "button", "", props{"action": props{
		"id": id, "labelKey": label, "icon": icon, "variant": variant, "current": current,
		"href": href,
	}})
}

func mailHeading(title string) ar.Node {
	return node("mail-heading", "page-heading", "", props{"titleKey": title})
}

func mailLayout(id string, layoutProps ar.LayoutProps, children ...ar.Node) ar.Node {
	return ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
		ID: id, Kind: "grid", Props: layoutProps, Children: children,
	}}
}

func page(id, route, title, grant string, data []ar.DataSpec, children ...ar.Node) ar.PageV3 {
	return ar.PageV3{
		SchemaVersion: "3.0", LayoutVersion: ar.CurrentLayoutVersion, ID: id, Route: route, TitleKey: title,
		SubtitleKey: "mail:description", Permission: grant,
		Root: ar.Node{Type: "layout", Layout: &ar.LayoutSpec{
			ID: id + "-root", Kind: "stack", Props: ar.LayoutProps{Gap: "12px", Width: "full"}, Data: data,
			Children: children,
		}},
	}
}

func provider(id, capability string, input ...ar.Mapping) ar.Provider {
	return ar.Provider{ID: id, Capability: ar.Ref(capability), KeyField: "id", Pagination: "none", Input: input}
}

func messagesPage(id, route, title, source string) ar.PageV3 {
	folder := "inbox"
	if id == sentPageID {
		folder = "sent"
	}
	events := []ar.EventBinding{navigate("open", detailPageID, object(ar.Bind("id", "event.id")))}
	if folder == "inbox" {
		events = append(events, invoke("recommend", recentAnalysisCapability, object(ar.Bind("locale", "event.locale"))))
	}
	content := mailLayout("mail-folder-content", ar.LayoutProps{
		Gap: "12px", ColumnSpan: new(12), Responsive: map[string]ar.LayoutProps{"lg": {ColumnSpan: new(20)}},
	}, mailHeading(title), mailboxSwitcher(folder), node("mail-messages", "mail-message-list", "$messages", props{"folder": folder}, events...))
	workspace := mailLayout("mail-folder-workspace", ar.LayoutProps{
		GridColumns: new(12), Gap: "16px", Align: "start",
		Responsive: map[string]ar.LayoutProps{"lg": {GridColumns: new(24)}},
	}, navigation(id), content)
	return page(id, route, title, "mail.message.list", []ar.DataSpec{{ID: "messages", Provider: source}, {ID: "_mailboxes", Provider: "mail.mailboxes"}}, workspace)
}

var messageTextConditions = []string{"eq", "ne", "contains", "notContains"}

func mailStatusFilter(label, prefix string, statuses []string) ar.ListFilterField {
	options := make([]ar.ListFilterOption, 0, len(statuses))
	for _, status := range statuses {
		options = append(options, ar.ListFilterOption{Value: status, LabelKey: prefix + status})
	}
	return ar.ListFilterField{Key: "status", LabelKey: label, ValueType: "enum", Conditions: []string{"eq", "ne"}, DefaultCondition: "eq", DefaultVisible: true, Options: options}
}

func mailboxSwitcher(folder string) ar.Node {
	return node("mail-switcher", "mail-mailbox-switcher", "$_mailboxes", props{"folder": folder})
}

func RuntimeApplication() ar.ApplicationV2 {
	inbox := provider("mail.inbox", "mail.message.list", ar.Const("folder", `"inbox"`), ar.Bind("mailboxId", "query.mailboxId"), ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize"))
	sent := provider("mail.sent", "mail.message.list", ar.Const("folder", `"sent"`), ar.Bind("mailboxId", "query.mailboxId"), ar.Bind("page", "query.page"), ar.Bind("pageSize", "query.pageSize"))
	inbox.Pagination, inbox.PageSize = "server", 50
	sent.Pagination, sent.PageSize = "server", 50
	fields := []ar.ListFilterField{
		{Key: "from", LabelKey: "mail:compose.from", ValueType: "string", Conditions: messageTextConditions, DefaultCondition: "contains", DefaultVisible: true},
		{Key: "read", LabelKey: "mail:message.status", ValueType: "boolean", Conditions: []string{"eq", "ne"}, DefaultCondition: "eq"},
	}
	inbox.Filters, sent.Filters = fields, fields
	deliveries := provider("mail.deliveries", "mail.delivery.list", ar.Bind("mailboxId", "query.mailboxId"))
	deliveries.Filters = []ar.ListFilterField{
		{Key: "subject", LabelKey: "mail:deliveries.subject", ValueType: "string", Conditions: messageTextConditions, DefaultCondition: "contains"},
		mailStatusFilter("mail:deliveries.statusLabel", "mail:deliveries.status.", deliveryStatuses),
	}
	mailboxes := provider("mail.mailboxes", "mail.mailbox.options")
	managedMailboxes := provider("mail.managed-mailboxes", "mail.mailbox.list")
	managedMailboxes.Filters = []ar.ListFilterField{
		{Key: "name", LabelKey: "mail:mailbox.name", ValueType: "string", Conditions: messageTextConditions, DefaultCondition: "contains"},
		mailStatusFilter("mail:mailbox.statusLabel", "mail:mailbox.status.", mailboxStatuses),
	}
	detail := provider("mail.detail", "mail.message.get", ar.Bind("id", "route.id"))
	unread := provider("mail.unread", unreadCountCapability)
	unread.KeyField = "count"

	protocol := &ar.ApplicationV3{
		SchemaVersion: "3.0", ID: "mail", Version: "1.0.18", Source: "builtin:mail",
		RuntimeCompatibility: "3.0", LabelKey: "mail:heading", Permission: ar.AuthenticatedPermission, Route: "/mail",
		Pages: []ar.PageV3{
			messagesPage(inboxPageID, "/mail", "mail:inbox", inbox.ID),
			messagesPage(sentPageID, "/mail/sent", "mail:sent", sent.ID),
			page(composePageID, "/mail/compose", "mail:compose.title", "mail.message.send", []ar.DataSpec{{ID: "mailboxes", Provider: mailboxes.ID}},
				mailLayout("mail-compose-workspace", ar.LayoutProps{Width: "reading", Gap: "12px"}, mailHeading("mail:compose.title"),
					node("mail-compose-form", "mail-compose-form", "$mailboxes", props{}, invoke("suggest-draft", draftSuggestionCapability, object(ar.Bind("sourceText", "event.sourceText"), ar.Bind("locale", "event.locale"), ar.Bind("includeSubject", "event.includeSubject"), ar.Bind("includeTo", "event.includeTo"), ar.Bind("includeCc", "event.includeCc"))),
						invoke("submit", "mail.message.send", ar.Expression{}),
						navigate("sent", sentPageID, ar.Expression{})))),
			deliveriesPage(deliveries.ID),
			mailboxPage(managedMailboxes.ID),
			messageDetailPage(detail.ID, mailboxes.ID),
		},
		Providers: []ar.Provider{inbox, sent, detail, deliveries, mailboxes, managedMailboxes, unread},
		Navigation: []ar.Navigation{
			{
				PageID: inboxPageID, LabelKey: "mail:heading", Icon: "mail",
				Badge: &ar.NavigationBadge{
					Provider: unread.ID, Field: "count", LabelKey: "mail:unreadCount",
					RefreshAfter: []string{"mail.message.flag.update"},
				},
			},
			{PageID: composePageID, LabelKey: "mail:compose.title", Icon: "mail"},
		},
	}
	return ar.ApplicationV2{
		Protocol: protocol, SchemaVersion: "3.0", ID: protocol.ID, Version: protocol.Version,
		MetadataVersion: "1", Source: protocol.Source,
		RuntimeCompatibility: "3.0", LabelKey: protocol.LabelKey, Permission: protocol.Permission, Route: protocol.Route,
	}
}
