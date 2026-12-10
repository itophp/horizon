import { Badge } from "@/components/ui/badge";
import { skipToken, useQuery } from "@tanstack/react-query";
import { ArrowUpRight, type LucideIcon } from "lucide-react";
import { useId } from "react";
import { useTranslation } from "react-i18next";
import { NavLink } from "react-router";
import type {
  RuntimeNavigationBadge,
  RuntimeBadgeProvider,
} from "@/api/generated/runtime";
import { recordNavigation } from "@/lib/activity";
import { runtimeRead } from "@/lib/capabilities";
import { formatNumber } from "@/lib/format";
import { useSession } from "./auth";

type MenuBadgeSource = {
  applicationId: string;
  metadataVersion: string;
  badge: RuntimeNavigationBadge;
  provider: RuntimeBadgeProvider;
  localizedLabel?: string;
};

function dataField(value: unknown, field: string): unknown {
  return value && typeof value === "object" && Object.hasOwn(value, field)
    ? (value as Record<string, unknown>)[field]
    : undefined;
}

function externalMenuURL(value: string) {
  if (
    !/^https?:\/\/[^/]/i.test(value) ||
    /[\s\\]/u.test(value) ||
    Array.from(value).some((char) => char < " " || char.charCodeAt(0) === 127)
  )
    return;
  try {
    const url = new URL(value);
    if (url.hostname && !url.username && !url.password) return url.href;
  } catch {
    return;
  }
}

function useMenuBadge(menuKey: string, source?: MenuBadgeSource) {
  const session = useSession();
  const permitted =
    source &&
    (source.provider.permission === "authenticated" ||
      session.permissions.includes(source.provider.permission));
  const query = useQuery({
    queryKey: [
      "runtime-menu-badge",
      session.tenantId,
      session.account.id,
      session.identityBindingId,
      session.authorizationVersion,
      source?.applicationId,
      source?.metadataVersion,
      source?.provider.id,
      menuKey,
    ],
    queryFn:
      source && permitted
        ? async ({ signal }) => {
            const { badge, provider } = source;
            const input: Record<string, unknown> = Object.fromEntries(
              provider.input.map(({ target, literal }) => [
                target,
                JSON.parse(literal),
              ]),
            );
            const data = await runtimeRead(
              provider.capability.name,
              input,
              signal,
              provider.capability.version,
            );
            const record = provider.resultPath
              ? provider.resultPath.split(".").reduce(dataField, data)
              : data;
            const count = dataField(record, badge.field);
            return typeof count === "number" &&
              Number.isSafeInteger(count) &&
              count > 0
              ? count
              : null;
          }
        : skipToken,
    meta: { refreshAfter: source?.badge.refreshAfter ?? [] },
    retry: false,
    staleTime: 60_000,
    refetchInterval: 60_000,
    refetchOnWindowFocus: "always",
  });
  return permitted && query.isSuccess ? query.data : undefined;
}

export function ConsoleMenuLink({
  link,
  primary,
  accountCount,
}: {
  link: {
    to: string;
    external?: boolean;
    label: string;
    icon: LucideIcon;
    menuKey: string;
    badgeSource?: MenuBadgeSource;
  };
  primary: boolean;
  accountCount?: number;
}) {
  const { t, i18n } = useTranslation();
  const descriptionId = useId();
  const href = link.external ? externalMenuURL(link.to) : undefined;
  const count = useMenuBadge(
    link.menuKey,
    link.external && !href ? undefined : link.badgeSource,
  );
  const formatted = count ? formatNumber(count, i18n.language) : "";
  const description =
    count && link.badgeSource
      ? (link.badgeSource.localizedLabel?.replace(
          /\{\{\s*count\s*\}\}/g,
          () => formatted,
        ) ?? t(link.badgeSource.badge.labelKey, { count, formatted }))
      : undefined;

  const externalId = link.external ? `${descriptionId}-external` : undefined;
  const attributes = {
    "aria-label": link.label,
    "aria-describedby":
      [description ? descriptionId : undefined, externalId]
        .filter(Boolean)
        .join(" ") || undefined,
    title: description ? `${link.label} · ${description}` : link.label,
  };
  const content = (
    <>
      <link.icon className="console-nav-icon" size={17} aria-hidden />
      <span className="console-nav-label">{link.label}</span>
      {description && count ? (
        <>
          <Badge variant="outline" className="console-nav-count" aria-hidden>
            {count > 99 ? `${formatNumber(99, i18n.language)}+` : formatted}
          </Badge>
          <span id={descriptionId} className="sr-only">
            {description}
          </span>
        </>
      ) : accountCount !== undefined ? (
        <small>{accountCount}</small>
      ) : null}
      {externalId && (
        <>
          <ArrowUpRight
            className="console-nav-external"
            size={13}
            aria-hidden
          />
          <span id={externalId} className="sr-only">
            {t("navigation:opensInNewTab")}
          </span>
        </>
      )}
    </>
  );

  if (link.external) {
    if (!href) return null;
    return (
      <a {...attributes} href={href} target="_blank" rel="noopener noreferrer">
        {content}
      </a>
    );
  }

  return (
    <NavLink
      {...attributes}
      to={link.to}
      onClick={() => recordNavigation(link.to)}
      end={primary}
      className={({ isActive }) => (isActive ? "active" : "")}
    >
      {content}
    </NavLink>
  );
}
