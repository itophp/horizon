import { useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import {
  Boxes,
  ChevronDown,
  Grip,
  LayoutDashboard,
  LayoutGrid,
  Search,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { Empty, EmptyDescription } from "@/components/ui/empty";
import {
  InputGroup,
  InputGroupInput,
  InputGroupAddon,
} from "@/components/ui/input-group";
import { recordNavigation } from "@/lib/activity";
import {
  activeConsoleMenu,
  groupMenus,
  matchesMenu,
  type MenuCatalog,
  type MenuLink,
} from "./console-menus";
import { ErrorBanner, Loading } from "./shared";

const filters = [
  { id: "all", label: "navigation:all", icon: LayoutGrid },
  { id: "applications", label: "navigation:applicationCenter", icon: Boxes },
  { id: "system", label: "navigation:systemWorkbench", icon: LayoutDashboard },
] as const;

export function ShortcutLinks({
  shortcuts,
  onNavigate,
}: {
  shortcuts: readonly MenuLink[];
  onNavigate?: () => void;
}) {
  const { t } = useTranslation();
  return (
    <nav className="console-shortcuts" aria-label={t("navigation:shortcuts")}>
      {shortcuts.map((link) => (
        <Link
          key={link.menuKey}
          to={link.to}
          aria-label={link.label}
          onClick={() => {
            recordNavigation(link.to);
            onNavigate?.();
          }}
        >
          <span className="shortcut-icon">
            <link.icon size={19} aria-hidden />
          </span>
          <span>
            <strong>{link.label}</strong>
            <small>{link.domainLabel}</small>
          </span>
        </Link>
      ))}
    </nav>
  );
}

function DomainColumn({
  items,
  active,
  onNavigate,
}: {
  items: MenuLink[];
  active?: MenuLink;
  onNavigate: () => void;
}) {
  const domain = items[0];
  return (
    <Collapsible defaultOpen className="menu-column">
      <h3>
        <CollapsibleTrigger render={<Button type="button" variant="ghost" />}>
          {domain.domainIcon && <domain.domainIcon aria-hidden />}
          <span>{domain.domainLabel}</span>
          <ChevronDown className="menu-chevron" aria-hidden />
        </CollapsibleTrigger>
      </h3>
      <CollapsibleContent>
        {groupMenus(items, "group").map((links) => (
          <section key={links[0].menuKey}>
            <h4>{links[0].groupLabel}</h4>
            {links.map((link) => (
              <Link
                key={link.menuKey}
                to={link.to}
                title={link.applicationLabel}
                aria-current={link === active ? "page" : undefined}
                onClick={() => {
                  recordNavigation(link.to);
                  onNavigate();
                }}
              >
                <link.icon size={16} aria-hidden />
                <span>{link.label}</span>
              </Link>
            ))}
          </section>
        ))}
      </CollapsibleContent>
    </Collapsible>
  );
}

export function ConsoleDirectory({
  catalog,
  pathname,
}: {
  catalog: MenuCatalog;
  pathname: string;
}) {
  const { t } = useTranslation();
  const { directoryOpen: open, setDirectoryOpen: setOpen } = catalog;
  useLayoutEffect(() => () => setOpen(false), [setOpen]);
  const [query, setQuery] = useState("");
  const [workspace, setWorkspace] = useState("all");
  const input = useRef<HTMLInputElement>(null);
  const results = useRef<HTMLDivElement>(null);
  const search = query.trim().toLowerCase();
  const active = activeConsoleMenu(catalog.links, pathname);
  const visible = (link: MenuLink) =>
    workspace === "all" || workspace === link.workspace;
  const links =
    open && catalog.catalogReady
      ? catalog.links.filter(
          (link) => visible(link) && (!search || matchesMenu(link, search)),
        )
      : [];
  const shortcuts = search ? [] : catalog.shortcuts.filter(visible);
  const close = () => setOpen(false);

  function onKeyDown(event: KeyboardEvent) {
    if (event.nativeEvent.isComposing || !results.current) return;
    const fromInput = event.target === input.current;
    if (!fromInput && !(event.target instanceof HTMLAnchorElement)) return;
    const anchors = Array.from(
      results.current.querySelectorAll<HTMLAnchorElement>("a[href]"),
    );
    if (!anchors.length) return;
    if (fromInput && event.key === "Enter" && search) {
      event.preventDefault();
      anchors[0].click();
    }
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    event.preventDefault();
    const from =
      event.target instanceof HTMLAnchorElement
        ? anchors.indexOf(event.target)
        : -1;
    const index =
      (from < 0 && event.key === "ArrowUp" ? 0 : from) +
      (event.key === "ArrowDown" ? 1 : -1);
    (anchors[index] ?? input.current)?.focus();
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (next) {
          setWorkspace("all");
          setQuery("");
        }
        setOpen(next);
      }}
    >
      <DialogTrigger
        render={
          <Button
            type="button"
            variant="secondary"
            className="menu-launcher"
            aria-label={t("navigation:allMenus")}
          >
            <Grip aria-hidden />
            <span>{t("navigation:allMenus")}</span>
            <ChevronDown className="menu-chevron" aria-hidden />
          </Button>
        }
      />
      <DialogContent
        className="console-directory"
        initialFocus={input}
        onKeyDown={onKeyDown}
      >
        <div className="menu-toolbar">
          <DialogTitle>{t("navigation:allMenus")}</DialogTitle>
          <div
            className="menu-filters"
            role="group"
            aria-label={t("navigation:workspace")}
          >
            {filters.map((filter) => (
              <Button
                key={filter.id}
                type="button"
                size="sm"
                variant={workspace === filter.id ? "secondary" : "ghost"}
                aria-pressed={workspace === filter.id}
                onClick={() => setWorkspace(filter.id)}
              >
                <filter.icon aria-hidden />
                {t(filter.label)}
              </Button>
            ))}
          </div>
          <InputGroup>
            <InputGroupAddon>
              <Search aria-hidden />
            </InputGroupAddon>
            <InputGroupInput
              ref={input}
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder={t("navigation:findMenu")}
              aria-label={t("navigation:findMenu")}
            />
          </InputGroup>
        </div>
        <div className="menu-results" ref={results}>
          {catalog.error && (
            <ErrorBanner
              error={catalog.error}
              onRetry={() => void catalog.retry()}
            />
          )}
          {catalog.loading && !catalog.catalogReady && <Loading />}
          {shortcuts.length > 0 && (
            <section>
              <h3>{t("navigation:shortcuts")}</h3>
              <ShortcutLinks shortcuts={shortcuts} onNavigate={close} />
            </section>
          )}
          {links.length > 0 ? (
            <nav className="menu-domains" aria-label={t("navigation:allMenus")}>
              {groupMenus(links, "domain").map((items) => (
                <DomainColumn
                  key={`${items[0].domain}/${search}`}
                  items={items}
                  active={active}
                  onNavigate={close}
                />
              ))}
            </nav>
          ) : (
            catalog.catalogReady && (
              <Empty role="status">
                <EmptyDescription>
                  {search
                    ? t("navigation:noMatches")
                    : t("navigation:noWorkspaceMenus")}
                </EmptyDescription>
              </Empty>
            )
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
