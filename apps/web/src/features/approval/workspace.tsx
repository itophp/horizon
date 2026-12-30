import { cn } from "cn";
import { ArrowUpRight, Files, LockKeyhole } from "lucide-react";
import { useContext } from "react";
import { useTranslation } from "react-i18next";
import { Link, Navigate } from "react-router";
import { Button } from "@/components/ui/button";
import { Empty, EmptyMedia, EmptyTitle } from "@/components/ui/empty";
import {
  PresentationPermissions,
  type ComponentRendererProps,
} from "@/features/application-runtime/protocol/component-registry";
import { runtimeAllows } from "@/features/application-runtime/protocol/permission";
import { useProtocolRuntime } from "@/features/application-runtime/protocol/runtime-context";

const sections = [
  { title: "", pages: ["approval.available"] },
  {
    title: "workspace.received",
    pages: [
      "approval.inbox-pending",
      "approval.inbox-processed",
      "approval.inbox-cc",
    ],
  },
  { title: "workspace.sent", pages: ["approval.request-list"] },
  { title: "workspace.manage", pages: ["approval.management"] },
] as const;

export function ApprovalWorkspaceNavigation({
  readOnly,
}: ComponentRendererProps) {
  const { t } = useTranslation("approval");
  const { application, pageId } = useProtocolRuntime();
  const permissions = useContext(PresentationPermissions);
  const groups = sections
    .map(({ title, pages }) => ({
      title,
      pages: pages.flatMap((id) =>
        application.pages.filter(
          (page) =>
            page.id === id && runtimeAllows(permissions, page.permission),
        ),
      ),
    }))
    .filter((section) => section.pages.length);

  // An authenticated workspace can be opened without any approval grants.
  // Only the selected Runtime page mounts its providers.
  const first = groups[0]?.pages[0];
  if (!first)
    return (
      <Empty role="status">
        <EmptyMedia variant="icon">
          <LockKeyhole aria-hidden="true" />
        </EmptyMedia>
        <EmptyTitle>{t("workspace.noAccess")}</EmptyTitle>
      </Empty>
    );
  if (!readOnly && pageId === "approval.home")
    return <Navigate replace to={first.route} />;

  const current =
    pageId === "approval.template-list" ? "approval.management" : pageId;
  return (
    <nav
      aria-label={t("workspace.navigation")}
      className="flex min-w-0 flex-wrap gap-1 rounded-lg bg-muted/60 p-2 text-sm md:sticky md:top-2 md:max-h-[calc(100dvh-9rem)] md:flex-col md:flex-nowrap md:gap-5 md:self-start md:overflow-y-auto"
    >
      {groups.map(({ title, pages }) => (
        <div
          key={title}
          className="flex min-w-0 shrink-0 flex-wrap gap-1 md:flex-col"
        >
          {title && (
            <h2 className="sr-only px-2 py-1 text-xs text-muted-foreground md:not-sr-only">
              {t(title)}
            </h2>
          )}
          {pages.map((page) => {
            const active = page.id === current;
            const className = cn(
              "flex min-h-11 items-center rounded-md px-2 py-2 wrap-anywhere outline-none focus-visible:ring-2 focus-visible:ring-ring md:min-h-9",
              active
                ? "bg-sky-600/10 font-semibold text-sky-900 dark:text-sky-200"
                : "hover:bg-muted",
            );
            return readOnly ? (
              <span className={className} key={page.id}>
                {t(page.titleKey)}
              </span>
            ) : (
              <Link
                key={page.id}
                className={className}
                aria-current={active ? "page" : undefined}
                to={page.route}
              >
                {t(page.titleKey)}
              </Link>
            );
          })}
        </div>
      ))}
    </nav>
  );
}

export function ApprovalManagement({
  emit,
  events,
  readOnly,
}: ComponentRendererProps) {
  const { t } = useTranslation("approval");
  return (
    <Button
      type="button"
      variant="outline"
      className="h-auto w-full max-w-lg items-start justify-start gap-3 bg-card p-4 text-start whitespace-normal"
      disabled={readOnly || !events?.includes("open")}
      onClick={() => void emit("open")}
    >
      <Files
        aria-hidden="true"
        className="size-5 text-amber-600 dark:text-amber-400"
      />
      <span className="grid flex-1 gap-1">
        <span className="font-semibold">{t("workspace.templates")}</span>
        <span className="text-sm/6 font-normal text-muted-foreground">
          {t("workspace.templatesDescription")}
        </span>
      </span>
      <ArrowUpRight aria-hidden="true" className="text-muted-foreground" />
    </Button>
  );
}
