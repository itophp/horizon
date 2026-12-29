import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Plus, Search } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { ChoiceSelect } from "@/components/shared/choice-select";
import type { Collection, RequirementDocument } from "./model";
import { kinds, type Filter } from "./state";

export function Modal({
  title,
  children,
  close,
}: {
  title: string;
  children: ReactNode;
  close: () => void;
}) {
  return (
    <Dialog
      open
      onOpenChange={(open) => {
        if (!open) close();
      }}
    >
      <DialogContent
        className="req-popup sm:max-w-4xl"
        aria-describedby={undefined}
      >
        <DialogTitle>{title}</DialogTitle>
        {children}
      </DialogContent>
    </Dialog>
  );
}

export function Catalog({
  library = false,
  doc,
  start,
  readOnly,
  edit,
}: {
  doc: RequirementDocument;
  start: Collection;
  library?: boolean;
  readOnly: boolean;
  edit: (kind: Collection, id: string) => void;
}) {
  const { t } = useTranslation();
  const [kind, setKind] = useState(start);
  const [query, setQuery] = useState("");
  const rows = doc[kind].filter((r) =>
    [
      r.name,
      r.id,
      "description" in r && typeof r.description === "string"
        ? r.description
        : "",
      "source" in r && typeof r.source === "string" ? r.source : "",
    ].some((v) => v.toLowerCase().includes(query.trim().toLowerCase())),
  );
  return (
    <>
      <div className="req-strip">
        {kinds
          .filter(
            (k) =>
              !library ||
              ["apps", "objects", "steps", "pages", "fields"].includes(k),
          )
          .map((k) => (
            <Button
              key={k}
              size="sm"
              variant={kind === k ? "secondary" : "ghost"}
              aria-pressed={kind === k}
              onClick={() => {
                setKind(k);
                setQuery("");
              }}
            >
              {t("projects:req.pair", {
                first: t("projects:req." + k),
                second: doc[k].length,
              })}
            </Button>
          ))}
      </div>
      <div className="req-strip">
        <Search size={15} />
        <Input
          className="flex-1"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          aria-label={t("projects:req.search")}
          placeholder={t("projects:req.search")}
        />
        {!readOnly && (
          <Button size="sm" onClick={() => edit(kind, "")}>
            <Plus />
            {t("projects:req.new")} {t("projects:req." + kind)}
          </Button>
        )}
      </div>
      <div className="req-library">
        {rows.map((row) => (
          <Button
            key={row.id}
            variant="ghost"
            onClick={() => edit(kind, row.id)}
          >
            <span>{row.id}</span>
            <strong>{row.name}</strong>
            <small>
              {"group" in row && typeof row.group === "string"
                ? row.group
                : "status" in row
                  ? t("projects:req." + row.status)
                  : "featureIds" in row && Array.isArray(row.featureIds)
                    ? row.featureIds.join(" · ")
                    : ""}
            </small>
            <span>{row.version}</span>
          </Button>
        ))}
        {!rows.length && (
          <p className="py-6 text-center text-muted-foreground">
            {t("projects:req.noResults")}
          </p>
        )}
      </div>
    </>
  );
}

export function Filters({
  doc,
  filter,
  onChange,
}: {
  doc: RequirementDocument;
  filter: Filter;
  onChange: (patch: Partial<Filter>) => void;
}) {
  const { t } = useTranslation();
  const groups = [...new Set(doc.apps.map((a) => a.group).filter(Boolean))];
  return (
    <div className="req-filters">
      <Input
        value={filter.query}
        onChange={(e) => onChange({ query: e.target.value })}
        aria-label={t("projects:req.stepQuery")}
        placeholder={t("projects:req.stepQuery")}
      />
      {(["group", "app", "flow", "story"] as const).map((name) => {
        const key = {
          app: "apps",
          group: "group",
          flow: "flows",
          story: "stories",
        } as const;
        const label = t("projects:req." + key[name]);
        const choices =
          name === "group"
            ? groups.map((value) => ({ value, label: value }))
            : doc[
                name === "app" ? "apps" : name === "flow" ? "flows" : "stories"
              ].map((r) => ({ value: r.id, label: r.id + " " + r.name }));
        return (
          <label key={name}>
            {label}
            <ChoiceSelect
              value={filter[name]}
              options={[
                { value: "", label: t("projects:req.all") },
                ...choices,
              ]}
              onChange={(v) => onChange({ [name]: v })}
            />
          </label>
        );
      })}
    </div>
  );
}

export function Split({
  table,
  graph,
  layout,
}: {
  table: ReactNode;
  graph: ReactNode;
  layout: "table" | "both" | "graph";
}) {
  const { t } = useTranslation();
  const [size, setSize] = useState(56);
  function resize(n: number) {
    setSize(Math.max(24, Math.min(76, Math.round(n))));
  }
  return (
    <div
      className="req-split"
      data-layout={layout}
      style={{
        gridTemplateColumns:
          layout === "both" ? size + "% 7px minmax(0,1fr)" : "minmax(0,1fr)",
      }}
    >
      <div hidden={layout === "graph"}>{table}</div>
      {layout === "both" && (
        <div
          role="separator"
          aria-label={t("projects:req.split")}
          aria-valuenow={size}
          aria-valuemin={24}
          aria-valuemax={76}
          aria-orientation="vertical"
          tabIndex={0}
          onKeyDown={(e) => {
            if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
              e.preventDefault();
              resize(size + (e.key === "ArrowLeft" ? -2 : 2));
            }
          }}
          onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
          onPointerMove={(e) => {
            if (!e.currentTarget.hasPointerCapture(e.pointerId)) return;
            const box = e.currentTarget.parentElement?.getBoundingClientRect();
            if (box) resize(((e.clientX - box.left) * 100) / box.width);
          }}
          onDoubleClick={() => setSize(56)}
        />
      )}
      <div hidden={layout === "table"}>{graph}</div>
    </div>
  );
}
