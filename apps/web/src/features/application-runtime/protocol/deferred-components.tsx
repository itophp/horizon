import { lazy, Suspense } from "react";
import { Loading } from "@/components/shared/feedback";
import type {
  ComponentRegistry,
  ComponentRenderer,
} from "./component-registry";

// Only trusted, statically named modules can supply a renderer. The boundary
// belongs to the component, so a cold import never replaces the page shell.
export function registerDeferredComponents(registry: ComponentRegistry) {
  function register(
    kind: string,
    version: string,
    load: () => Promise<ComponentRenderer>,
  ) {
    const View = lazy(async () => ({ default: await load() }));
    registry.register(kind, version, (props) => (
      <Suspense fallback={<Loading />}>
        <View {...props} />
      </Suspense>
    ));
  }
  register(
    "attendance-rule-draft",
    "1.0",
    async () => (await import("@/features/attendance/rules/editor")).RuleDraft,
  );
  register(
    "attendance-rule-section",
    "1.0",
    async () =>
      (await import("@/features/attendance/rules/editor")).RuleSection,
  );
  register(
    "chart",
    "1.0",
    async () => (await import("./shadcn-chart")).RuntimeChart,
  );
  register(
    "project-story-library",
    "1.0",
    async () =>
      (await import("@/features/projects/requirements/library")).StoryLibrary,
  );
  register(
    "project-requirements",
    "1.0",
    async () =>
      (await import("@/features/projects/requirements/workspace"))
        .RequirementWorkspace,
  );
  register(
    "batch-import",
    "1.0",
    async () => (await import("./batch-import")).BatchImport,
  );
  register(
    "file-review-form",
    "1.0",
    async () => (await import("./file-review-form")).FileReviewForm,
  );
  register(
    "ai-model-settings",
    "1.0",
    async () => (await import("./ai-model-settings")).AIModelSettings,
  );
  register(
    "ai-usage-dashboard",
    "1.0",
    async () =>
      (await import("@/features/ai/usage/dashboard")).AIUsageDashboard,
  );
  register(
    "digital-employee-workspace",
    "1.0",
    async () =>
      (await import("@/features/digitalemployees/workspace"))
        .DigitalEmployeeWorkspace,
  );
  register(
    "ai-agent-settings",
    "1.0",
    async () => (await import("./ai-agent-settings")).AIAgentSettings,
  );
  register(
    "ai-agent-bindings",
    "1.0",
    async () => (await import("./ai-agent-bindings")).AIAgentBindings,
  );
  register(
    "metric-value",
    "1.0",
    async () => (await import("./dashboard-components")).MetricValue,
  );
  register(
    "time-series",
    "1.0",
    async () => (await import("./dashboard-components")).TimeSeries,
  );
  register(
    "horizontal-bars",
    "1.0",
    async () => (await import("./dashboard-components")).HorizontalBars,
  );
  register(
    "distribution-pie",
    "1.0",
    async () => (await import("./dashboard-components")).DistributionPie,
  );
  register(
    "settings-panel",
    "1.0",
    async () => (await import("./platform-panels")).SettingsPanel,
  );
  register(
    "identity-security-panel",
    "1.0",
    async () =>
      (await import("@/features/identity/security-panel")).SecurityPanel,
  );
  register(
    "identity-governance-panel",
    "1.0",
    async () => (await import("@/features/identity/policy-panel")).PolicyPanel,
  );
  register(
    "dictionary-panel",
    "1.0",
    async () => (await import("./platform-panels")).DictionaryPanel,
  );
  register(
    "menu-order-panel",
    "1.0",
    async () => (await import("./menu-order-panel")).MenuOrderPanel,
  );
  register(
    "menu-order-panel",
    "1.1",
    async () => (await import("./menu-placement-panel")).MenuPlacementPanel,
  );
  register(
    "remote-mcp-panel",
    "1.0",
    async () => (await import("./platform-panels")).RemoteMcpPanel,
  );
  register(
    "webmcp-panel",
    "1.0",
    async () => (await import("./platform-panels")).WebMcpPanel,
  );
  register(
    "mail-compose-form",
    "1.0",
    async () => (await import("./mail-reply")).ComposeEntry,
  );
  register(
    "mail-mailbox-switcher",
    "1.0",
    async () => (await import("./mail-mailbox-picker")).MailboxSwitcher,
  );
  register(
    "mail-mailbox-form",
    "1.0",
    async () => (await import("./mail-mailbox-form")).MailboxFormSlot,
  );
  register(
    "mail-message-content",
    "1.0",
    async () => (await import("./mail-message-detail")).MessageDetailPanel,
  );
  register(
    "mail-message-list",
    "1.0",
    async () => (await import("./mail-message-list")).MailMessageList,
  );
  register(
    "knowledge-search",
    "1.0",
    async () =>
      (await import("@/features/knowledge/runtime-components")).KnowledgeSearch,
  );
  register(
    "knowledge-pagination",
    "1.0",
    async () =>
      (await import("@/features/knowledge/runtime-components"))
        .KnowledgePagination,
  );
  register(
    "knowledge-document-text",
    "1.0",
    async () =>
      (await import("@/features/knowledge/runtime-components"))
        .KnowledgeDocumentText,
  );
  for (const kind of [
    "filters",
    "metrics",
    "trend",
    "top-agents",
    "distribution",
    "rankings",
    "runs",
    "requests",
  ] as const) {
    register(
      `ai-usage-${kind}`,
      "1.0",
      async () =>
        (await import("@/features/ai/usage/runtime-sections")).usageSections[
          kind
        ],
    );
  }
}
