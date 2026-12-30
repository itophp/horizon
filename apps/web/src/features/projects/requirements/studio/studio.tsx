import { useState, useRef, useEffect, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import {
  BookOpen,
  ChevronRight,
  FileText,
  Layers,
  Maximize2,
  Minimize2,
  Pencil,
  Plus,
  Sparkles,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import type { RequirementDocument as Doc, Step } from "../model";
import { defaultSelection, updateRow } from "../state";
import { DevelopmentField } from "./development-status";
import { FlowDiagram } from "./flow-diagram";
import { ArchitecturePanel } from "./architecture-panel";
import { HeightDivider } from "./height-divider";
import { StepSheet } from "./step-sheet";
import { Modules, NavigationDialog, type NavigationEdit } from "./navigation";
import { DraftHistory, type DraftControls } from "./draft-history";
import { FlowStories, StoryCoverage } from "./stories";
import { NodeDialog, type Action } from "./node-dialog";
import { Assistant } from "./assistant";
import { removal } from "./operations";
import { useStudio } from "./i18n";
import "./studio.css";

const initialTableHeight = 64;

interface Props extends DraftControls {
  doc: Doc;
  flowId: string;
  onFlow: (id: string) => void;
  readOnly: boolean;
  onChange: (doc: Doc) => void;

  openStory: (id: string) => void;
  newStory?: () => void;
  requirements: () => void;
  toolbar: ReactNode;
}
export function Studio({
  doc,
  flowId,
  onFlow,
  readOnly,
  onChange,
  undo,
  redo,
  canUndo,
  canRedo,
  openStory,
  newStory,
  requirements,
  toolbar,
}: Props) {
  const { t: tr } = useTranslation();
  const t = useStudio();
  const [selection, setSelection] = useState<{ id: string; edge?: string }>({
    id: "",
  });
  function select(id: string, edge?: string) {
    setSelection({ id, edge });
  }
  const [expanded, expand] = useState(false);
  const [directory, showDirectory] = useState(false);
  const [nav, editNav] = useState<NavigationEdit>();
  const [action, edit] = useState<Action>();
  const [assistant, assist] = useState(false);
  const [ratio, resize] = useState(initialTableHeight);
  const content = useRef<HTMLDivElement>(null);
  const flow = doc.flows.find((f) => f.id === flowId) ?? doc.flows[0];
  const steps = doc.steps.filter((s) => s.flowId === flow?.id);
  const selectedId = defaultSelection(steps, selection.id);
  const step = steps.find((s) => s.id === selectedId);
  const module = doc.apps.find((a) => a.id === flow?.appId);
  const linked = new Set(doc.flows.flatMap((f) => f.storyIds ?? []));
  const storyProps = {
    doc,
    flow,
    readOnly,
    onChange,
    openStory: (id: string) => {
      showDirectory(false);
      openStory(id);
    },
    newStory:
      newStory &&
      (() => {
        showDirectory(false);
        newStory();
      }),
  };
  function go(id: string, stepId = "", edgeId?: string) {
    onFlow(id);
    select(stepId, edgeId);
    showDirectory(false);
  }
  function pick(id: string, edgeId?: string) {
    const node = doc.steps.find((s) => s.id === id);
    if (node) go(node.flowId, id, edgeId);
  }
  function apply(doc: Doc, id?: string) {
    onChange(doc);
    edit(undefined);
    assist(false);
    if (id) select(id);
    else if (action?.type === "delete" && selectedId === action.step.id) {
      const i = steps.indexOf(action.step);
      select((steps[i + 1] ?? steps[i - 1])?.id ?? "");
    }
  }
  function diagramAction(action: Action) {
    const node = action.step;
    if (node.flowId !== flow.id || readOnly) return;
    if (action.type === "delete") {
      const deletion = removal(doc, node);
      if (!deletion.confirm) {
        const i = steps.indexOf(node);
        onChange(deletion.remove(deletion.choices[0]));
        if (selectedId === node.id)
          select((steps[i + 1] ?? steps[i - 1])?.id ?? "");
        return;
      }
    }
    edit(action);
  }
  function openStep(step: Step) {
    select(step.id);
    edit({ type: "edit", step });
  }
  useEffect(() => {
    if (!expanded) return;
    const escape = (e: KeyboardEvent) => {
      if (
        e.key === "Escape" &&
        !e.defaultPrevented &&
        !e.isComposing &&
        !document.querySelector('[role="dialog"]') &&
        !(
          e.target instanceof Element &&
          e.target.closest("input,textarea,select,[contenteditable=true]")
        )
      )
        expand(false);
    };
    document.addEventListener("keydown", escape);
    return () => document.removeEventListener("keydown", escape);
  }, [expanded]);
  const available = flow && module;
  return (
    <div className="oa-studio" data-expanded={expanded}>
      <div className="oa-top">
        <div className="oa-title">
          <Layers aria-hidden="true" />
          {flow ? (
            <>
              <span>{module?.name ?? t("unassigned")}</span>
              <ChevronRight />
              <h2>{flow.name}</h2>
              {!readOnly && (
                <Button
                  variant="ghost"
                  size="sm"
                  type="button"
                  className="oa-action"
                  title={t("editFlow")}
                  onClick={() => editNav({ kind: "flows", id: flow.id })}
                >
                  <Pencil />
                </Button>
              )}
              <small>{t("developmentStatus")}</small>
              <DevelopmentField
                record={flow}
                readOnly={readOnly}
                onCommit={(next) => onChange(updateRow(doc, "flows", next))}
              />
            </>
          ) : (
            <h2>{t("analysis")}</h2>
          )}
        </div>
        <Button
          variant="ghost"
          size="sm"
          type="button"
          className="oa-action oa-end"
          onClick={() => showDirectory(true)}
        >
          <BookOpen />
          {t("coverage", { linked: linked.size, total: doc.stories.length })}
        </Button>
        <Button
          variant="ghost"
          size="sm"
          type="button"
          className="oa-action"
          onClick={requirements}
        >
          <FileText />
          {tr("projects:req.requirements")}
        </Button>
        <span className="oa-divider" aria-hidden="true" />
        <DraftHistory
          readOnly={readOnly}
          undo={undo}
          redo={redo}
          canUndo={canUndo}
          canRedo={canRedo}
        >
          {available && (
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => assist(true)}
            >
              <Sparkles />
              {t("localAI")}
            </Button>
          )}
        </DraftHistory>
        {toolbar}
        <Button
          variant="ghost"
          size="icon-xs"
          type="button"
          className="oa-action"
          title={t(expanded ? "collapse" : "expand")}
          onClick={() => expand(!expanded)}
        >
          {expanded ? <Minimize2 /> : <Maximize2 />}
        </Button>
      </div>
      <div className="oa-main">
        <Modules
          doc={doc}
          flow={flow}
          readOnly={readOnly}
          edit={editNav}
          go={go}
        />
        <section className="oa-middle" data-empty={!available}>
          {available ? (
            <div className="oa-content" ref={content} key={flow.id}>
              <div className="oa-above" style={{ flexBasis: ratio + "%" }}>
                <FlowStories
                  {...storyProps}
                  flow={flow}
                  stepStories={step?.storyIds ?? []}
                />
                <StepSheet
                  doc={doc}
                  flow={flow}
                  steps={steps}
                  selectedId={selectedId}
                  readOnly={readOnly}
                  onChange={onChange}
                  onSelect={select}
                  onEdit={openStep}
                />
              </div>
              <HeightDivider
                label={t("split")}
                value={ratio}
                initial={initialTableHeight}
                min={40}
                max={76}
                onChange={resize}
              />
              <FlowDiagram
                doc={doc}
                flow={flow}
                selectedEdge={
                  selection.id === selectedId ? selection.edge : undefined
                }
                selectedId={selectedId}
                onPick={pick}
                onAction={readOnly ? undefined : diagramAction}
                onStart={
                  readOnly
                    ? undefined
                    : () =>
                        content.current
                          ?.querySelector<HTMLInputElement>(
                            ".oa-step-quick input",
                          )
                          ?.focus()
                }
              />
            </div>
          ) : (
            <div className="oa-empty">
              {!doc.stories.length && <p>{tr("projects:req.empty_stories")}</p>}
              <p>
                {t(
                  flow
                    ? "chooseModule"
                    : doc.apps.length
                      ? "emptyFlow"
                      : "emptyModule",
                )}
              </p>
              {!readOnly && newStory && (
                <Button
                  size="sm"
                  type="button"
                  variant="outline"
                  onClick={newStory}
                >
                  <Plus />
                  {tr("projects:req.create_stories")}
                </Button>
              )}
            </div>
          )}
        </section>
        {available && (
          <ArchitecturePanel
            doc={doc}
            flow={flow}
            step={step}
            readOnly={readOnly}
            onChange={onChange}
          />
        )}
      </div>
      {directory && (
        <StoryCoverage
          {...storyProps}
          close={() => showDirectory(false)}
          go={(f, id) =>
            go(
              f.id,
              doc.steps.find(
                (s) => s.flowId === f.id && s.storyIds.includes(id),
              )?.id,
            )
          }
        />
      )}
      {!readOnly && nav && (
        <NavigationDialog
          key={nav.kind}
          doc={doc}
          edit={nav}
          close={() => editNav(undefined)}
          apply={(next, id) => {
            editNav(undefined);
            onChange(next);
            if (id) {
              go(id);
              if (!nav.id)
                requestAnimationFrame(() =>
                  content.current
                    ?.querySelector<HTMLInputElement>(".oa-step-quick input")
                    ?.focus(),
                );
            } else if (!nav.id)
              editNav({ kind: "flows", appId: next.apps.at(-1)?.id });
          }}
        />
      )}
      {!readOnly && flow && action && (
        <NodeDialog
          doc={doc}
          flow={flow}
          action={action}
          close={() => edit(undefined)}
          apply={apply}
        />
      )}
      {!readOnly && flow && assistant && (
        <Assistant
          doc={doc}
          step={step}
          flow={flow}
          close={() => assist(false)}
          apply={apply}
        />
      )}
    </div>
  );
}
