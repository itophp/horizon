import { useState } from "react";
import {
  AtSign,
  ChevronRight,
  ClipboardCheck,
  Clock3,
  House,
  Search,
  Send,
  SquarePen,
  UserRound,
  type LucideIcon,
} from "lucide-react";
import { Link, NavLink, Outlet, useLocation } from "react-router";
import { useTranslation } from "react-i18next";
import { RouteDocumentTitle } from "@/app/router/document-title";
import { Button } from "@/components/ui/button";
import { Sheet, SheetTrigger } from "@/components/ui/sheet";
import { MobilePanel } from "./ui/panel";
import { MobileSearch } from "./ui/search";
import { MobileList } from "./ui/list";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { useRuntimeNavigation } from "@/features/application-runtime/catalog";
import { PublishedLogo, useBranding } from "@/features/governance/branding";
import {
  RuntimeProvider,
  useConfiguration,
} from "@/features/governance/runtime";
import { useSession } from "@/features/identity/auth";
import { BrandMark } from "@/features/identity/brand-mark";
import { ConsoleMenuLink } from "@/features/identity/console-menu-link";
import { initials } from "@/features/identity/shared";
import { destinations } from "./destinations";
import { LiquidLens } from "./liquid-lens";
import { Watermark } from "@/app/layouts/watermark";
import { runtimeIdentity } from "@/features/application-runtime/protocol/runtime-invalidation";
import { PersonalCenter } from "./personal-center";

export function MobileShell() {
  const session = useSession();
  return (
    <RuntimeProvider>
      <div className="mobile-app" key={runtimeIdentity(session)}>
        <Watermark displayName={session.account.username} />
        <Outlet />
      </div>
    </RuntimeProvider>
  );
}

type Entry = { label: string; to: string; icon: LucideIcon };

function LauncherSearch({ entries }: { entries: Entry[] }) {
  const { t } = useTranslation("mobile");
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const results = entries.filter(({ label }) =>
    label.toLocaleLowerCase().includes(query.trim().toLocaleLowerCase()),
  );
  return (
    <Sheet
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setQuery("");
      }}
    >
      <SheetTrigger
        render={
          <Button
            className="launcher-search"
            variant="ghost"
            aria-label={t("find")}
          />
        }
      >
        <LiquidLens />
        <Search aria-hidden />
      </SheetTrigger>
      <MobilePanel title={t("find")} size="list">
        <MobileSearch label={t("find")} value={query} onChange={setQuery} />
        <MobileList>
          {results.map(({ label, icon: Icon, to }) => (
            <Link
              to={to}
              key={to}
              onClick={() => {
                setOpen(false);
                setQuery("");
              }}
            >
              <Icon aria-hidden />
              {label}
              <ChevronRight aria-hidden />
            </Link>
          ))}
          {!results.length && <p role="status">{t("emptySearch")}</p>}
        </MobileList>
      </MobilePanel>
    </Sheet>
  );
}

function Welcome({ product }: { product: string }) {
  const { account } = useSession();
  const { t, i18n } = useTranslation("mobile");
  const zone = useConfiguration().value("display.timezone", "Asia/Shanghai");
  const today = new Intl.DateTimeFormat(i18n.language, {
    month: "long",
    day: "numeric",
    weekday: "long",
    timeZone: String(zone),
  }).format(new Date());
  return (
    <header className="platform-header">
      <div className="platform-brand">
        <div className="console-brand">
          <PublishedLogo />
          <BrandMark />
          <strong>{product}</strong>
        </div>
        <Link to="/me" aria-label={t("profile")}>
          <LiquidLens />
          <span className="mobile-avatar">{initials(account.username)}</span>
        </Link>
      </div>
      <h1>{t("greeting", { name: account.username })}</h1>
      <p>{today}</p>
    </header>
  );
}

export function Platform({ profile = false }: { profile?: boolean }) {
  const { t, i18n } = useTranslation("mobile");
  const { pathname } = useLocation();
  const session = useSession();
  const product = useBranding().text("branding.name", t("admin:brand"));
  const catalog = useRuntimeNavigation(session, { poll: true });
  const nav = destinations(catalog.data?.routes ?? [], "/approval");
  const menu =
    catalog.isSuccess && nav.landing
      ? catalog.data?.items.find(
          (item) =>
            item.applicationId === "approval" && item.route === "/approval",
        )
      : undefined;
  const locale = i18n.language === "zh-CN" ? "zhCN" : "en";
  const app = menu && {
    to: menu.route,
    label: menu.label?.[locale] ?? t(menu.labelKey),
    icon: ClipboardCheck,
    menuKey: menu.key,
    badgeSource: menu.badgeSource && {
      ...menu.badgeSource,
      applicationId: menu.applicationId,
      localizedLabel: menu.badgeSource.label?.[locale],
    },
  };
  const shortcuts: Entry[] = [];
  if (app) {
    const links = [
      [nav.apply, "available", SquarePen],
      [nav.list("pending"), "todo", Clock3],
      [nav.list("sent"), "sent", Send],
      [nav.list("cc"), "copied", AtSign],
    ] as const;
    for (const [to, key, icon] of links)
      if (to) shortcuts.push({ to, icon, label: t(key) });
  }
  const home = { to: "/home", label: t("home"), icon: House };
  const me = { to: "/me", label: t("me"), icon: UserRound };
  const entries = [
    ...(app ? [app] : []),
    ...shortcuts,
    home,
    { ...me, label: t("profile") },
  ];

  return (
    <div className="platform">
      <RouteDocumentTitle productName={product} />
      <main key={pathname}>
        <div aria-hidden className="platform-sky" />
        {profile ? (
          <PersonalCenter />
        ) : (
          <>
            <Welcome product={product} />
            <section className="mobile-apps">
              <h2>{t("apps")}</h2>
              {catalog.isPending ? (
                <Loading />
              ) : catalog.isError ? (
                <ErrorBanner
                  error={catalog.error}
                  onRetry={() => void catalog.refetch({ cancelRefetch: false })}
                />
              ) : app ? (
                <div className="app-tile">
                  <ConsoleMenuLink primary link={app} />
                  <ChevronRight aria-hidden />
                </div>
              ) : (
                <p role="status">{t("noApps")}</p>
              )}
            </section>
            {!!shortcuts.length && (
              <section className="mobile-shortcuts">
                <h2>{t("shortcuts")}</h2>
                <div>
                  {shortcuts.map(({ to, label, icon: Icon }) => (
                    <Link key={to} to={to}>
                      <span>
                        <Icon aria-hidden />
                      </span>
                      {label}
                    </Link>
                  ))}
                </div>
              </section>
            )}
          </>
        )}
      </main>
      <nav className="platform-dock" aria-label={t("mainNav")}>
        <div className="dock-tabs">
          <LiquidLens />
          {[home, me].map(({ to, icon: Icon, label }) => (
            <NavLink key={to} to={to} replace>
              <Icon aria-hidden />
              <span>{label}</span>
            </NavLink>
          ))}
        </div>
        <LauncherSearch entries={entries} />
      </nav>
    </div>
  );
}
