import { runtimeAllows } from "./permission";
import { Alert } from "@/components/ui/alert";
import { useContext, useEffect, useState, type ReactNode } from "react";
import { useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import {
  Command,
  List,
  ListTree,
  Plug,
  SlidersHorizontal,
  Sparkles,
  Upload,
} from "lucide-react";
import { RuntimeTabs, TabsContent } from "./runtime-tabs";
import {
  PresentationPermissions,
  type ComponentRendererProps,
} from "./component-registry";
import { useWebMcp } from "@/features/webmcp/provider";

type LayoutTab = {
  id: string;
  labelKey: string;
  permission?: string;
  icon?: keyof typeof tabIcons;
  webMcpCount?: boolean;
};

const tabIcons = {
  command: Command,
  list: List,
  plug: Plug,
  sparkles: Sparkles,
  sliders: SlidersHorizontal,
  tree: ListTree,
  upload: Upload,
};

function WebMcpTabLabel({ label }: { label: string }) {
  const { t } = useTranslation("mcp");
  const { status, toolCount } = useWebMcp();
  if (status !== "connected") return label;
  return (
    <>
      <span aria-hidden>{label}</span>
      <span aria-hidden className="mcp-hub-count">
        {toolCount}
      </span>
      <span className="sr-only">
        {t("hub.pageTabAria", { count: toolCount })}
      </span>
    </>
  );
}

export function LayoutTabs({
  props,
  children,
  readOnly,
}: ComponentRendererProps) {
  const { t } = useTranslation();
  const permissions = useContext(PresentationPermissions);
  const [params, setParams] = useSearchParams();
  const tabs = ((props.tabs ?? []) as LayoutTab[]).filter((tab) =>
    runtimeAllows(permissions, tab.permission),
  );
  const param = typeof props.param === "string" ? props.param : "tab";
  const sessionKey =
    typeof props.sessionKey === "string" ? props.sessionKey : undefined;
  const storageKey = readOnly ? undefined : sessionKey;
  const requested = params.get(param);
  const [remembered, setRemembered] = useState(() => {
    if (!storageKey) return null;
    if (tabs.some(({ id }) => id === requested)) return requested;
    try {
      return sessionStorage.getItem(storageKey);
    } catch {
      return null;
    }
  });
  const current =
    tabs.find(({ id }) => id === requested) ??
    tabs.find(({ id }) => id === remembered) ??
    tabs[0];
  const activeId = current?.id;
  useEffect(() => {
    if (!sessionKey || !activeId) return;
    if (requested === activeId) return;
    setParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.set(param, activeId);
        return next;
      },
      { replace: true },
    );
  }, [activeId, param, requested, sessionKey, setParams]);

  if (!current)
    return <Alert variant="destructive">{t("runtime:denied")}</Alert>;
  return (
    <RuntimeTabs
      value={current.id}
      onValueChange={(value) => {
        if (!tabs.some(({ id }) => id === value)) return;
        if (storageKey) {
          setRemembered(value);
          try {
            sessionStorage.setItem(storageKey, value);
          } catch {
            // Switching tabs still works when storage is blocked.
          }
        }
        setParams(
          (previous) => {
            const next = new URLSearchParams(previous);
            if (Array.isArray(props.resetParams)) {
              for (const key of props.resetParams) {
                if (typeof key === "string") next.delete(key);
              }
            }
            next.set(param, value);
            return next;
          },
          { replace: Boolean(storageKey) },
        );
      }}
      label={props.labelKey ? t(String(props.labelKey)) : undefined}
      tabs={tabs.map((tab) => {
        const Icon = tab.icon && tabIcons[tab.icon];
        const label = t(tab.labelKey);
        return {
          id: tab.id,
          label: (
            <>
              {Icon && <Icon size={15} aria-hidden />}
              {tab.webMcpCount && !readOnly ? (
                <WebMcpTabLabel label={label} />
              ) : (
                label
              )}
            </>
          ),
        };
      })}
      hideSingleTab={Boolean(props.hideSingleTab)}
    >
      {children}
    </RuntimeTabs>
  );
}

export function LayoutTabPanel({
  props,
  children,
}: {
  props: Record<string, unknown>;
  children?: ReactNode;
}) {
  if (typeof props.tab !== "string") return null;
  return <TabsContent value={props.tab}>{children}</TabsContent>;
}
