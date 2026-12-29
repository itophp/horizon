import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { BookOpen, Filter as Funnel, Plus, Redo2, Undo2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import type { Architecture, Collection, RequirementDocument } from "./model";
import {
  clearFilter,
  defaultSelection,
  selectSteps,
  type Filter,
  type Focus,
} from "./state";
import { Catalog, Filters, Modal, Split } from "./controls";
import { RecordEditor } from "./editor";
import { RequirementGraph } from "./graph";
import { RequirementGrid } from "./grid";
import { ArchitectureView } from "./architecture";

type View = Architecture | "flows";
export type Selection = {
  view: View;
  steps: string;
  pages: string;
  fields: string;
};
interface BoardProps {
  library?: boolean;
  flowId?: string;
  onFlow?: (id: string) => void;
  doc: RequirementDocument;
  readOnly: boolean;
  selected: Selection;
  select: (s: Selection) => void;
  onChange: (doc: RequirementDocument) => void;
  onUndo: () => void;
  onRedo: () => void;
  canUndo: boolean;
  canRedo: boolean;
  focus?: Focus;
  inspect: (item?: Focus) => void;
}
export function Board(props: BoardProps) {
  const {
    doc,
    readOnly,
    selected,
    select,
    onChange,
    onUndo,
    onRedo,
    canUndo,
    canRedo,
    focus,
    inspect,
  } = props;
  const { view } = selected;
  const { t } = useTranslation();
  const [layout, setLayout] = useState<"both" | "table" | "graph">("both");
  const [filter, setFilter] = useState<Filter>({
    ...clearFilter,
    flow: props.flowId ?? "",
  });
  const [savedFilter, saveFilter] = useState<Filter>();
  const [pending, setPending] = useState<string>();
  const [filters, setFilters] = useState(false);
  const [catalog, setCatalog] = useState<Collection>();
  const { matched, scope } = useMemo(
    () => selectSteps(doc, filter),
    [doc, filter],
  );
  const highlightIds = useMemo(() => matched.map((s) => s.id), [matched]);
  const current = defaultSelection(matched, selected.steps);
  const step = doc.steps.find((s) => s.id === current);
  const active = JSON.stringify(filter) !== JSON.stringify(clearFilter);
  function patch(changes: Partial<Filter>) {
    setFilter((old) => ({ ...old, ...changes }));
  }
  function edit(kind: Collection, id: string) {
    inspect({ kind, id });
  }
  function story(id: string) {
    edit("stories", id);
  }
  function editStep(id: string, section?: "edges" | "links") {
    inspect({ kind: "steps", id, section });
  }
  function locate(id: string) {
    if (!highlightIds.includes(id)) return setPending(id);
    select({ ...selected, view: "flows", steps: id });
  }
  function reference(kind: Architecture, id: string) {
    select({ ...selected, view: kind, [kind]: id });
  }
  function insert() {
    inspect({
      kind: "steps",
      id: "",
      after: current,
      flowId: filter.flow || undefined,
    });
  }
  function apply(next: RequirementDocument, id: string) {
    if (!focus) return;
    onChange(next);
    if (focus.kind === "steps")
      select({ ...selected, steps: id, view: "flows" });
    else if (focus.kind === "pages" || focus.kind === "fields")
      reference(focus.kind, id);
    inspect();
    if (catalog) setCatalog(focus.kind);
  }
  const links = step && [
    ...step.storyIds.map((id) => ({ id, kind: "stories" as const })),
    ...step.pageIds.map((id) => ({ id, kind: "pages" as const })),
    ...step.fieldIds.map((id) => ({ id, kind: "fields" as const })),
  ];
  return (
    <>
      {!props.library && (
        <div className="req-strip req-features">
          <strong>
            {t("projects:req.total", { count: doc.features.length })}
          </strong>
          {doc.features.map((f) => {
            const active = filter.features.includes(f.id);
            return (
              <Button
                key={f.id}
                variant={active ? "default" : "outline"}
                aria-pressed={active}
                size="sm"
                onClick={() =>
                  patch({
                    features: active
                      ? filter.features.filter((id) => id !== f.id)
                      : [...filter.features, f.id],
                  })
                }
              >
                <small>{f.id}</small>
                {f.name} <span>{f.version}</span>
                <small>{t("projects:req." + f.status)}</small>
              </Button>
            );
          })}
          <Button
            size="sm"
            variant="ghost"
            onClick={() => setCatalog("features")}
          >
            {t(readOnly ? "projects:req.features" : "projects:req.adjust")}
          </Button>
          <Button
            size="sm"
            className="ml-auto"
            variant="outline"
            onClick={() => setCatalog("apps")}
          >
            <BookOpen />
            {t("projects:req.catalog")}
          </Button>
        </div>
      )}
      <div className="req-strip req-tabs">
        {props.library && view === "flows" && (
          <>
            <Button
              size="xs"
              variant={!filter.flow ? "secondary" : "ghost"}
              onClick={() => {
                patch({ flow: "" });
                props.onFlow?.("");
              }}
            >
              {t("projects:req.allFlows")}
            </Button>
            {doc.flows.map((f) => (
              <Button
                size="xs"
                variant={filter.flow === f.id ? "secondary" : "ghost"}
                key={f.id}
                onClick={() => {
                  patch({ flow: f.id });
                  props.onFlow?.(f.id);
                }}
              >
                {f.name}
              </Button>
            ))}
            {filter.flow && (
              <Button
                size="xs"
                variant="outline"
                onClick={() => edit("flows", filter.flow)}
              >
                {t(readOnly ? "projects:req.details" : "projects:req.editFlow")}
              </Button>
            )}
          </>
        )}
        {!props.library &&
          (["flows", "pages", "fields"] as const).map((v) => (
            <Button
              size="sm"
              key={v}
              aria-pressed={view === v}
              variant={view === v ? "secondary" : "ghost"}
              onClick={() => select({ ...selected, view: v })}
            >
              {t("projects:req." + v)}
            </Button>
          ))}
        {!readOnly && view !== "flows" && (
          <>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={t("projects:req.undo")}
              disabled={!canUndo}
              onClick={onUndo}
            >
              <Undo2 />
            </Button>
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={t("projects:req.redo")}
              disabled={!canRedo}
              onClick={onRedo}
            >
              <Redo2 />
            </Button>
            <Button size="sm" variant="outline" onClick={() => edit(view, "")}>
              <Plus />
              {t("projects:req.new")}
            </Button>
          </>
        )}
        {!props.library && (
          <div className="req-segment ml-auto">
            {(["all", "changes"] as const).map((mode) => (
              <Button
                size="xs"
                key={mode}
                aria-pressed={filter.changes === (mode === "changes")}
                variant={
                  filter.changes === (mode === "changes")
                    ? "secondary"
                    : "ghost"
                }
                onClick={() => patch({ changes: mode === "changes" })}
              >
                {t("projects:req." + mode)}
              </Button>
            ))}
          </div>
        )}
        <Button
          className={props.library ? "ml-auto" : undefined}
          variant={filters ? "secondary" : "ghost"}
          size="icon-sm"
          aria-label={t("projects:req.filter")}
          onClick={() => setFilters(!filters)}
        >
          <Funnel />
        </Button>
        {active && (
          <Button
            variant="ghost"
            size="xs"
            onClick={() => setFilter(clearFilter)}
          >
            {t("projects:req.clear")}
          </Button>
        )}
        {savedFilter && (
          <Button
            variant="outline"
            size="xs"
            onClick={() => {
              setFilter(savedFilter);
              saveFilter(undefined);
            }}
          >
            {t("projects:req.restore")}
          </Button>
        )}
        <div className="req-segment">
          {(["both", "table", "graph"] as const).map((l) => (
            <Button
              size="xs"
              key={l}
              aria-pressed={layout === l}
              variant={layout === l ? "secondary" : "ghost"}
              onClick={() => setLayout(l)}
            >
              {t("projects:req." + l)}
            </Button>
          ))}
        </div>
      </div>
      {filters && <Filters doc={doc} filter={filter} onChange={patch} />}
      {!props.library && !doc.steps.length && !readOnly && view === "flows" && (
        <div className="req-strip req-setup">
          {t("projects:req.setup")}
          {(["apps", "features", "flows", "stories", "steps"] as const).map(
            (kind) => (
              <Button
                key={kind}
                size="xs"
                variant="outline"
                onClick={() => edit(kind, "")}
              >
                <Plus />
                {t("projects:req." + kind)}
              </Button>
            ),
          )}
        </div>
      )}
      <div className="req-stage">
        {view === "flows" ? (
          <Split
            layout={layout}
            table={
              <RequirementGrid
                doc={doc}
                steps={matched}
                selectedId={current}
                onSelect={locate}
                onEdit={editStep}
                readOnly={readOnly}
                onChange={onChange}
                onInsert={insert}
                onStory={story}
                onRef={reference}
                onFilter={() => setFilters(!filters)}
                onUndo={onUndo}
                onRedo={onRedo}
                canUndo={canUndo}
                canRedo={canRedo}
              />
            }
            graph={
              <RequirementGraph
                doc={doc}
                steps={scope}
                highlightIds={highlightIds}
                selectedId={current}
                onSelect={locate}
                onEdit={editStep}
                onApp={(app) => {
                  patch({ app });
                  setFilters(true);
                }}
                onFlow={(flow) => {
                  patch({ flow });
                  setFilters(true);
                }}
                full={layout === "graph"}
                onFull={() => setLayout(layout === "graph" ? "both" : "graph")}
              />
            }
          />
        ) : (
          <ArchitectureView
            doc={doc}
            kind={view}
            steps={matched}
            selectedId={selected[view]}
            onSelect={(id) => reference(view, id)}
            onStep={locate}
            onRef={reference}
            onStory={story}
            onChange={onChange}
            onEdit={edit}
            readOnly={readOnly}
            layout={layout}
          />
        )}
      </div>
      {view === "flows" && step && (
        <div className="req-strip req-related">
          <Button variant="link" size="xs" onClick={() => editStep(step.id)}>
            {t("projects:req.pair", { first: step.id, second: step.name })}
          </Button>
          {links?.map(({ id, kind }) => (
            <Button
              key={kind + id}
              variant="outline"
              size="xs"
              onClick={() =>
                kind === "stories" ? story(id) : reference(kind, id)
              }
            >
              {id} {doc[kind].find((r) => r.id === id)?.name}
            </Button>
          ))}
          <Button
            variant="ghost"
            size="xs"
            onClick={() => editStep(step.id, "links")}
          >
            {t("projects:req.details")}
          </Button>
        </div>
      )}
      {pending && (
        <Modal
          title={t("projects:req.filter")}
          close={() => setPending(undefined)}
        >
          <p>{t("projects:req.expand", { id: pending })}</p>
          <Button
            onClick={() => {
              saveFilter(filter);
              setFilter(clearFilter);
              select({ ...selected, view: "flows", steps: pending });
              setPending(undefined);
            }}
          >
            {t("projects:req.all")}
          </Button>
        </Modal>
      )}
      {catalog && !focus && (
        <Modal
          title={t("projects:req.catalog")}
          close={() => setCatalog(undefined)}
        >
          <Catalog doc={doc} readOnly={readOnly} start={catalog} edit={edit} />
        </Modal>
      )}
      {!props.library && focus && (
        <Modal title={t("projects:req." + focus.kind)} close={() => inspect()}>
          <RecordEditor
            focus={focus}
            doc={doc}
            readOnly={readOnly}
            onApply={apply}
            onCancel={() => inspect()}
          />
        </Modal>
      )}
    </>
  );
}
