import { useTranslation } from "react-i18next";
import { Check, ChevronDown, ListRestart, Search } from "lucide-react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { DateFilter } from "./request-date";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { DirectoryReference } from "@/features/application-runtime/protocol/directory-reference";
import { useActions, type RuntimeProps } from "./runtime-actions";

export type Box = "submitted" | "pending" | "processed" | "cc";
type Template = { title: string; templateCode: string; groupName: string };
type Update = (changes: Record<string, string>) => void;

function TemplateFilter({
  items,
  code,
  change,
}: {
  items: Template[];
  code: string;
  change: Update;
}) {
  const { t } = useTranslation("approval");
  const groups = new Map<string, Map<string, string>>();
  for (const item of items) {
    const group = item.groupName || t("ungrouped");
    const templates = groups.get(group) ?? new Map<string, string>();
    if (!templates.has(item.templateCode))
      templates.set(item.templateCode, item.title);
    groups.set(group, templates);
  }
  const label = items.find((item) => item.templateCode === code)?.title;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            variant="ghost"
            size="sm"
            type="button"
            className="max-w-full"
          />
        }
      >
        <span className="truncate">{label || t("feed.template")}</span>
        <ChevronDown />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        <DropdownMenuItem onClick={() => change({ template: "" })}>
          {t("feed.allTemplates")}
          {!code && <Check />}
        </DropdownMenuItem>
        {Array.from(groups, ([group, templates]) => (
          <DropdownMenuSub key={group}>
            <DropdownMenuSubTrigger className="max-w-60 wrap-anywhere">
              {group}
            </DropdownMenuSubTrigger>
            <DropdownMenuSubContent>
              {Array.from(templates, ([id, title]) => (
                <DropdownMenuItem
                  key={id}
                  onClick={() => change({ template: id })}
                  className="max-w-64 wrap-anywhere"
                >
                  {title}
                  <span className="text-xs text-muted-foreground">{id}</span>
                  {code === id && <Check />}
                </DropdownMenuItem>
              ))}
            </DropdownMenuSubContent>
          </DropdownMenuSub>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

const candidates = z.object({
  items: z.array(
    z.object({
      applicantId: z.number(),
      applicantName: z.string(),
      applicantCode: z.string(),
    }),
  ),
});

function ApplicantFilter({
  runtime,
  box,
  id,
  change,
}: {
  runtime: RuntimeProps;
  box: Box;
  id: number;
  change: Update;
}) {
  const { t } = useTranslation("approval");
  const { request, can } = useActions(runtime);
  return (
    <div className="w-44 max-w-full">
      <DirectoryReference
        label={t("applicant")}
        disabled={!can("applicants", "approval.inbox.list")}
        id={id}
        onChange={(next) => change({ applicant: next ? String(next) : "" })}
        source={{
          permission: "approval.inbox.list",
          source: "approval-inbox-" + box,
          load: async ({ search, ids }, signal) => {
            const { items } = await request(
              "applicants",
              ids.length
                ? { box, applicantId: ids[0] }
                : { box, applicantSearch: search },
              candidates,
              signal,
            );
            const people = new Map(
              items.map((item) => [
                item.applicantId,
                {
                  id: item.applicantId,
                  label: item.applicantName,
                  code: item.applicantCode,
                },
              ]),
            );
            return { data: { items: Array.from(people.values()) } };
          },
        }}
      />
    </div>
  );
}

export function RequestFilters({
  runtime,
  box,
  items,
  statuses,
  params,
  change,
  clear,
  active,
}: {
  runtime: RuntimeProps;
  box: Box;
  items: Template[];
  statuses: Map<string, string>;
  params: URLSearchParams;
  change: Update;
  clear: () => void;
  active: boolean;
}) {
  const { t } = useTranslation("approval");
  const status = params.get("status") ?? "";
  const searchLabel = t(
    box === "submitted" ? "feed.searchMine" : "feed.search",
  );
  return (
    <div className="flex flex-wrap items-center gap-1.5 text-muted-foreground">
      {box !== "pending" && (
        <DropdownMenu>
          <DropdownMenuTrigger
            render={<Button type="button" size="sm" variant="ghost" />}
          >
            {statuses.get(status) || t("requestStatus")}
            <ChevronDown />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start">
            <DropdownMenuItem onClick={() => change({ status: "" })}>
              {t("feed.allStatus")}
              {!status && <Check />}
            </DropdownMenuItem>
            {Array.from(statuses, ([key, label]) => (
              <DropdownMenuItem
                key={key}
                onClick={() => change({ status: key })}
              >
                {label}
                {status === key && <Check />}
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      )}
      <TemplateFilter
        items={items}
        code={params.get("template") ?? ""}
        change={change}
      />
      {box !== "submitted" && (
        <ApplicantFilter
          runtime={runtime}
          box={box}
          id={Number(params.get("applicant")) || 0}
          change={change}
        />
      )}
      <DateFilter
        box={box}
        from={params.get("from") ?? ""}
        to={params.get("to") ?? ""}
        change={change}
      />
      {active && (
        <Button
          size="icon-sm"
          type="button"
          variant="ghost"
          title={t("feed.reset")}
          aria-label={t("feed.reset")}
          onClick={clear}
        >
          <ListRestart />
        </Button>
      )}
      <div className="relative ms-auto min-w-0 grow basis-48 sm:max-w-64">
        <Search className="pointer-events-none absolute start-2.5 top-1/2 size-4 -translate-y-1/2" />
        <Input
          type="search"
          value={params.get("q") ?? ""}
          placeholder={searchLabel}
          aria-label={searchLabel}
          className="bg-muted/50 ps-8 text-foreground"
          onChange={(e) => change({ q: e.target.value })}
        />
      </div>
    </div>
  );
}
