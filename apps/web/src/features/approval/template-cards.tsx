import { Search } from "lucide-react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { designSchema } from "./design";
import { TemplateIcon } from "./template-icon";

const card = designSchema
  .pick({
    templateCode: true,
    title: true,
    groupName: true,
    icon: true,
  })
  .extend({ id: z.number() });
const catalog = z.object({
  items: z.array(card),
  noAssignments: z.boolean().optional(),
});

export function ApprovalTemplateCards({
  data,
  dataRefreshing,
  events,
  emit,
  readOnly,
}: ComponentRendererProps) {
  const { t } = useTranslation("approval");
  const [params, setParams] = useSearchParams();
  const query = params.get("q") ?? "";
  const result = catalog.safeParse(data);
  if (!result.success)
    return data == null ? (
      <p role="status">{t("busy")}</p>
    ) : (
      <p role="alert">{t("invalid")}</p>
    );

  const selected = params.get("group");
  const categories = new Set<string>();
  const groups = new Map<string, z.infer<typeof card>[]>();
  const filter = query.trim().toLowerCase();
  for (const item of result.data.items) {
    const group = item.groupName ?? "";
    categories.add(group);
    if (selected !== null && selected !== group) continue;
    if (
      ![group || t("ungrouped"), item.title, item.templateCode].some((text) =>
        text.toLowerCase().includes(filter),
      )
    )
      continue;
    const entries = groups.get(group);
    if (entries) entries.push(item);
    else groups.set(group, [item]);
  }

  function update(key: string, value: string | null) {
    const next = new URLSearchParams(params);
    if (value === null) next.delete(key);
    else next.set(key, value);
    setParams(next, { replace: true });
  }

  return (
    <div aria-busy={dataRefreshing} className="@container min-w-0 space-y-5">
      <div className="flex flex-wrap items-start justify-between gap-3 border-b pb-3">
        <ToggleGroup
          aria-label={t("workspace.groups")}
          className="flex max-w-full flex-wrap gap-1"
          value={[selected === null ? "all" : "group:" + selected]}
          onValueChange={([value]) => {
            if (value) update("group", value === "all" ? null : value.slice(6));
          }}
        >
          <ToggleGroupItem value="all">
            {t("workspace.allGroups")}
          </ToggleGroupItem>
          {Array.from(categories, (group) => (
            <ToggleGroupItem
              key={group}
              value={"group:" + group}
              className="h-auto min-h-8 max-w-full py-1 wrap-anywhere whitespace-normal"
            >
              {group || t("ungrouped")}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
        <div className="relative w-full @lg:ms-auto @lg:w-52">
          <Search
            aria-hidden="true"
            className="pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            type="search"
            className="bg-muted/60 ps-9"
            aria-label={t("searchTemplates")}
            placeholder={t("searchTemplates")}
            value={query}
            onChange={(event) => update("q", event.target.value || null)}
          />
        </div>
      </div>
      {groups.size === 0 && (
        <p
          role="status"
          className="py-8 text-center text-sm text-muted-foreground"
        >
          {t(
            result.data.noAssignments
              ? "route.noAssignments"
              : result.data.items.length
                ? "noMatchingTemplates"
                : "noTemplates",
          )}
        </p>
      )}
      {Array.from(groups, ([group, items]) => (
        <section key={group} className="space-y-3">
          <h2 className="text-sm font-medium wrap-anywhere text-muted-foreground">
            {group || t("ungrouped")}
          </h2>
          <div className="grid grid-cols-1 gap-3 @min-[22rem]:grid-cols-2 @min-[34rem]:grid-cols-3 @min-[46rem]:grid-cols-4">
            {items.map((item) => (
              <Button
                key={item.id}
                type="button"
                variant="outline"
                className="h-auto min-h-15 min-w-0 justify-start gap-3 rounded-md bg-card px-4 py-3 text-start whitespace-normal shadow-none hover:border-sky-600/50 hover:bg-sky-600/5"
                disabled={readOnly || !events?.includes("open")}
                onClick={() => void emit("open", { id: item.id })}
              >
                <TemplateIcon name={item.icon} />
                <span className="min-w-0 wrap-anywhere">{item.title}</span>
              </Button>
            ))}
          </div>
        </section>
      ))}
    </div>
  );
}
