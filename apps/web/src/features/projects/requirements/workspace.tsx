import { useContext, useEffect, useId, useState } from "react";
import { useBlocker } from "react-router";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { Download, RefreshCw, Save, Search } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ChoiceSelect } from "@/components/shared/choice-select";
import {
  PresentationPermissions,
  type ComponentRendererProps,
} from "@/features/application-runtime/protocol/component-registry";
import { runtimeAllows } from "@/features/application-runtime/protocol/permission";
import { errorText } from "@/lib/error-text";
import {
  usePlans,
  useWorkspace,
  useWrite,
  type Plan,
  type Workspace,
} from "./api";
import { Board, type Selection } from "./board";
import { Modal } from "./controls";
import { Review, exportMarkdown } from "./review";
import {
  change,
  initialDraft,
  moveHistory,
  type Draft,
  type Focus,
} from "./state";
import "./workspace.css";

const projectSchema = z.object({ id: z.number(), status: z.string() });
type Props = Pick<ComponentRendererProps, "emit"> & { archived: boolean };
type Mode = "confirm" | "compare" | "release" | "reload";
type Drafts = Record<number, Draft | undefined>;
const dirty = (draft?: Draft) => !!draft && draft.current !== draft.saved;

export function RequirementWorkspace({
  data,
  readOnly,
  emit,
  dataUnavailable,
}: ComponentRendererProps) {
  const { t } = useTranslation();
  const permissions = useContext(PresentationPermissions);
  if (readOnly) return <p>{t("projects:req.previewOnly")}</p>;
  if (
    dataUnavailable ||
    !runtimeAllows(permissions, "project.requirement.planSearch") ||
    !runtimeAllows(permissions, "project.requirement.workspaceGet")
  )
    return <p role="alert">{t("projects:req.noAccess")}</p>;
  const project = projectSchema.safeParse(data);
  if (!project.success)
    return (
      <p role="status">
        {t(data ? "projects:req.invalid" : "projects:req.loading")}
      </p>
    );
  return (
    <PlanWorkspace
      key={project.data.id}
      archived={project.data.status === "archived"}
      emit={emit}
    />
  );
}

function PlanWorkspace({ archived, emit }: Props) {
  const { t } = useTranslation();
  const ctx = { emit, scope: useId() };
  const permissions = useContext(PresentationPermissions);
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  const plans = usePlans(ctx, query);
  const [chosen, setChosen] = useState<Plan>();
  const plan = chosen ?? plans.data?.[0];
  const [base, setBase] = useState<number>();
  const [drafts, setDrafts] = useState<Drafts>({});
  const [selection, select] = useState<Selection>({
    view: "flows",
    steps: "",
    pages: "",
    fields: "",
  });
  const [mode, setMode] = useState<Mode>();
  const [focus, inspect] = useState<Focus>();
  const [comparePlan, setComparePlan] = useState<Plan>();
  const [compareId, setCompareId] = useState<number>();
  const load = useWorkspace(ctx, plan?.id);
  const remote = load.data;
  const source =
    mode === "compare" && comparePlan?.id !== plan?.id
      ? comparePlan
      : undefined;
  const other = useWorkspace(ctx, source?.id);
  const comparison = source ? other.data : remote;
  const write = useWrite(ctx, (operation, revision) => {
    setDrafts((old) => {
      const active = old[operation.planId];
      return active
        ? {
            ...old,
            [operation.planId]: {
              ...active,
              saved: operation.document,
              revision,
            },
          }
        : old;
    });
  });
  const unsaved = Object.values(drafts).filter(dirty).length;
  const blocker = useBlocker(unsaved > 0 || write.isPending);
  useEffect(() => {
    if (!unsaved && !write.isPending) return;
    function guard(e: BeforeUnloadEvent) {
      e.preventDefault();
      e.returnValue = true;
    }
    window.addEventListener("beforeunload", guard);
    return () => window.removeEventListener("beforeunload", guard);
  }, [unsaved, write.isPending]);

  function problem(error: unknown) {
    return (
      <p className="req-error" role="alert">
        {error instanceof z.ZodError || error instanceof SyntaxError
          ? t("projects:req.invalid")
          : errorText(error, t)}
      </p>
    );
  }
  function version(
    revision: number,
    snapshot?: Workspace["baselines"][number],
  ) {
    return snapshot
      ? t("projects:req.baseline", {
          id: snapshot.id,
          revision: snapshot.revision,
        })
      : t("projects:req.draft", { revision });
  }
  function versions(data: Workspace) {
    return [
      { label: version(data.revision), value: "draft" },
      ...data.baselines.map((s) => ({
        label: version(s.revision, s),
        value: String(s.id),
      })),
    ];
  }
  function picker(
    selected: Plan | undefined,
    pick: (plan: Plan) => void,
    label: string,
  ) {
    const items = plans.data ?? [];
    const choices =
      selected && !items.some((p) => p.id === selected.id)
        ? [selected, ...items]
        : items;
    return (
      <ChoiceSelect
        aria-label={label}
        className="req-plan"
        value={selected ? String(selected.id) : null}
        disabled={
          write.isPending ||
          load.isFetching ||
          other.isFetching ||
          !choices.length
        }
        placeholder={label}
        options={choices.map((p) => ({
          label: p.title + " · #" + p.id,
          value: String(p.id),
        }))}
        onChange={(v) => {
          const next = choices.find((p) => String(p.id) === v);
          if (next) pick(next);
        }}
      />
    );
  }
  const history = plan && drafts[plan.id];
  const draft =
    remote &&
    (history && (dirty(history) || history.revision === remote.revision)
      ? history
      : initialDraft(remote.revision, remote.document));
  const conflict = !!draft && !!remote && draft.revision !== remote.revision;
  const snapshot = remote?.baselines.find((s) => s.id === base);
  const locked =
    archived ||
    !!snapshot ||
    !runtimeAllows(permissions, "project.requirement.batchApply");
  const readOnly = locked || write.isPending;
  const doc = snapshot?.document ?? draft?.current;
  const title = draft ? version(draft.revision, snapshot) : "";
  const savePending = dirty(draft);
  const previous =
    compareId === undefined
      ? comparison?.baselines.find((s) => source || s.id !== base)
      : comparison?.baselines.find((s) => s.id === compareId);
  const confirmed = remote?.baselines.some(
    (s) => s.revision === remote.revision,
  );
  function show(action?: Mode) {
    setMode(action);
    setComparePlan(undefined);
    setCompareId(conflict ? 0 : undefined);
  }
  function update(next: Draft) {
    if (!plan || readOnly) return;
    setDrafts((old) => ({ ...old, [plan.id]: next }));
    write.reset();
  }
  const otherDirty = unsaved - (savePending ? 1 : 0);
  const dialogTitle = mode ? t("projects:req." + mode) : "";
  return (
    <section
      className="req-workspace"
      aria-label={t("projects:tabs.requirements")}
    >
      <div className="req-strip req-main">
        <strong>{t("projects:req.plan")}</strong>
        {picker(
          plan,
          (next) => {
            setChosen(next);
            setBase(undefined);
            inspect(undefined);
            write.reset();
          },
          t("projects:req.plan"),
        )}
        <form
          className="req-plan-search"
          onSubmit={(e) => {
            e.preventDefault();
            if (plan) setChosen(plan);
            setQuery(search.trim());
          }}
        >
          <Input
            type="search"
            aria-label={t("projects:req.findPlan")}
            placeholder={t("projects:req.findPlan")}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
          <Button
            type="submit"
            aria-label={t("projects:req.search")}
            variant="ghost"
            size="icon-xs"
            disabled={plans.isFetching}
          >
            <Search />
          </Button>
        </form>
        {remote && (
          <ChoiceSelect
            aria-label={t("projects:req.version")}
            value={snapshot ? String(snapshot.id) : "draft"}
            disabled={write.isPending}
            options={versions(remote)}
            onChange={(v) => {
              setBase(v === "draft" ? undefined : Number(v));
              inspect(undefined);
              write.reset();
            }}
          />
        )}
        <Button
          variant="ghost"
          size="icon-sm"
          disabled={write.isPending || load.isFetching || plans.isFetching}
          aria-label={t("projects:req.refresh")}
          onClick={() => {
            void plans.refetch();
            if (plan) void load.refetch();
          }}
        >
          <RefreshCw />
        </Button>
        {plan && remote && draft && doc && !load.isError && (
          <>
            <span className="ml-auto text-xs" role="status">
              {t(
                write.isPending
                  ? "projects:req.saving"
                  : locked
                    ? "projects:req.readonly"
                    : savePending
                      ? "projects:req.dirty"
                      : draft.revision
                        ? "projects:req.saved"
                        : "projects:req.new",
              )}
            </span>
            {otherDirty > 0 && (
              <small>
                {t("projects:req.dirtyOther", { count: otherDirty })}
              </small>
            )}
            <Button variant="outline" size="sm" onClick={() => show("compare")}>
              {t("projects:req.compare")}
            </Button>
            <Button variant="outline" size="sm" onClick={() => show("release")}>
              {t("projects:req.release")}
            </Button>
            <Button
              variant="ghost"
              size="sm"
              onClick={() =>
                exportMarkdown(
                  doc,
                  plan.title,
                  title +
                    (savePending && !snapshot
                      ? " · " + t("projects:req.dirty")
                      : ""),
                )
              }
            >
              <Download />
              {t("projects:req.export")}
            </Button>
            {!locked && (
              <Button
                size="sm"
                disabled={
                  readOnly || !savePending || conflict || load.isFetching
                }
                onClick={() =>
                  write.mutate({
                    action: "save",
                    document: doc,
                    revision: draft.revision,
                    planId: plan.id,
                  })
                }
              >
                <Save />
                {t("projects:req.save")}
              </Button>
            )}
          </>
        )}
      </div>
      {plans.isError && problem(plans.error)}
      {!plans.isError && !plans.isPending && !plans.data.length && (
        <p className="p-3">
          {t(query ? "projects:req.noResults" : "projects:req.noPlan")}
        </p>
      )}
      {(plans.isPending || (plan && load.isPending)) && (
        <p role="status" className="p-3">
          {t("projects:req.loading")}
        </p>
      )}
      {load.isError && problem(load.error)}
      {write.isError && problem(write.error)}
      {plan && remote && draft && doc && !load.isError && (
        <>
          {snapshot && (
            <div className="req-strip">
              {t("projects:req.confirmed", {
                id: snapshot.confirmedBy,
                time: snapshot.confirmedAt,
              })}
            </div>
          )}
          {conflict && !snapshot && (
            <div className="req-strip" role="alert">
              {t("projects:req.conflict", { revision: remote.revision })}
              <Button
                variant="outline"
                size="xs"
                onClick={() => show("compare")}
              >
                {t("projects:req.compare")}
              </Button>
              <Button variant="ghost" size="xs" onClick={() => show("reload")}>
                {t("projects:req.reload")}
              </Button>
            </div>
          )}
          <Board
            key={plan.id + "-" + (snapshot?.id ?? "draft")}
            doc={doc}
            readOnly={readOnly}
            selected={selection}
            select={select}
            focus={focus}
            inspect={inspect}
            onChange={(next) => update(change(draft, next))}
            onUndo={() => update(moveHistory(draft, "undo"))}
            onRedo={() => update(moveHistory(draft, "redo"))}
            canUndo={!readOnly && draft.past.length > 0}
            canRedo={!readOnly && draft.future.length > 0}
          />
          {mode && (
            <Modal title={dialogTitle} close={() => show()}>
              {mode === "compare" && (
                <>
                  <div className="req-strip">
                    {picker(
                      source ?? plan,
                      (p) => {
                        setComparePlan(p);
                        setCompareId(undefined);
                      },
                      t("projects:req.previous"),
                    )}
                    {comparison && (
                      <ChoiceSelect
                        aria-label={t("projects:req.previousVersion")}
                        value={previous ? String(previous.id) : "draft"}
                        options={versions(comparison)}
                        onChange={(v) =>
                          setCompareId(v === "draft" ? 0 : Number(v))
                        }
                      />
                    )}
                  </div>
                  {other.isError && problem(other.error)}
                  {other.isFetching && <p>{t("projects:req.loading")}</p>}
                  {!readOnly && !draft.revision && !savePending && (
                    <div className="req-strip">
                      {t("projects:req.copyHint")}
                      {source && previous && (
                        <Button
                          size="sm"
                          onClick={() => {
                            update(change(draft, previous.document));
                            show();
                          }}
                        >
                          {t("projects:req.copy")}
                        </Button>
                      )}
                    </div>
                  )}
                </>
              )}
              {(mode === "release" || mode === "compare") && (
                <Review
                  doc={doc}
                  plan={plan.title}
                  version={title}
                  mode={mode}
                  previous={
                    mode === "compare"
                      ? (previous?.document ?? comparison?.document)
                      : undefined
                  }
                  previousTitle={
                    comparison
                      ? (source ?? plan).title +
                        " · " +
                        version(comparison.revision, previous)
                      : undefined
                  }
                  onEdit={(kind, id) => {
                    show();
                    inspect({ kind, id });
                  }}
                />
              )}
              {mode === "release" &&
                !snapshot &&
                !archived &&
                runtimeAllows(
                  permissions,
                  "project.requirement.baselineConfirm",
                ) && (
                  <Button
                    disabled={
                      savePending ||
                      !remote.revision ||
                      confirmed ||
                      write.isPending ||
                      conflict
                    }
                    onClick={() => show("confirm")}
                  >
                    {t("projects:req.confirm")}
                  </Button>
                )}
              {mode === "confirm" && (
                <>
                  <p>
                    {t("projects:req.confirmHint", {
                      revision: draft.revision,
                    })}
                  </p>
                  <Button
                    disabled={
                      write.isPending ||
                      load.isFetching ||
                      conflict ||
                      savePending
                    }
                    onClick={() => {
                      show();
                      write.mutate({
                        action: "confirm",
                        planId: plan.id,
                        revision: draft.revision,
                        document: doc,
                      });
                    }}
                  >
                    {t("projects:req.confirm")}
                  </Button>
                </>
              )}
              {mode === "reload" && (
                <Button
                  variant="destructive"
                  onClick={() => {
                    setDrafts((old) => ({ ...old, [plan.id]: undefined }));
                    write.reset();
                    show();
                  }}
                >
                  {t("projects:req.reload")}
                </Button>
              )}
            </Modal>
          )}
        </>
      )}
      {blocker.state === "blocked" && (
        <Modal title={t("projects:req.leave")} close={() => blocker.reset()}>
          <Button
            variant="destructive"
            disabled={write.isPending}
            onClick={() => blocker.proceed()}
          >
            {t("projects:req.discard")}
          </Button>
          <Button variant="outline" onClick={() => blocker.reset()}>
            {t("projects:req.cancel")}
          </Button>
        </Modal>
      )}
    </section>
  );
}
