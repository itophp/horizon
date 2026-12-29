import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Check, ChevronLeft, ChevronRight, Plus, Search } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Modal } from "../controls";
import type { Flow, RequirementDocument } from "../model";
import { useStudio } from "./i18n";
import { linkStory } from "./operations";
import { StoryFilter } from "./story-filter";

const pageSize = 20;

export function StoryPicker({
  doc,
  flow,
  onChange,
  newStory,
  close,
}: {
  doc: RequirementDocument;
  flow: Flow;
  onChange: (doc: RequirementDocument) => void;
  newStory?: () => void;
  close: () => void;
}) {
  const t = useStudio();
  const { t: tr } = useTranslation();
  const [search, setSearch] = useState("");
  const [role, setRole] = useState<string>();
  const [moduleId, setModuleId] = useState<string>();
  const [selected, setSelected] = useState<boolean>();
  const [page, setPage] = useState(1);
  const modules = useMemo(
    () => new Map(doc.apps.map((a) => [a.id, a.name])),
    [doc.apps],
  );
  const roles = useMemo(() => {
    const options = new Map<string, string>();
    for (const story of doc.stories) {
      const name = story.role?.trim();
      if (name) options.set(name, name);
    }
    return options;
  }, [doc.stories]);
  const ids = new Set(flow.storyIds);
  const query = search.trim().toLowerCase();
  const matches = doc.stories.filter(
    (s) =>
      (moduleId === undefined || (s.appId ?? "") === moduleId) &&
      (role === undefined || (s.role?.trim() ?? "") === role) &&
      (selected === undefined || ids.has(s.id) === selected) &&
      (!query ||
        [s.name, s.description, s.role, modules.get(s.appId ?? "")].some((v) =>
          v?.toLowerCase().includes(query),
        )),
  );
  const pages = Math.max(1, Math.ceil(matches.length / pageSize));
  const current = Math.min(page, pages);
  const rows = matches.slice((current - 1) * pageSize, current * pageSize);
  function reset() {
    setSearch("");
    setRole(undefined);
    setModuleId(undefined);
    setSelected(undefined);
    setPage(1);
  }
  const scopes = [
    [undefined, t("storyAll")],
    [true, t("pickerSelected", { count: ids.size })],
    [false, t("pickerAvailable", { count: doc.stories.length - ids.size })],
  ] as const;
  return (
    <Modal title={t("pickerTitle", { name: flow.name })} close={close}>
      <div className="flex flex-wrap items-center gap-2">
        <label className="relative min-w-52 flex-1">
          <Search
            aria-hidden
            className="absolute left-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            className="pl-9"
            type="search"
            aria-label={t("pickerSearch")}
            placeholder={t("pickerSearch")}
            value={search}
            onChange={(e) => {
              setSearch(e.target.value);
              setPage(1);
            }}
          />
        </label>
        <StoryFilter
          label={t("storyModule")}
          all={t("pickerModules")}
          empty={t("storyUnassigned")}
          options={modules}
          value={moduleId}
          onChange={(v) => {
            setModuleId(v);
            setPage(1);
          }}
        />
        <StoryFilter
          label={t("storyFilterRole")}
          all={t("storyAllRoles")}
          empty={t("storyRoleEmpty")}
          options={roles}
          value={role}
          onChange={(v) => {
            setRole(v);
            setPage(1);
          }}
        />
        <Button type="button" size="sm" variant="ghost" onClick={reset}>
          {t("storyClearFilters")}
        </Button>
      </div>
      <div className="flex flex-wrap items-center gap-1">
        {scopes.map(([value, label]) => (
          <Button
            key={String(value)}
            type="button"
            size="sm"
            variant={selected === value ? "default" : "ghost"}
            aria-pressed={selected === value}
            onClick={() => {
              setSelected(value);
              setPage(1);
            }}
          >
            {label}
          </Button>
        ))}
        <small className="ml-auto text-muted-foreground" role="status">
          {t("storyMatches", { count: matches.length })}
        </small>
      </div>
      <div
        key={JSON.stringify([current, search, role, moduleId, selected])}
        className="h-[min(46dvh,480px)] overflow-y-auto rounded-lg border text-sm"
      >
        <div
          aria-hidden
          className="sticky top-0 z-10 grid grid-cols-[1fr_21%_18%] gap-3 border-b bg-muted px-3 py-2 text-xs text-muted-foreground"
        >
          <span className="pl-7">{t("storyName")}</span>
          <span>{t("storyModule")}</span>
          <span>{t("role")}</span>
        </div>
        {rows.map((s) => (
          <label
            key={s.id}
            className="grid cursor-pointer grid-cols-[minmax(0,1fr)_21%_18%] items-center gap-3 border-b px-3 py-2 last:border-0 hover:bg-muted/60 has-checked:bg-accent"
          >
            <span className="flex min-w-0 items-center gap-3">
              <Checkbox
                checked={ids.has(s.id)}
                onCheckedChange={(checked) =>
                  onChange(linkStory(doc, flow, s.id, checked))
                }
              />
              <span className="min-w-0">
                <span className="block font-medium wrap-anywhere">
                  {s.name}
                </span>
                {s.description && (
                  <span
                    className="line-clamp-2 text-xs text-muted-foreground wrap-anywhere"
                    title={s.description}
                  >
                    {s.description}
                  </span>
                )}
              </span>
            </span>
            <span className="wrap-anywhere">
              {modules.get(s.appId ?? "") ?? t("storyUnassigned")}
            </span>
            <span className="wrap-anywhere">
              {s.role?.trim() || t("storyRoleEmpty")}
            </span>
          </label>
        ))}
        {!rows.length && (
          <p className="p-8 text-center text-muted-foreground">
            {doc.stories.length ? t("noMatches") : t("recordStoriesFirst")}
          </p>
        )}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {newStory && (
          <Button
            size="sm"
            type="button"
            variant="outline"
            onClick={() => {
              close();
              newStory();
            }}
          >
            <Plus />
            {tr("projects:req.create_stories")}
          </Button>
        )}
        <small className="mr-auto text-muted-foreground">
          {t("pickerHint")}
        </small>
        {pages > 1 && (
          <>
            <Button
              type="button"
              variant="outline"
              size="icon-sm"
              aria-label={t("pickerPrev")}
              disabled={current === 1}
              onClick={() => setPage(current - 1)}
            >
              <ChevronLeft />
            </Button>
            <small>{t("pickerPage", { page: current, total: pages })}</small>
            <Button
              type="button"
              variant="outline"
              size="icon-sm"
              aria-label={t("pickerNext")}
              disabled={current === pages}
              onClick={() => setPage(current + 1)}
            >
              <ChevronRight />
            </Button>
          </>
        )}
        <Button size="sm" type="button" onClick={close}>
          <Check />
          {t("done")}
        </Button>
      </div>
    </Modal>
  );
}
