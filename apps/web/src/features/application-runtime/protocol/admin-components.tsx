import { Badge } from "@/components/ui/badge";
import { runtimeAllows } from "./permission";
import { PageHeading } from "@/components/shared/page-heading";
import { contentRenderers } from "./shadcn-content";
import { fieldRenderers } from "./shadcn-fields";
import { overlayRenderers } from "./shadcn-overlays";
import { compositeRenderers } from "./shadcn-composites";
import { useContext, type ComponentProps, type ReactNode } from "react";
import { ProtocolRuntimeContext } from "./protocol-page";
import { useTranslation } from "react-i18next";
import { Plus } from "lucide-react";
import { SecurityPanel } from "@/features/identity/security-panel";
import { PolicyPanel } from "@/features/identity/policy-panel";
import { Button } from "@/components/ui/button";
import { Link, useSearchParams } from "react-router";
import { EntityAvatar } from "@/components/shared/controls";
import { useSession } from "@/features/identity/auth";
import {
  DataTable,
  ListSearch,
  ShortDate,
  StatusBadge,
  type AdminColumn,
} from "@/features/identity/shared";
import {
  ActionControl,
  isInternalHref,
  CardComponent,
  useContentFields,
  ContentFields,
  ContentHeading,
  ContentNotice,
  ContentTable,
  InlineInput,
} from "./content-components";
import {
  DictionaryPanel,
  RemoteMcpPanel,
  SettingsPanel,
  WebMcpPanel,
} from "./platform-panels";
import { MenuOrderPanel } from "./menu-order-panel";
import { AIAnalysisPanel, AIResultComponent } from "./ai-components";
import { ItemListComponent } from "./item-list";
import { ChangeListForm } from "./change-list-form";
import { AIUsageDashboard } from "@/features/ai/usage/dashboard";
import { registerUsageSections } from "@/features/ai/usage/runtime-sections";
import { AIAgentSettings } from "./ai-agent-settings";
import { AIAgentBindings } from "./ai-agent-bindings";
import { AIModelSettings } from "./ai-model-settings";
import { ActionForm } from "./action-form";
import { ApprovalTemplateEditor } from "@/features/approval/forms";
import { DossierEditor } from "@/features/hr/forms";
import { AccountSetup } from "@/features/hr/access";
import { OnboardingActions } from "@/features/hr/actions";
import { EmployeeLifecycle } from "@/features/hr/lifecycle";
import { ProbationReview } from "@/features/hr/probation-review";
import { EmployeeAgreements, MyAgreements } from "@/features/hr/agreement";
import { ReminderActions, ExpiryEditor } from "@/features/hr/reminder-actions";
import { SelfService, ServiceDesk } from "@/features/hr/self-service";
import { PerformanceEditor } from "@/features/hr/performance";
import { PayTypeActions, PayTypeEditor } from "@/features/hr/paytype";
import { PayerActions } from "@/features/hr/payer";
import { SalaryImport } from "@/features/hr/salary-import";
import { SalaryEditor } from "@/features/hr/salary";
import { PayPlanEditor } from "@/features/hr/payplan";
import { CatalogEditor, WorkforceMonth } from "@/features/hr/catalog";
import { CapacityAdjustment } from "@/features/hr/capacity";
import { RosterExport } from "@/features/hr/roster-export";
import { ApprovalTemplateCards } from "@/features/approval/template-cards";
import { ApprovalApplicationForm } from "@/features/approval/apply";
import {
  ApprovalManagement,
  ApprovalWorkspaceNavigation,
} from "@/features/approval/workspace";
import {
  ApprovalInboxDetail,
  ApprovalRequestFeed,
} from "@/features/approval/request-feed";
import {
  ApprovalInstanceList,
  ApprovalInstanceDetail,
} from "@/features/approval/instances";
import { ComposePanel } from "./mail-compose";
import { MailboxFormSlot } from "./mail-mailbox-form";
import { MessageDetailPanel } from "./mail-message-detail";
import { MailMessageList } from "./mail-message-list";
import { BatchImport } from "./batch-import";
import { FileReviewForm } from "./file-review-form";
import { DialogComponent } from "./dialog-component";
import {
  ComponentRegistry,
  type ComponentRendererProps,
} from "./component-registry";
import { CalendarDays } from "lucide-react";
import { registerKnowledgeComponents } from "@/features/knowledge/runtime-components";
import { useConfiguration } from "@/features/governance/runtime";
import { FilterableHeading } from "./list-filters";
import { useRuntimeTableColumns } from "./table-columns";
import {
  DistributionPie,
  HorizontalBars,
  LayoutTabPanel,
  LayoutTabs,
  MetricValue,
  TimeSeries,
} from "./dashboard-components";
import { MarkdownDisplay } from "../markdown";
import { pathValue } from "../expression";
import type { ProtocolRecord, ProtocolTableColumn } from "./types";
import {
  CardGridPanelComponent,
  DetailPanelComponent,
  MasterDetailPanelComponent,
  PageTabsComponent,
  RecordFormPanelComponent,
  SearchPickerPanelComponent,
  TablePanelComponent,
  TreeTablePanelComponent,
} from "./admin-workbench";

const headingIcons = { plus: Plus } as const;

function HeadingIcon({ name, size = 15 }: { name?: string; size?: number }) {
  const Component = name
    ? headingIcons[name as keyof typeof headingIcons]
    : undefined;
  return Component ? <Component size={size} /> : null;
}

function text(value: unknown): string {
  return value === undefined || value === null ? "" : String(value);
}

function PageHeadingComponent({
  props,
  data,
  dataMap,
  readOnly,
}: ComponentRendererProps) {
  const { field } = useContentFields(dataMap);
  const { t, i18n } = useTranslation(["runtime", "admin"]);
  const config = useConfiguration();
  const session = useSession();
  const heading = useContext(ProtocolRuntimeContext)?.heading;
  const [, setParams] = useSearchParams();
  const actions =
    (props.actions as {
      labelKey?: string;
      icon?: string;
      permission?: string;
      dialog?: string;
      href?: string;
    }[]) ?? [];
  return (
    <PageHeading
      title={t(text(props.titleKey))}
      parents={heading?.parents}
      includeHome={heading?.includeHome}
    >
      {heading?.children}
      {props.showCurrentDate === true && (
        <Badge variant="outline" className="date-chip">
          <CalendarDays size={14} aria-hidden />
          {new Intl.DateTimeFormat(i18n.resolvedLanguage, {
            year: "numeric",
            month: "short",
            day: "numeric",
            timeZone: String(config.value("display.timezone", "Asia/Shanghai")),
          }).format(new Date())}
        </Badge>
      )}
      {((props.badges ?? []) as Parameters<typeof field>[0][]).map(
        (badge, index) => (
          <span key={index}>{field(badge, data)}</span>
        ),
      )}
      {actions
        .filter((action) =>
          runtimeAllows(session.permissions, action.permission),
        )
        .map((action) =>
          action.href && isInternalHref(action.href) ? (
            <Button
              key={action.labelKey}
              variant="outline"
              nativeButton={false}
              role="link"
              render={<Link to={action.href} />}
            >
              {t(text(action.labelKey))}
            </Button>
          ) : readOnly ? null : (
            <Button
              key={action.labelKey}
              type="button"
              onClick={() =>
                setParams((old) => {
                  const next = new URLSearchParams(old);
                  if (action.dialog) next.set("dialog", action.dialog);
                  return next;
                })
              }
            >
              <HeadingIcon name={action.icon} size={15} />
              {t(text(action.labelKey))}
            </Button>
          ),
        )}
    </PageHeading>
  );
}

function SearchComponent({
  props,
  data,
  readOnly,
  emit,
}: {
  props: Record<string, unknown>;
  data?: unknown;
  readOnly: boolean;
  emit: (event: string, payload?: unknown) => void;
}) {
  return (
    <ListSearch
      value={text(data ?? props.value)}
      onChange={(value) => {
        if (!readOnly) emit("change", value);
      }}
    />
  );
}

function DataTableComponent({
  listFilter,
  props,
  data,
  readOnly,
  emit,
  componentId,
}: ComponentRendererProps) {
  const { t } = useTranslation(["runtime", "admin"]);
  const dynamic = useRuntimeTableColumns({ componentId, readOnly });
  const source = Array.isArray(props.items)
    ? props.items
    : Array.isArray(data)
      ? data
      : data &&
          typeof data === "object" &&
          Array.isArray((data as { items?: unknown }).items)
        ? ((data as { items: unknown[] }).items as unknown[])
        : [];
  const keyField = text(props.keyField) || "id";
  const columns = (Array.isArray(props.columns) ? props.columns : []) as {
    name: string;
    labelKey?: string;
    display?: string;
    width?: number;
    className?: string;
  }[];
  const rows = source.map((value, index) => {
    const record =
      value && typeof value === "object" ? (value as ProtocolRecord) : {};
    const rawId = record[keyField] ?? record.id ?? index;
    const numericId = Number(rawId);
    return {
      ...record,
      id: Number.isFinite(numericId) ? numericId : index,
    };
  });
  const adminColumns: AdminColumn<ProtocolRecord>[] = columns
    .filter((column) => !dynamic.hidden.has(column.name))
    .map((column: ProtocolTableColumn) => ({
      id: column.name,
      header: column.labelKey ? t(column.labelKey) : column.name,
      renderHeader:
        listFilter && !readOnly
          ? () => (
              <FilterableHeading state={listFilter} name={column.name}>
                {column.labelKey ? t(column.labelKey) : column.name}
              </FilterableHeading>
            )
          : undefined,
      cell: (row) => renderCell(column, row, t),
      style: column.width ? { width: column.width } : undefined,
      className: column.className,
    }));
  const editor = dynamic.editor(columns);
  return (
    <>
      {editor && (
        <div className="table-toolbar">
          <div className="toolbar-right ml-auto">{editor}</div>
        </div>
      )}
      <DataTable
        rows={rows}
        columns={[...adminColumns, ...dynamic.grid(new Set())]}
        selectable={props.selectable === true}
        serverPage={props.serverPage === true}
        onRowClick={
          props.rowEvent && !readOnly
            ? (row) => emit(text(props.rowEvent), row)
            : undefined
        }
      />
    </>
  );
}

function renderCell(
  column: ProtocolTableColumn,
  row: ProtocolRecord,
  t: (key: string) => string,
): ReactNode {
  const value = row[column.name];
  switch (column.display) {
    case "entity": {
      const name = text(row.fullName ?? row.name ?? value);
      const secondary = text(row.username ?? row.email ?? row.code);
      return (
        <span className="entity-name">
          <EntityAvatar name={name} seed={Number(row.id ?? 0)} />
          <span>
            <strong>{name}</strong>
            {secondary && <small>{secondary}</small>}
          </span>
        </span>
      );
    }
    case "mono":
      return <span className="mono-muted">{text(value)}</span>;
    case "status":
      return <StatusBadge status={text(value)} />;
    case "date":
      return <ShortDate value={text(value)} />;
    case "badges":
      if (Array.isArray(value))
        return (
          <div className="cell-tags">
            {value.map((item, index) => (
              <Badge variant="outline" className="neutral-badge" key={index}>
                {text(
                  item && typeof item === "object"
                    ? ((item as ProtocolRecord).name ??
                        (item as ProtocolRecord).label)
                    : item,
                )}
              </Badge>
            ))}
          </div>
        );
      return <span className="muted-text">{t("protocol.empty")}</span>;
    default:
      return <>{text(value)}</>;
  }
}

function TextComponent({ props }: { props: Record<string, unknown> }) {
  const { t } = useTranslation("runtime");
  if (!props.textKey) return null;
  return (
    <span
      className={text(props.className)}
      role={
        props.role === "status" || props.role === "alert"
          ? props.role
          : undefined
      }
    >
      {t(text(props.textKey), props.values as Record<string, unknown>)}
    </span>
  );
}

function MarkdownComponent({
  props,
  data,
}: {
  props: Record<string, unknown>;
  data?: unknown;
}) {
  const { t } = useTranslation();
  const path = text(props.valuePath);
  return (
    <MarkdownDisplay
      value={
        typeof props.value === "string"
          ? props.value
          : props.textKey
            ? props.code === true
              ? "```\n" + t(text(props.textKey)) + "\n```"
              : t(text(props.textKey))
            : path
              ? pathValue(data, path)
              : data
      }
    />
  );
}

function ButtonComponent({
  props,
  data,
  dataMap,
  readOnly,
  emit,
}: {
  props: Record<string, unknown>;
  data?: unknown;
  dataMap?: Record<string, unknown>;
  readOnly: boolean;
  emit: (event: string, payload?: unknown) => void;
}) {
  const { t } = useTranslation(["runtime", "admin"]);
  if (props.action)
    return (
      <ActionControl
        action={props.action as Parameters<typeof ActionControl>[0]["action"]}
        record={data}
        dataMap={dataMap}
        readOnly={readOnly || props.disabled === true}
        emit={emit}
      />
    );
  if (readOnly && props.hideInPreview === true) return null;
  return (
    <Button
      type="button"
      variant={
        (text(props.variant) || "default") as ComponentProps<
          typeof Button
        >["variant"]
      }
      size={
        (text(props.size) || "default") as ComponentProps<typeof Button>["size"]
      }
      disabled={readOnly || props.disabled === true}
      onClick={() => emit("click", props.payload)}
    >
      {t(text(props.labelKey), {
        replace: props.labelArgs as Record<string, unknown> | undefined,
      })}
    </Button>
  );
}

export function createAdminRegistry(): ComponentRegistry {
  const registry = new ComponentRegistry();
  registry.register("page-heading", "1.0", PageHeadingComponent);
  registry.register("search", "1.0", SearchComponent);
  registry.register("data-table", "1.0", DataTableComponent);
  registry.register("text", "1.0", TextComponent);
  registry.register("ai-analysis-panel", "1.0", AIAnalysisPanel);
  registry.register("ai-result", "1.0", AIResultComponent);
  registry.register("table-panel", "1.0", TablePanelComponent);
  registry.register("tree-table-panel", "1.0", TreeTablePanelComponent);
  registry.register("card-grid-panel", "1.0", CardGridPanelComponent);
  registry.register("master-detail-panel", "1.0", MasterDetailPanelComponent);
  registry.register("page-tabs", "1.0", PageTabsComponent);
  registry.register("button", "1.0", ButtonComponent);
  registry.register("markdown", "1.0", MarkdownComponent);
  registry.register("detail-panel", "1.0", DetailPanelComponent);
  registry.register("record-form-panel", "1.0", RecordFormPanelComponent);
  registry.register("search-picker-panel", "1.0", SearchPickerPanelComponent);
  registry.register("item-list", "1.0", ItemListComponent);
  registry.register("card", "1.0", CardComponent);
  registry.register("dialog", "1.0", DialogComponent);
  registry.register("action-form", "1.0", ActionForm);
  registry.register("batch-import", "1.0", BatchImport);
  registry.register("file-review-form", "1.0", FileReviewForm);
  registry.register("change-list-form", "1.0", ChangeListForm);
  registry.register("ai-model-settings", "1.0", AIModelSettings);
  registry.register("ai-usage-dashboard", "1.0", AIUsageDashboard);
  registerUsageSections(registry);
  registry.register("ai-agent-settings", "1.0", AIAgentSettings);
  registry.register("ai-agent-bindings", "1.0", AIAgentBindings);
  registry.register("metric-value", "1.0", MetricValue);
  registry.register("time-series", "1.0", TimeSeries);
  registry.register("horizontal-bars", "1.0", HorizontalBars);
  registry.register("distribution-pie", "1.0", DistributionPie);
  registry.register("settings-panel", "1.0", SettingsPanel);
  registry.register("identity-security-panel", "1.0", SecurityPanel);
  registry.register("identity-governance-panel", "1.0", PolicyPanel);
  registry.register("dictionary-panel", "1.0", DictionaryPanel);
  registry.register("menu-order-panel", "1.0", MenuOrderPanel);
  registry.register("remote-mcp-panel", "1.0", RemoteMcpPanel);
  registry.register("webmcp-panel", "1.0", WebMcpPanel);
  registry.register("approval-template-editor", "1.0", ApprovalTemplateEditor);
  registry.register("hr-onboarding-actions", "1.0", OnboardingActions);
  registry.register("hr-dossier-editor", "1.0", DossierEditor);
  registry.register("hr-provisioning-actions", "1.0", AccountSetup);
  registry.register("hr-employee-lifecycle", "1.0", EmployeeLifecycle);
  registry.register("hr-probation-review", "1.0", ProbationReview);
  registry.register("hr-employee-agreements", "1.0", EmployeeAgreements);
  registry.register("hr-my-agreements", "1.0", MyAgreements);
  registry.register("hr-reminder-actions", "1.0", ReminderActions);
  registry.register("hr-expiry-editor", "1.0", ExpiryEditor);
  registry.register("hr-self-service", "1.0", SelfService);
  registry.register("hr-service-desk", "1.0", ServiceDesk);
  registry.register("hr-performance-editor", "1.0", PerformanceEditor);
  registry.register("hr-pay-type-actions", "1.0", PayTypeActions);
  registry.register("hr-pay-type-editor", "1.0", PayTypeEditor);
  registry.register("hr-payer-actions", "1.0", PayerActions);
  registry.register("hr-salary-import", "1.0", SalaryImport);
  registry.register("hr-salary-editor", "1.0", SalaryEditor);
  registry.register("hr-pay-plan-editor", "1.0", PayPlanEditor);
  registry.register("hr-catalog-editor", "1.0", CatalogEditor);
  registry.register("hr-workforce-month", "1.0", WorkforceMonth);
  registry.register("hr-capacity-adjustment", "1.0", CapacityAdjustment);
  registry.register("hr-roster-export", "1.0", RosterExport);
  registry.register("approval-template-cards", "1.0", ApprovalTemplateCards);
  registry.register(
    "approval-application-form",
    "1.0",
    ApprovalApplicationForm,
  );
  registry.register("approval-instance-detail", "1.0", ApprovalInstanceDetail);
  registry.register("approval-instance-list", "1.0", ApprovalInstanceList);
  registry.register(
    "approval-workspace-navigation",
    "1.0",
    ApprovalWorkspaceNavigation,
  );
  registry.register("approval-management", "1.0", ApprovalManagement);
  registry.register("approval-request-feed", "1.0", ApprovalRequestFeed);
  registry.register("approval-inbox-detail", "1.0", ApprovalInboxDetail);
  registry.register("mail-compose-form", "1.0", ComposePanel);
  registry.register("mail-mailbox-form", "1.0", MailboxFormSlot);
  registry.register("mail-message-content", "1.0", MessageDetailPanel);
  registry.register("mail-message-list", "1.0", MailMessageList);
  registry.register("layout-tabs", "1.0", LayoutTabs);
  registry.register("layout-tab-panel", "1.0", LayoutTabPanel);
  registry.register("content-heading", "1.0", ContentHeading);
  registry.register("content-fields", "1.0", ContentFields);
  registry.register("content-notice", "1.0", ContentNotice);
  registry.register("content-table", "1.0", ContentTable);
  registry.register("inline-input", "1.0", InlineInput);
  for (const [name, renderer] of Object.entries({
    ...contentRenderers,
    ...fieldRenderers,
    ...overlayRenderers,
    ...compositeRenderers,
  })) {
    registry.register(name, "1.0", renderer);
  }
  registerKnowledgeComponents(registry);
  return registry;
}
