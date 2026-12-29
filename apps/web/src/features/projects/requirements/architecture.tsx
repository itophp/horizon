import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { Pencil, Search, SquareArrowOutUpRight, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  architectureRows,
  filterArchitecture,
  type ArchitectureProps,
  type ArchitectureRow,
} from "./architecture-data";
import { architectureScene, type ArchitectureMode } from "./architecture-scene";
import { ArchitectureTable } from "./architecture-table";
import { Split } from "./controls";
import { GraphSurface } from "./graph-surface";
import { Trace } from "./architecture-trace";
import "./architecture.css";

export function ArchitectureView(props: ArchitectureProps) {
  return <ArchitectureContent key={props.kind} {...props} />;
}

function ArchitectureContent(props: ArchitectureProps) {
  const { doc, steps, kind, selectedId, onSelect, readOnly, layout, onEdit } =
    props;
  const { t } = useTranslation("projects");
  const [search, setSearch] = useState("");
  const all = useMemo(
    () => architectureRows(doc, steps, kind),
    [doc, steps, kind],
  );
  const query = layout === "graph" ? "" : search;
  const rows = useMemo(() => filterArchitecture(all, query), [all, query]);
  const selected = rows.find((row) => row.record.id === selectedId) ?? rows[0];
  const title = t("architecture." + kind);
  const empty = t(all.length ? "architecture.noHits" : "architecture.empty");
  function select(id: string) {
    if (!rows.some((row) => row.record.id === id)) setSearch("");
    onSelect(id);
  }
  const activeProps = {
    ...props,
    selectedId: selected?.record.id ?? "",
    onSelect: select,
  };
  return (
    <Split
      layout={layout}
      table={
        <section className="architecture-inventory" aria-label={title}>
          <header>
            <strong>{title}</strong>
            <div className="architecture-search">
              <Search aria-hidden />
              <Input
                type="search"
                aria-label={t("architecture.search")}
                placeholder={t("architecture.search")}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
              />
              {search && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-xs"
                  aria-label={t("architecture.clear")}
                  onClick={() => setSearch("")}
                >
                  <X />
                </Button>
              )}
            </div>
            <Button
              type="button"
              size="xs"
              variant="outline"
              disabled={!selected}
              onClick={() => onEdit(kind, selected.record.id)}
            >
              {readOnly ? <SquareArrowOutUpRight /> : <Pencil />}
              {t(readOnly ? "architecture.view" : "architecture.edit")}
            </Button>
          </header>
          {rows.length ? (
            <ArchitectureTable {...activeProps} rows={rows} />
          ) : (
            <p className="requirement-graph-status" role="status">
              {empty}
            </p>
          )}
          <footer>
            <span>
              {t("architecture.matches", {
                visible: rows.length,
                total: all.length,
              })}
            </span>
            {!readOnly && <span>{t("architecture.hint")}</span>}
          </footer>
        </section>
      }
      graph={
        <ArchitectureMap
          {...activeProps}
          rows={rows}
          selected={selected}
          empty={empty}
        />
      }
    />
  );
}

function ArchitectureMap({
  rows,
  selected,
  empty,
  ...props
}: ArchitectureProps & {
  rows: ArchitectureRow[];
  selected?: ArchitectureRow;
  empty: string;
}) {
  const { doc, kind, layout, onSelect, onEdit, onRef, onStep, onStory } = props;
  const { t } = useTranslation("projects");
  const pages = kind === "pages";
  const [mode, setMode] = useState<ArchitectureMode>(
    pages ? "tree" : "objects",
  );
  const modes: ArchitectureMode[] = pages
    ? ["tree", "jumps"]
    : ["objects", "impact"];
  const { model, actions } = useMemo(
    () =>
      architectureScene(
        doc,
        mode,
        selected,
        new Set(rows.map((row) => row.record.id)),
        t,
      ),
    [doc, mode, selected, rows, t],
  );
  function activate(key: string) {
    const action = actions.get(key);
    if (!action) return;
    const { kind: target, id } = action;
    if (action.edit) onEdit(target, id);
    else if (target === kind) onSelect(id);
    else if (target === "pages" || target === "fields") onRef(target, id);
    else if (target === "steps") onStep(id);
    else if (target === "stories") onStory(id);
  }
  const hint =
    mode === "jumps" && !model.edges.length
      ? t("architecture.noJump")
      : t("architecture." + mode + "Hint");
  return (
    <section
      className="requirement-graph architecture-map"
      aria-label={t("architecture." + mode)}
    >
      <header>
        {modes.map((item) => (
          <Button
            key={item}
            type="button"
            size="xs"
            variant={mode === item ? "secondary" : "ghost"}
            aria-pressed={mode === item}
            onClick={() => setMode(item)}
          >
            {t("architecture." + item)}
          </Button>
        ))}
        <span title={hint}>{hint}</span>
      </header>
      {layout !== "table" &&
        (selected && model.nodes.length ? (
          <GraphSurface
            key={model.topology}
            model={model}
            activate={activate}
            full={layout === "graph"}
          />
        ) : (
          <p className="requirement-graph-status" role="status">
            {selected ? t("graph.empty") : empty}
          </p>
        ))}
      {selected && <Trace {...props} row={selected} />}
    </section>
  );
}
