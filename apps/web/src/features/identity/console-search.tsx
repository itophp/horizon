import type { AdminSnapshot } from "@/api/generated/models";
import { matchesMenu, type MenuLink } from "./console-menus";
import { useEffect, useRef, useState } from "react";
import {
  ArrowUpRight,
  Users,
  Building2,
  Network,
  ShieldCheck,
  Command,
  Search,
  X,
  type LucideIcon,
} from "lucide-react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Empty, EmptyDescription } from "@/components/ui/empty";
import {
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
} from "@/components/ui/input-group";
import { Kbd } from "@/components/ui/kbd";
import {
  Popover,
  PopoverClose,
  PopoverContent,
  PopoverTitle,
} from "@/components/ui/popover";

export function ConsoleSearchBox({
  data,
  links,
}: {
  data: AdminSnapshot;
  links: readonly MenuLink[];
}) {
  const { t } = useTranslation();
  const [search, setSearch] = useState("");
  const matched = search.trim().toLowerCase();
  const menus = matched
    ? links.filter((link) => matchesMenu(link, matched)).slice(0, 7)
    : [];
  const results = matched
    ? [
        ...data.accounts
          .filter((item) =>
            `${item.fullName} ${item.username}`.toLowerCase().includes(matched),
          )
          .map((item) => ({
            key: `a-${item.id}`,
            label: item.fullName,
            kind: t("admin:nav.accounts"),
            href: `/accounts?q=${encodeURIComponent(item.username)}`,
            icon: Users,
          })),
        ...data.organizations
          .filter((item) =>
            `${item.name} ${item.code}`.toLowerCase().includes(matched),
          )
          .map((item) => ({
            key: `o-${item.id}`,
            label: item.name,
            kind: t("admin:nav.organizations"),
            href: `/organizations?q=${encodeURIComponent(item.code)}`,
            icon: Building2,
          })),
        ...data.departments
          .filter((item) =>
            `${item.name} ${item.code}`.toLowerCase().includes(matched),
          )
          .map((item) => ({
            key: `d-${item.id}`,
            label: item.name,
            kind: t("admin:nav.departments"),
            href: `/departments?q=${encodeURIComponent(item.code)}`,
            icon: Network,
          })),
        ...data.roles
          .filter((item) =>
            `${item.name} ${item.code}`.toLowerCase().includes(matched),
          )
          .map((item) => ({
            key: `r-${item.id}`,
            label: item.name,
            kind: t("admin:nav.roles"),
            href: `/roles?q=${encodeURIComponent(item.code)}`,
            icon: ShieldCheck,
          })),
      ].slice(0, 7)
    : [];
  return (
    <ConsoleSearch
      value={search}
      onChange={setSearch}
      results={results}
      menus={menus}
    />
  );
}
export function ConsoleSearch({
  value,
  onChange,
  results,
  menus = [],
}: {
  value: string;
  onChange: (value: string) => void;
  menus?: readonly MenuLink[];
  results: Array<{
    key: string;
    label: string;
    kind: string;
    href: string;
    icon: LucideIcon;
  }>;
}) {
  const { t } = useTranslation();
  const matched = value.trim().length > 0;
  const searchRef = useRef<HTMLInputElement>(null);
  const searchGroupRef = useRef<HTMLDivElement>(null);
  const searchResultsRef = useRef<HTMLDivElement>(null);
  const returnFocus = useRef(false);
  useEffect(() => {
    function shortcut(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        searchRef.current?.focus();
      }
    }
    window.addEventListener("keydown", shortcut);
    return () => window.removeEventListener("keydown", shortcut);
  }, []);
  return (
    <Popover
      open={!!matched}
      onOpenChange={(open, details) => {
        if (open) return;
        if (
          details.reason === "outside-press" &&
          details.event.target instanceof Node &&
          searchGroupRef.current?.contains(details.event.target)
        ) {
          details.cancel();
          return;
        }
        returnFocus.current =
          details.reason === "escape-key" || details.reason === "close-press";
        onChange("");
      }}
    >
      <InputGroup className="global-search" ref={searchGroupRef}>
        <InputGroupAddon className="p-0">
          <Search size={16} aria-hidden />
        </InputGroupAddon>
        <InputGroupInput
          ref={searchRef}
          value={value}
          onChange={(event) => {
            returnFocus.current = false;
            onChange(event.target.value);
          }}
          onKeyDown={(event) => {
            if (event.key === "Escape") onChange("");
            if (event.key === "ArrowDown" && matched) {
              const firstResult =
                searchResultsRef.current?.querySelector<HTMLAnchorElement>(
                  "a[href]",
                );
              if (firstResult) {
                event.preventDefault();
                firstResult.focus();
              }
            }
          }}
          placeholder={t("navigation:globalSearch")}
          aria-label={t("navigation:globalSearch")}
          aria-expanded={!!matched}
          aria-controls="workspace-search-results"
          aria-haspopup="dialog"
        />
        <InputGroupAddon align="inline-end" className="p-0">
          <Kbd className="h-auto min-w-0">
            <Command size={11} />
            {t("admin:search.shortcut")}
          </Kbd>
        </InputGroupAddon>
      </InputGroup>
      <PopoverContent
        anchor={searchGroupRef}
        align="start"
        sideOffset={8}
        initialFocus={false}
        finalFocus={() => (returnFocus.current ? searchRef.current : false)}
        ref={searchResultsRef}
        className="global-search-results"
        id="workspace-search-results"
      >
        <div>
          <PopoverTitle>{t("admin:search.results")}</PopoverTitle>
          <PopoverClose
            render={<Button type="button" variant="ghost" />}
            aria-label={t("admin:actions.close")}
          >
            <X size={13} />
          </PopoverClose>
        </div>
        {menus.length > 0 && (
          <nav aria-label={t("navigation:matchedMenus")}>
            <h3>{t("navigation:matchedMenus")}</h3>
            {menus.map((link) => (
              <Link
                key={link.menuKey}
                to={link.to}
                onClick={() => onChange("")}
              >
                <link.icon size={16} />
                <span>
                  <strong>{link.label}</strong>
                  <small>
                    {[link.domainLabel, link.groupLabel]
                      .filter(Boolean)
                      .join(" / ")}
                  </small>
                </span>
                <ArrowUpRight size={13} />
              </Link>
            ))}
          </nav>
        )}
        {results.map((result) => (
          <Link key={result.key} to={result.href} onClick={() => onChange("")}>
            <result.icon size={16} />
            <span>
              <strong>{result.label}</strong>
              <small>{result.kind}</small>
            </span>
            <ArrowUpRight size={13} />
          </Link>
        ))}
        {!results.length && !menus.length && (
          <Empty className="p-4">
            <EmptyDescription>{t("admin:search.none")}</EmptyDescription>
          </Empty>
        )}
      </PopoverContent>
    </Popover>
  );
}
