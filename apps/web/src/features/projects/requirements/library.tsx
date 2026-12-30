import { useContext, useState, useId, useRef, useEffect } from "react";
import { useBlocker, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { Plus, Pencil, ArrowRight, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import {
  PresentationPermissions,
  type ComponentRendererProps,
} from "@/features/application-runtime/protocol/component-registry";
import { MarkdownDisplay } from "@/features/application-runtime/markdown";
import { errorText } from "@/lib/error-text";
import { invoke } from "./api";
import { Studio } from "./studio/studio";
import { FormProvider } from "react-hook-form";
import { useStoryEntry } from "./studio/story-entry";
import { StoryManager } from "./studio/story-manager";
import { prepareLibrary } from "./studio/operations";
import { Modal } from "./controls";
import { RecordEditor } from "./editor";
import {
  change,
  initialDraft,
  moveHistory,
  type Draft,
  type Focus,
} from "./state";
import {
  emptyDocument,
  librarySchema,
  type Collection,
  type RequirementDocument,
} from "./model";
import "./workspace.css";
import "./library.css";

const project = z.object({ id: z.number(), status: z.string() });
const response = z.object({ revision: z.number(), document: z.string() });
type Section = "stories" | "features" | "flows";

export function StoryLibrary({
  props,
  data,
  emit,
  readOnly,
  dataUnavailable,
}: ComponentRendererProps) {
  const { t } = useTranslation();
  const permissions = useContext(PresentationPermissions);
  const parsed = project.safeParse(data);
  if (readOnly) return <p>{t("projects:req.previewOnly")}</p>;
  if (
    dataUnavailable ||
    !permissions.includes("project.requirement.libraryGet")
  )
    return <p role="alert">{t("projects:req.noAccess")}</p>;
  if (!parsed.success)
    return (
      <p role="status">
        {t(data ? "projects:req.invalid" : "projects:req.loading")}
      </p>
    );
  return (
    <Library
      key={`${parsed.data.id}-${props.view}`}
      storiesOnly={props.view === "stories"}
      legacy={props.view === undefined}
      emit={emit}
      readOnly={
        parsed.data.status === "archived" ||
        !permissions.includes("project.requirement.librarySave")
      }
    />
  );
}

function Library({
  storiesOnly,
  legacy,
  emit,
  readOnly,
}: Pick<ComponentRendererProps, "emit" | "readOnly"> & {
  storiesOnly: boolean;
  legacy: boolean;
}) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const queryKey = ["project-requirements", useId()];
  const [local, setLocal] = useState<Draft>();
  const query = useQuery({
    queryKey,
    gcTime: 0,
    staleTime: Infinity,
    retry: false,
    queryFn: async ({ signal }) => {
      const { revision, document } = response.parse(
        await invoke(emit, "load", {}, signal),
      );
      const doc = revision
        ? librarySchema.parse(JSON.parse(document))
        : emptyDocument();
      return initialDraft(revision, storiesOnly ? doc : prepareLibrary(doc));
    },
  });
  const draft = local ?? query.data;
  const key = useRef<{ input: string; id: string } | undefined>(undefined);
  const save = useMutation({
    gcTime: 0,
    retry: false,
    mutationFn: async (d: Draft) => {
      const input = {
        expectedRevision: d.revision,
        document: JSON.stringify(librarySchema.parse(d.current)),
      };
      const encoded = JSON.stringify(input);
      if (key.current?.input !== encoded)
        key.current = { input: encoded, id: crypto.randomUUID() };
      return z.object({ revision: z.number() }).parse(
        await invoke(emit, "save", {
          ...input,
          operationKey: key.current.id,
        }),
      );
    },
    onSuccess: ({ revision }, d) => {
      key.current = undefined;
      const next = { ...d, revision, saved: d.current };
      client.setQueryData(queryKey, next);
      // A response acknowledges only its submitted snapshot. Keep edits and undo
      // history accumulated while the request was running.
      setLocal((latest) => ({ ...(latest ?? d), revision, saved: d.current }));
    },
  });
  const entry = useStoryEntry();
  const [storyModule, setStoryModule] = useState<string>();
  const pendingEntry = storiesOnly && entry.formState.isDirty;
  const changed = !!draft && draft.saved !== draft.current;
  const syncing = changed || save.isPending;
  const dirty = syncing || pendingEntry || save.isError;
  const blocked = useBlocker(dirty);
  const leaving = blocked.state === "blocked";
  const { mutate, status } = save;
  useEffect(() => {
    if (
      !draft ||
      readOnly ||
      !changed ||
      status === "pending" ||
      status === "error"
    )
      return;
    const timer = window.setTimeout(() => mutate(draft), leaving ? 0 : 300);
    return () => window.clearTimeout(timer);
  }, [changed, draft, mutate, status, readOnly, leaving]);
  useEffect(() => {
    if (blocked.state === "blocked" && !dirty) blocked.proceed();
  }, [blocked, dirty]);
  useEffect(() => {
    if (!dirty) return;
    const warn = (e: BeforeUnloadEvent) => {
      e.preventDefault();
      e.returnValue = true;
    };
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [dirty]);
  const [section, setSection] = useState<Section>("flows");
  const [story, setStory] = useState("");
  const [req, setReq] = useState("");
  const [params] = useSearchParams();
  const [flow, setFlow] = useState(() => params.get("flowId") ?? "");
  const [search, setSearch] = useState("");
  const [focus, inspect] = useState<Focus>();

  const [discard, setDiscard] = useState(false);
  const locked = readOnly || query.isFetching;
  const message = (e: unknown) =>
    e instanceof z.ZodError || e instanceof SyntaxError
      ? t("projects:req.invalid")
      : errorText(e, t);
  function refresh() {
    setDiscard(false);
    entry.reset();
    setLocal(undefined);
    save.reset();
    void query.refetch();
  }
  if (query.isError)
    return (
      <div role="alert">
        {message(query.error)}
        <Button onClick={refresh}>{t("projects:req.refresh")}</Button>
      </div>
    );
  if (!draft) return <p role="status">{t("projects:req.loading")}</p>;
  const doc = draft.current;

  const isStory = section === "stories";
  const rows = (isStory ? doc.stories : doc.features).filter((r) =>
    [r.name, r.id, r.description, r.acceptance, "source" in r ? r.source : ""]
      .join(" ")
      .toLowerCase()
      .includes(search.trim().toLowerCase()),
  );
  const selected =
    rows.find((r) => r.id === (isStory ? story : req)) ?? rows[0];
  const currentStory = isStory
    ? doc.stories.find((s) => s.id === selected?.id)
    : undefined;
  const currentReq =
    section === "features"
      ? doc.features.find((f) => f.id === selected?.id)
      : undefined;
  const relatedReqs = doc.features.filter((f) =>
    currentStory
      ? f.storyIds?.includes(currentStory.id)
      : f.id === currentReq?.id,
  );
  const relatedStories = doc.stories.filter((s) =>
    currentReq?.storyIds?.includes(s.id),
  );
  const flows = doc.flows.filter((f) =>
    currentStory
      ? f.storyIds?.includes(currentStory.id)
      : currentReq && f.featureIds.includes(currentReq.id),
  );
  const label = (kind: Collection) =>
    t(
      kind === "features"
        ? "projects:req.requirements"
        : "projects:req." + kind,
    );
  function navigate(next: Section, id = "") {
    setSection(next);
    setSearch("");
    if (next === "stories" && id) setStory(id);
    if (next === "features" && id) setReq(id);
    if (next === "flows" && id) setFlow(id);
  }
  function update(next: Draft) {
    if (!locked) {
      const pendingModule = entry.getValues("appId");
      if (
        pendingModule &&
        !next.current.apps.some((app) => app.id === pendingModule)
      )
        entry.resetField("appId");
      setLocal((latest) =>
        latest
          ? { ...next, revision: latest.revision, saved: latest.saved }
          : next,
      );
    }
  }
  function apply(next: RequirementDocument, id: string) {
    if (!focus || locked) return;
    update(
      change(draft!, focus.kind === "flows" ? prepareLibrary(next) : next),
    );
    inspect(undefined);
    if (
      focus.kind === "stories" ||
      focus.kind === "features" ||
      focus.kind === "flows"
    )
      navigate(focus.kind, id);
  }
  function create(kind: Collection) {
    inspect({
      kind,
      id: "",
      storyId: kind === "features" ? currentStory?.id : undefined,
      featureId: kind === "flows" ? currentReq?.id : undefined,
    });
  }
  const undo = () => update(moveHistory(draft, "undo"));
  const redo = () => update(moveHistory(draft, "redo"));
  const canUndo = !locked && draft.past.length > 0,
    canRedo = !locked && draft.future.length > 0;
  const shared = {
    doc,
    readOnly: !!locked,
    onChange: (next: RequirementDocument) => update(change(draft, next)),
    undo,
    redo,
    canUndo,
    canRedo,
    toolbar: (
      <>
        {!readOnly && !save.isError && (
          <small role="status" aria-live="polite">
            {syncing
              ? t("projects:req.autosaving")
              : pendingEntry
                ? t("projects:req.unaddedStory")
                : draft.revision
                  ? t("projects:req.saved")
                  : null}
          </small>
        )}
        <Button
          size="icon-xs"
          variant="ghost"
          disabled={query.isFetching || (syncing && !save.isError)}
          aria-label={t("projects:req.refresh")}
          onClick={() => (dirty ? setDiscard(true) : refresh())}
        >
          <RefreshCw />
        </Button>

        {save.isError && (
          <div className="req-error" role="alert">
            {message(save.error)} {t("projects:req.kept")}
            {!readOnly && (
              <Button
                size="sm"
                variant="outline"
                onClick={() => save.mutate(draft)}
              >
                {t("projects:req.retrySync")}
              </Button>
            )}
          </div>
        )}
      </>
    ),
  };
  return (
    <section
      className="req-workspace story-library"
      aria-label={t(
        storiesOnly ? "projects:tabs.stories" : "projects:tabs.requirements",
      )}
    >
      {storiesOnly ? (
        <FormProvider {...entry}>
          <StoryManager
            {...shared}
            selectedModule={storyModule}
            onSelect={setStoryModule}
          />
        </FormProvider>
      ) : (
        <Studio
          {...shared}
          flowId={flow}
          onFlow={setFlow}
          openStory={(id) => navigate("stories", id)}
          newStory={
            legacy ? () => inspect({ kind: "stories", id: "" }) : undefined
          }
          requirements={() => navigate("features")}
        />
      )}
      {section !== "flows" && !focus && (
        <Modal title={label(section)} close={() => navigate("flows")}>
          <div className="lib-split">
            <aside>
              <div className="lib-tools">
                <Input
                  aria-label={t("projects:req.search")}
                  placeholder={t("projects:req.search")}
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
                {!locked && (!isStory || legacy) && (
                  <Button size="sm" onClick={() => create(section)}>
                    <Plus />
                    {t("projects:req.create_" + section)}
                  </Button>
                )}
              </div>
              <div className="lib-list">
                {rows.map((r) => (
                  <Button
                    key={r.id}
                    variant="ghost"
                    aria-pressed={selected?.id === r.id}
                    onClick={() => (isStory ? setStory(r.id) : setReq(r.id))}
                  >
                    <small>{r.id}</small>
                    <strong>{r.name}</strong>
                    <small>{r.version}</small>
                  </Button>
                ))}
              </div>
              {!rows.length && (
                <p>
                  {t(
                    search
                      ? "projects:req.noResults"
                      : "projects:req.empty_" + section,
                  )}
                </p>
              )}
            </aside>
            {selected ? (
              <article key={section + selected.id}>
                <header>
                  <span>{selected.id}</span>
                  <h2>{selected.name}</h2>
                  {currentStory?.role && <small>{currentStory.role}</small>}
                  {!locked && (
                    <Button
                      size="sm"
                      variant="outline"
                      onClick={() =>
                        inspect({ kind: section, id: selected.id })
                      }
                    >
                      <Pencil />
                      {t("projects:req.edit")}
                    </Button>
                  )}
                </header>
                <div className="lib-links">
                  <strong>{label(isStory ? "features" : "stories")}</strong>
                  {(isStory ? relatedReqs : relatedStories).map((r) => (
                    <Button
                      key={r.id}
                      variant="outline"
                      size="sm"
                      onClick={() =>
                        navigate(isStory ? "features" : "stories", r.id)
                      }
                    >
                      {r.name}
                      <ArrowRight />
                    </Button>
                  ))}
                  {isStory && !locked && (
                    <Button size="sm" onClick={() => create("features")}>
                      <Plus />
                      {t("projects:req.addRequirement")}
                    </Button>
                  )}
                </div>
                <div className="lib-links">
                  <strong>{label("flows")}</strong>
                  {flows.map((f) => (
                    <Button
                      key={f.id}
                      size="sm"
                      variant="outline"
                      onClick={() => navigate("flows", f.id)}
                    >
                      {f.name}
                      <ArrowRight />
                    </Button>
                  ))}
                  {!isStory && !locked && (
                    <Button size="sm" onClick={() => create("flows")}>
                      <Plus />
                      {t("projects:req.create_flows")}
                    </Button>
                  )}
                  {isStory && !flows.length && (
                    <small>{t("projects:req.flowHint")}</small>
                  )}
                </div>
                <div className="lib-description">
                  {selected.description ? (
                    <MarkdownDisplay value={selected.description} />
                  ) : (
                    <p>{t("projects:req.noBody")}</p>
                  )}
                  {selected.acceptance && (
                    <>
                      <h3>{t("projects:req.acceptance")}</h3>
                      <p>{selected.acceptance}</p>
                    </>
                  )}
                  {currentStory?.source && (
                    <Collapsible>
                      <CollapsibleTrigger>
                        {t("projects:req.source")}
                      </CollapsibleTrigger>
                      <CollapsibleContent className="whitespace-pre-wrap">
                        {currentStory.source}
                      </CollapsibleContent>
                    </Collapsible>
                  )}
                </div>
              </article>
            ) : (
              <div className="lib-empty">
                {t(
                  search
                    ? "projects:req.noResults"
                    : "projects:req.hint_" + section,
                )}
              </div>
            )}
          </div>
        </Modal>
      )}
      {focus && (
        <Modal
          title={
            !focus.id && ["stories", "features", "flows"].includes(focus.kind)
              ? t("projects:req.create_" + focus.kind)
              : label(focus.kind)
          }
          close={() => inspect(undefined)}
        >
          <RecordEditor
            library
            focus={focus}
            doc={doc}
            readOnly={locked}
            onApply={apply}
            onCancel={() => inspect(undefined)}
          />
        </Modal>
      )}
      {discard && (
        <Modal
          title={t("projects:req.discardQuestion")}
          close={() => setDiscard(false)}
        >
          <Button variant="destructive" onClick={refresh}>
            {t("projects:req.reload")}
          </Button>
        </Modal>
      )}
      {blocked.state === "blocked" &&
        (save.isError || (!syncing && pendingEntry)) && (
          <Modal
            title={t(
              save.isError
                ? "projects:req.leaveLibrary"
                : "projects:req.leaveEntry",
            )}
            close={() => blocked.reset()}
          >
            <Button
              disabled={locked}
              variant="destructive"
              onClick={() => blocked.proceed()}
            >
              {t("projects:req.discard")}
            </Button>
            <Button onClick={() => blocked.reset()}>
              {t("projects:req.cancel")}
            </Button>
          </Modal>
        )}
    </section>
  );
}
