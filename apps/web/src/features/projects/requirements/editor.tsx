import { useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { Plus, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { Checkbox } from "@/components/ui/checkbox";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { DialogFooter } from "@/components/ui/dialog";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { MarkdownDisplay } from "@/features/application-runtime/markdown";
import {
  documentSchema,
  librarySchema,
  requirement,
  type RequirementDocument,
  type Collection,
  type Edge,
  type Feature,
} from "./model";
import {
  directoryLoop,
  nextCode,
  references,
  statuses,
  updateRow,
  type Focus,
  type Row,
} from "./state";

type Values = {
  firstStep: string;
  newApp: string;
  id: string;
  name: string;
  version: string;
  group: string;
  status: Feature["status"];
  description: string;
  source: string;
  acceptance: string;
  appId: string;
  flowId: string;
  parentId: string;
  role: string;
  kind: string;
  rule: string;
  objectId: string;
  refObjectId: string;
  featureIds: string[];
  storyIds: string[];
  pageIds: string[];
  fieldIds: string[];
  edges: Edge[];
  jumps: Edge[];
};

function options(rows: Row[]) {
  return rows.map((r) => ({ value: r.id, label: r.id + " · " + r.name }));
}

function Links({
  label,
  rows,
  value,
  onChange,
  readOnly,
}: {
  label: string;
  rows: Row[];
  value: string[];
  onChange: (v: string[]) => void;
  readOnly: boolean;
}) {
  const { t } = useTranslation();
  const [query, setQuery] = useState("");
  return (
    <fieldset className="req-links">
      <legend>
        {t("projects:req.pair", { first: label, second: value.length })}
      </legend>
      {rows.length > 0 ? (
        <>
          <Input
            aria-label={t("projects:req.findIn", { label })}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("projects:req.search")}
          />
          <div>
            {options(rows)
              .filter((o) =>
                o.label.toLowerCase().includes(query.toLowerCase()),
              )
              .map((o) => (
                <label key={o.value}>
                  <Checkbox
                    disabled={readOnly}
                    checked={value.includes(o.value)}
                    onCheckedChange={(v) =>
                      onChange(
                        v
                          ? [...value, o.value]
                          : value.filter((x) => x !== o.value),
                      )
                    }
                  />
                  {o.label}
                </label>
              ))}
          </div>
        </>
      ) : (
        <small>{t("projects:req.none")}</small>
      )}
    </fieldset>
  );
}

function Branches({
  rows,
  before,
  edges,
  onChange,
  readOnly,
}: {
  rows: Row[];
  before: Edge[];
  edges: Edge[];
  onChange: (edges: Edge[]) => void;
  readOnly: boolean;
}) {
  const { t } = useTranslation();
  function patch(id: string, delta: Partial<Edge>) {
    onChange(edges.map((e) => (e.id === id ? { ...e, ...delta } : e)));
  }
  const name = (id: string) =>
    [id, rows.find((r) => r.id === id)?.name].join(" ");
  return (
    <div className="req-branches">
      {edges.map((e, i) => {
        const old = before.find((b) => b.id === e.id);
        return (
          <div key={e.id}>
            <Input
              aria-label={t("projects:req.condition")}
              placeholder={t("projects:req.condition")}
              value={e.condition}
              readOnly={readOnly}
              onChange={(v) => patch(e.id, { condition: v.target.value })}
            />
            <ChoiceSelect
              aria-label={t("projects:req.target")}
              disabled={readOnly}
              options={options(rows)}
              value={e.to || null}
              placeholder={t("projects:req.target")}
              onChange={(to) => patch(e.id, { to })}
            />
            {!readOnly && (
              <Button
                type="button"
                size="icon-sm"
                variant="ghost"
                aria-label={t("projects:req.removeEdge", { index: i + 1 })}
                onClick={() => onChange(edges.filter((b) => b.id !== e.id))}
              >
                <Trash2 />
              </Button>
            )}
            {(!old || old.to !== e.to || old.condition !== e.condition) && (
              <small>
                {t("projects:req.changePreview", {
                  from: old
                    ? old.condition + " " + name(old.to)
                    : t("projects:req.new"),
                  to: e.condition + " " + name(e.to),
                })}
              </small>
            )}
          </div>
        );
      })}
      {before
        .filter((e) => !edges.some((b) => b.id === e.id))
        .map((e) => (
          <del key={e.id}>
            {e.condition} {name(e.to)}
          </del>
        ))}
      {!readOnly && (
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() =>
            onChange([
              ...edges,
              { id: crypto.randomUUID(), to: "", condition: "" },
            ])
          }
        >
          <Plus />
          {t("projects:req.branch")}
        </Button>
      )}
      {!edges.length && <small>{t("projects:req.noBranches")}</small>}
    </div>
  );
}

export function RecordEditor({
  library = false,
  focus,
  doc,
  readOnly,
  onApply,
  onCancel,
}: {
  focus: Focus;
  library?: boolean;
  doc: RequirementDocument;
  readOnly: boolean;
  onApply: (doc: RequirementDocument, id: string) => void;
  onCancel: () => void;
}) {
  const { t } = useTranslation();
  const { kind, id } = focus;
  const isRequirement = library && kind === "features";
  const startFlow = library && kind === "flows" && !id;
  const [flowIds, setFlowIds] = useState(() =>
    doc.flows.filter((f) => f.featureIds.includes(id)).map((f) => f.id),
  );
  const row = doc[kind].find((r) => r.id === id);
  const after = doc.steps.find((s) => s.id === focus.after);
  const { register, handleSubmit, control, setValue } = useForm<Values>({
    defaultValues: {
      firstStep: "",
      newApp: "",
      id: nextCode(doc, kind),
      name: "",
      version: kind === "stories" ? "r1" : "1.0",
      group: "",
      status: "add",
      description: "",
      source: "",
      acceptance: "",
      appId: after?.appId ?? "",
      flowId: focus.flowId ?? after?.flowId ?? "",
      parentId: "",
      role: "",
      kind: "",
      rule: "",
      objectId: "",
      refObjectId: "",
      featureIds: focus.featureId ? [focus.featureId] : [],
      storyIds: focus.storyId ? [focus.storyId] : [],
      pageIds: [],
      fieldIds: [],
      edges: [],
      jumps: [],
      ...row,
    },
  });
  const values = useWatch({ control }) as Values;
  const [error, setError] = useState("");
  const [preview, setPreview] = useState(readOnly);
  const isStep = kind === "steps";
  const isPage = kind === "pages";
  const isField = kind === "fields";
  const branches = isPage ? "jumps" : "edges";
  function apply(input: Values) {
    if (readOnly) return;
    const creatingApp =
      library && !input.appId && input.newApp.trim() && (isStep || startFlow);
    const appId = creatingApp ? nextCode(doc, "apps") : input.appId;
    const schema = isRequirement
      ? requirement
      : library && kind === "stories"
        ? librarySchema.shape.stories.element
        : documentSchema.shape[kind].element;
    const value = schema.safeParse({
      ...input,
      appId: kind === "stories" && !appId ? undefined : appId,
      id: input.id.trim(),
      version: input.version.trim(),
    });
    if (!value.success) return setError(t("projects:req.required"));
    const v = value.data;
    if (!row && doc[kind].some((r) => r.id === v.id))
      return setError(t("projects:req.duplicate"));
    if (
      (kind !== "stories" && "appId" in v && !v.appId) ||
      ("flowId" in v && !v.flowId) ||
      ("objectId" in v && !v.objectId)
    )
      return setError(t("projects:req.linkRequired"));
    if (isPage && directoryLoop(doc, v.id, input.parentId))
      return setError(t("projects:req.loop"));
    let next = updateRow(doc, kind, v, focus.after);
    if (isRequirement) {
      next.flows = doc.flows.map((f) => {
        const include = flowIds.includes(f.id);
        if (include === f.featureIds.includes(v.id)) return f;
        return {
          ...f,
          featureIds: include
            ? [...f.featureIds, v.id]
            : f.featureIds.filter((k) => k !== v.id),
        };
      });
    }
    if (creatingApp) {
      next = updateRow(next, "apps", {
        id: appId,
        name: input.newApp.trim(),
        version: "1.0",
        group: "",
      });
    }
    if (startFlow && appId) {
      next.flows = next.flows.map((f) => (f.id === v.id ? { ...f, appId } : f));
    }
    if (startFlow && input.firstStep.trim()) {
      if (!appId) return setError(t("projects:req.needApp"));
      const storyIds = [
        ...new Set(
          doc.features
            .filter((f) => input.featureIds.includes(f.id))
            .flatMap((f) => f.storyIds ?? []),
        ),
      ];
      next = updateRow(next, "steps", {
        id: nextCode(doc, "steps"),
        name: input.firstStep.trim(),
        version: "1.0",
        flowId: v.id,
        appId,
        role: input.role,
        storyIds,
        fieldIds: [],
        pageIds: [],
        edges: [],
      });
    }
    onApply(next, v.id);
  }
  const field = (
    name: "id" | "name" | "version" | "role" | "kind" | "group",
  ) => (
    <label>
      {t(
        library && name === "name"
          ? "projects:req.title_" + kind
          : "projects:req." + name,
      )}
      <Input
        {...register(name)}
        readOnly={readOnly || (name === "id" && !!row)}
      />
    </label>
  );
  const text = (name: "description" | "source" | "acceptance" | "rule") => (
    <label>
      {t("projects:req." + name)}
      <Textarea
        {...register(name)}
        rows={name === "description" ? 9 : 3}
        readOnly={readOnly}
      />
    </label>
  );
  const pick = (
    name: "flowId" | "objectId" | "parentId" | "refObjectId" | "appId",
    target: Collection,
    optional = false,
  ) => {
    const choices = options(
      doc[target].filter((r) => name !== "parentId" || r.id !== id),
    );
    if (optional) choices.unshift({ value: "", label: t("projects:req.none") });
    return (
      <label>
        {t("projects:req." + name)}
        <ChoiceSelect
          disabled={readOnly}
          options={choices}
          value={values[name] || null}
          placeholder={t(
            optional ? "projects:req.none" : "projects:req.choose",
          )}
          onChange={(v) => setValue(name, v)}
        />
        {!choices.length && (
          <small>
            {t("projects:req.createFirst", {
              kind: t("projects:req." + target),
            })}
          </small>
        )}
      </label>
    );
  };
  const links = (
    name: "featureIds" | "storyIds" | "pageIds" | "fieldIds",
    target: Collection,
  ) => (
    <Links
      label={t(
        library && target === "features"
          ? "projects:req.requirements"
          : "projects:req." + target,
      )}
      rows={doc[target]}
      value={values[name]}
      readOnly={readOnly}
      onChange={(v) => setValue(name, v)}
    />
  );
  const branchPanel = (
    <fieldset>
      <legend>{t("projects:req." + branches)}</legend>
      <Branches
        rows={isPage ? doc.pages : doc.steps}
        before={
          (isStep
            ? doc.steps.find((r) => r.id === id)?.edges
            : doc.pages.find((r) => r.id === id)?.jumps) ?? []
        }
        edges={values[branches]}
        readOnly={readOnly}
        onChange={(edges) => setValue(branches, edges)}
      />
    </fieldset>
  );
  return (
    <form className="req-editor" onSubmit={handleSubmit(apply)}>
      {library ? (
        <>
          {field("name")}
          <Collapsible>
            <CollapsibleTrigger type="button">
              {t("projects:req.more")}
            </CollapsibleTrigger>
            <CollapsibleContent className="req-line">
              {field("id")}
              {field("version")}
            </CollapsibleContent>
          </Collapsible>
        </>
      ) : (
        <div className="req-line">
          {field("id")}
          {field("name")}
          {field("version")}
        </div>
      )}
      {isRequirement && (
        <>
          {text("description")}
          {text("acceptance")}
          {links("storyIds", "stories")}
          {doc.flows.length > 0 && (
            <Links
              label={t("projects:req.linkFlows")}
              rows={doc.flows}
              value={flowIds}
              readOnly={readOnly}
              onChange={setFlowIds}
            />
          )}
        </>
      )}
      {kind === "features" && !library && (
        <label>
          {t("projects:req.status")}
          <ChoiceSelect
            options={statuses.map((value) => ({
              value,
              label: t("projects:req." + value),
            }))}
            value={values.status ?? null}
            disabled={readOnly}
            onChange={(v) => {
              const status = statuses.find((x) => x === v);
              if (status) setValue("status", status);
            }}
          />
        </label>
      )}
      {kind === "apps" && field("group")}
      {kind === "flows" && links("featureIds", "features")}
      {startFlow && (
        <>
          <label>
            {t("projects:req.firstStep")}
            <Input
              {...register("firstStep")}
              placeholder={t("projects:req.optionalStep")}
            />
          </label>
          <div className="req-line">
            {doc.apps.length > 0 && pick("appId", "apps", true)}
            {!values.appId && (
              <label>
                {t("projects:req.newApp")}
                <Input {...register("newApp")} />
              </label>
            )}
            {values.firstStep.trim() && field("role")}
          </div>
        </>
      )}
      {kind === "stories" && (
        <>
          {library && field("role")}
          <div className="req-strip">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => setPreview(!preview)}
            >
              {t(preview ? "projects:req.markdown" : "projects:req.preview")}
            </Button>
            {!readOnly && !values.description && (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => {
                  setValue("description", t("projects:req.template"));
                  setPreview(false);
                }}
              >
                {t("projects:req.fill")}
              </Button>
            )}
          </div>
          {preview ? (
            <MarkdownDisplay value={values.description} />
          ) : library ? (
            <label>
              {t("projects:req.storyText")}
              <Textarea {...register("description")} readOnly={readOnly} />
            </label>
          ) : (
            text("description")
          )}
          {text("source")}
          {text("acceptance")}
        </>
      )}
      {(isStep || isPage) && (
        <div className="req-line">
          {isStep ? pick("flowId", "flows") : pick("parentId", "pages", true)}
          {isStep && library && !doc.apps.length ? (
            <label>
              {t("projects:req.newApp")}
              <Input {...register("newApp")} />
            </label>
          ) : (
            pick("appId", "apps")
          )}
          {field("role")}
        </div>
      )}
      {isField && (
        <div className="req-line">
          {pick("objectId", "objects")}
          {pick("refObjectId", "objects", true)}
        </div>
      )}
      {(isField || isPage) && (
        <>
          {field("kind")}
          {text("rule")}
          {text("source")}
        </>
      )}
      {isStep && focus.section === "edges" && branchPanel}
      {(isStep || isPage) && (
        <div className="req-associations">
          {isStep && links("storyIds", "stories")}
          {isStep && links("pageIds", "pages")}
          {links("fieldIds", "fields")}
        </div>
      )}
      {(isPage || (isStep && focus.section !== "edges")) && branchPanel}
      {error && (
        <p role="alert" className="text-destructive">
          {error}
        </p>
      )}
      <DialogFooter>
        {row && !readOnly && (
          <Button
            type="button"
            className="mr-auto"
            variant="destructive"
            onClick={() => {
              const refs = references(doc, focus);
              if (refs.length)
                return setError(
                  t("projects:req.referenced", {
                    refs: refs.map((r) => r.id).join(", "),
                  }),
                );
              onApply(
                { ...doc, [kind]: doc[kind].filter((r) => r.id !== id) },
                "",
              );
            }}
          >
            {t(library ? "projects:req.removeRecord" : "projects:req.remove")}
          </Button>
        )}
        <Button type="button" variant="outline" onClick={onCancel}>
          {t(readOnly ? "projects:req.close" : "projects:req.cancel")}
        </Button>
        {!readOnly && (
          <Button type="submit">
            {t(library ? "projects:studio.confirm" : "projects:req.apply")}
          </Button>
        )}
      </DialogFooter>
    </form>
  );
}
