import { RuntimeRouteParams } from "@/features/application-runtime/route-params";
import { useContext, useState } from "react";
import { useTranslation } from "react-i18next";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  Check,
  Eye,
  FileText,
  Plus,
  RefreshCw,
  Save,
  Send,
  Sparkles,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { DepartmentPicker } from "./department-picker";
import { choicesSchema } from "./approver-choices";
import { ApplicationRoute } from "./application-route";
import { useRequirements, StepTitle, stepMeta } from "./step-display";
import { designSchema } from "./design";
import {
  ApplicationFields,
  ReadValues,
  type Values,
} from "./application-fields";
import {
  ActionError,
  Explanation,
  useActions,
  useWorkspaceKey,
  type RuntimeProps,
} from "./runtime-actions";

const template = z.object({
  id: z.number(),
  templateCode: z.string(),
  title: z.string(),
  version: z.number(),
  fields: designSchema.shape.fields,
  conditional: z.boolean().optional(),
  hasApproverChoices: z.boolean().optional(),
  needsAccountLink: z.boolean().optional(),
  defaultDepartmentId: z.number().optional(),
  departments: z.array(
    z.object({
      id: z.number(),
      label: z.string(),
      code: z.string().optional(),
      parentId: z.number().optional(),
      vacations: z
        .array(z.object({ key: z.string(), label: z.string() }))
        .optional(),
    }),
  ),
  drafts: z
    .array(z.object({ draftId: z.string(), revision: z.number() }))
    .optional(),
});
const available = z.object({
  items: z.array(template),
  noAssignments: z.boolean().optional(),
});
type Template = z.infer<typeof template>;
function initialDepartment(current?: Template, saved?: number) {
  if (!current) return;
  const { departments, defaultDepartmentId } = current;
  return (
    departments.find((d) => d.id === saved)?.id ??
    (departments.length === 1
      ? departments[0].id
      : departments.find((d) => d.id === defaultDepartmentId)?.id)
  );
}
const form = z.object({
  values: z.record(z.string(), z.unknown()),
  approverChoices: choicesSchema,
  additionalCcAccountIds: z.array(z.number()),
});
const record = z.object({ draftId: z.string(), revision: z.number() });
const inputDraft = record.extend({
  templateCode: z.string(),
  version: z.number(),
  values: form.shape.values,
  departmentId: z.number().optional(),
  approverChoices: choicesSchema.optional(),
  additionalCcAccountIds: form.shape.additionalCcAccountIds.optional(),
});
const preview = z.object({
  previewId: z.string(),
  draftId: z.string(),
  expectedRevision: z.number(),
  departmentId: z.number(),
  branchName: z.string().optional(),
  requiredKeys: z.array(z.string()).optional(),
  materials: z
    .array(z.object({ label: z.string(), name: z.string() }))
    .optional(),
  nodes: z.array(
    stepMeta.extend({ mode: z.string(), names: z.array(z.string()) }),
  ),
  ccNames: z.array(z.string()),
  total: z.string(),
});
const receipt = z
  .object({
    instanceId: z.string(),
    submissionStatus: z.enum([
      "accepted",
      "failed",
      "unknown",
      "queued",
      "sending",
    ]),
    externalNo: z.string().optional(),
    reasonCode: z.string().optional(),
  })
  .refine((r) => r.submissionStatus !== "accepted" || !!r.externalNo);
const suggestion = z.object({
  templateCode: z.string(),
  version: z.number(),
  values: form.shape.values,
  unresolved: z.array(z.string()).optional(),
});

export function ApprovalApplicationForm(runtime: RuntimeProps) {
  const key = useWorkspaceKey(runtime);
  const { t } = useTranslation("approval");
  const { versionId } = useContext(RuntimeRouteParams);
  const result = available.safeParse(runtime.data);
  if (!result.success)
    return <p role="status">{t(runtime.data == null ? "busy" : "invalid")}</p>;

  const templates = result.data.items;
  if (result.data.noAssignments)
    return <p role="alert">{t("route.noAssignments")}</p>;
  const initial = templates.find((item) => String(item.id) === versionId);
  if (versionId && versionId !== "suggest" && !initial)
    return <p role="alert">{t("templateChanged")}</p>;
  return (
    <Apply
      key={JSON.stringify([key, versionId])}
      runtime={runtime}
      templates={templates}
      initial={initial}
      routed={!!versionId}
    />
  );
}

function Apply({
  runtime,
  templates,
  initial,
  routed,
}: {
  initial?: Template;
  routed: boolean;
  runtime: RuntimeProps;
  templates: Template[];
}) {
  const { t, i18n } = useTranslation("approval");
  const { can, run, request, error, busy, clearError } = useActions(runtime);
  const {
    control,
    setValue,
    reset,
    formState: { isDirty: formChanged },
  } = useForm<z.infer<typeof form>>({
    resolver: zodResolver(form),
    defaultValues: {
      values: {},
      approverChoices: [],
      additionalCcAccountIds: [],
    },
  });
  const values = useWatch({ control, name: "values" }) as Values;
  const choices = useWatch({ control, name: "approverChoices" });
  const additionalCcAccountIds = useWatch({
    control,
    name: "additionalCcAccountIds",
  });
  const [selected, setSelected] = useState(initial?.id);
  const [department, setDepartment] = useState(() =>
    initialDepartment(initial),
  );
  const [draft, setDraft] = useState<
    z.infer<typeof record> & { departmentId?: number }
  >();
  const isDirty =
    formChanged ||
    (draft?.departmentId !== undefined && draft.departmentId !== department);
  const [path, setPath] = useState<z.infer<typeof preview>>();
  const [submitted, setSubmitted] = useState<z.infer<typeof receipt>>();
  const [brief, setBrief] = useState("");
  const [proposal, setProposal] = useState<z.infer<typeof suggestion>>();
  const [fileNames, setFileNames] = useState<Record<number, string>>({});
  const current = templates.find((item) => item.id === selected);
  const assignment = current?.departments.find(
    (item) => item.id === department,
  );
  const finished = !!submitted && submitted.submissionStatus !== "failed";
  const evaluation = useRequirements(
    runtime,
    current,
    assignment?.id,
    values,
    choices,
    additionalCcAccountIds,
    can("evaluate", "approval.draft.evaluate") && !finished,
  );
  const candidate =
    proposal &&
    templates.find(
      (item) =>
        item.templateCode === proposal.templateCode &&
        item.version === proposal.version,
    );
  const saving = can("save", "approval.draft.save");
  const locked = !!busy || runtime.readOnly;
  const evaluatingChoices =
    (current?.hasApproverChoices || choices.length > 0) &&
    (evaluation.pending || !!evaluation.error || evaluation.unavailable);
  const approverChoices = choices.filter(
    (choice) =>
      choice.accountIds.length &&
      evaluation.nodes.some((node) => node.nodeId === choice.nodeId),
  );
  const missingChoices = evaluation.nodes.some(
    (node) =>
      node.mode !== "single" &&
      !approverChoices.some((c) => c.nodeId === node.nodeId),
  );
  const allSkipped =
    !!evaluation.nodes.length &&
    evaluation.nodes.length === evaluation.route?.routeNodes.length &&
    evaluation.nodes.every((node) => node.mode === "single") &&
    !approverChoices.length;
  const invalidRoute =
    allSkipped ||
    evaluation.route?.routeIssue ||
    evaluation.route?.ccIssue ||
    evaluation.route?.routeNodes.some((node) => node.issue);
  function addCopies(ids: number[]) {
    setValue("additionalCcAccountIds", [...additionalCcAccountIds, ...ids], {
      shouldDirty: true,
    });
    setPath(undefined);
    setSubmitted(undefined);
  }
  function selectApprovers(next: z.infer<typeof choicesSchema>) {
    setValue("approverChoices", next, { shouldDirty: true });
    setPath(undefined);
    setSubmitted(undefined);
  }
  function switchTo(
    next?: Template,
    contents: Values = {},
    saved?: z.infer<typeof inputDraft>,
  ) {
    setSelected(next?.id);
    const departmentId = initialDepartment(next, saved?.departmentId);
    setDepartment(departmentId);
    setDraft(saved);
    setPath(undefined);
    setSubmitted(undefined);
    reset({
      values: contents,
      approverChoices:
        departmentId === saved?.departmentId
          ? (saved?.approverChoices ?? [])
          : [],
      additionalCcAccountIds: saved?.additionalCcAccountIds ?? [],
    });
    setProposal(undefined);
    setFileNames({});
    setBrief("");
    clearError();
  }
  function change(next: Values) {
    setValue("values", next, { shouldDirty: true });
    setPath(undefined);
    setProposal(undefined);
    setSubmitted(undefined);
  }
  async function save(signal: AbortSignal) {
    if (!current) throw new Error();
    const result = await request(
      "save",
      {
        templateCode: current.templateCode,
        version: current.version,
        values,
        ...(assignment ? { departmentId: assignment.id } : {}),
        ...(approverChoices.length ? { approverChoices } : {}),
        ...(additionalCcAccountIds.length ? { additionalCcAccountIds } : {}),
        ...(draft
          ? { draftId: draft.draftId, expectedRevision: draft.revision }
          : {}),
      },
      record,
      signal,
      true,
    );
    setDraft({ ...result, departmentId: assignment?.id });
    reset({ values, approverChoices, additionalCcAccountIds });
    setPath(undefined);
    return result;
  }
  function load(draftId: string) {
    void run("get", async (signal) => {
      const d = await request("get", { draftId }, inputDraft, signal);
      if (
        !current ||
        current.version !== d.version ||
        d.templateCode !== current.templateCode
      )
        throw new Error();
      switchTo(current, d.values, d);
    });
  }
  function upload(file: File, fieldKey: string, done: (id: number) => void) {
    if (!current) return;
    void run("upload", async (signal) => {
      const bytes = new Uint8Array(await file.arrayBuffer());
      if (signal.aborted) return;
      let binary = "";
      for (let i = 0; i < bytes.length; i += 8192)
        binary += String.fromCharCode(...bytes.subarray(i, i + 8192));
      const uploaded = await request(
        "upload",
        {
          name: file.name,
          content: btoa(binary),
          templateCode: current.templateCode,
          version: current.version,
          fieldKey,
        },
        z.object({ id: z.number() }),
        signal,
        true,
      );
      if (signal.aborted) return;
      setFileNames((prev) => ({ ...prev, [uploaded.id]: file.name }));
      done(uploaded.id);
    });
  }
  function generate() {
    void run("suggest", async (signal) => {
      const result = await request(
        "suggest",
        {
          sourceText: brief.trim(),
          locale: i18n.language,
          ...(current
            ? { templateCode: current.templateCode, version: current.version }
            : {}),
        },
        suggestion,
        signal,
      );
      if (
        current &&
        (result.templateCode !== current.templateCode ||
          result.version !== current.version)
      )
        throw new Error();
      setProposal(result);
    });
  }
  const panel = "space-y-4 rounded-2xl border bg-card p-5";
  return (
    <div className="mx-auto w-full max-w-[880px] space-y-5 pb-12">
      {!routed && (
        <header className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-xl font-semibold">{t("applyTitle")}</h2>
          <div className="flex flex-wrap gap-2">
            {can("mine", "approval.instance.list") && (
              <Button
                type="button"
                variant="outline"
                disabled={!!busy}
                onClick={() => void runtime.emit("mine")}
              >
                <FileText />
                {t("instancesTitle")}
              </Button>
            )}
            {can("reload", "approval.template.available") && (
              <Button
                type="button"
                variant="outline"
                disabled={!!busy || isDirty || !!path}
                onClick={() => void runtime.emit("reload")}
              >
                <RefreshCw />
                {t("reloadTemplates")}
              </Button>
            )}
          </div>
        </header>
      )}
      {!templates.length && <div className={panel}>{t("noTemplates")}</div>}
      {!finished && !!templates.length && (
        <fieldset className="min-w-0 space-y-5" disabled={locked}>
          {current?.needsAccountLink && (
            <p role="alert" className="text-sm text-destructive">
              {t("accountLinkRequired")}
            </p>
          )}
          {can("suggest", "approval.draft.suggest", true) && (
            <div className={panel}>
              <Label className="grid gap-2">
                {t("applicationBrief")}
                <Textarea
                  placeholder={t("briefExample")}
                  value={brief}
                  onChange={(e) => {
                    setBrief(e.target.value);
                    setProposal(undefined);
                  }}
                />
              </Label>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={!brief.trim()}
                onClick={generate}
              >
                <Sparkles />
                {t("suggestApplication")}
              </Button>
              {proposal && candidate && (
                <div className="space-y-3 rounded-lg border p-4 text-sm">
                  <strong>{candidate.title}</strong>
                  <ReadValues
                    fields={candidate.fields}
                    values={proposal.values}
                  />
                  {!!proposal.unresolved?.length && <p>{t("unresolved")}</p>}
                  <Button
                    type="button"
                    size="sm"
                    onClick={() => {
                      if (!current) switchTo(candidate);
                      const approved = Object.fromEntries(
                        candidate.fields
                          .filter(
                            (f) =>
                              f.type !== "file" &&
                              f.type !== "image" &&
                              Object.hasOwn(proposal.values, f.key),
                          )
                          .map((f) => [f.key, proposal.values[f.key]]),
                      );
                      change({ ...approved, ...values });
                    }}
                  >
                    <Check />
                    {t("fillMissing")}
                  </Button>
                </div>
              )}
              {proposal && !candidate && (
                <p role="alert">{t("templateChanged")}</p>
              )}
            </div>
          )}
          <div className={panel}>
            <div className="grid gap-4 sm:grid-cols-2">
              {routed && current ? (
                <div className="space-y-2">
                  <p className="text-sm font-medium">{t("template")}</p>
                  <h2 className="break-words font-semibold">{current.title}</h2>
                </div>
              ) : (
                <div className="space-y-2">
                  <p className="text-sm font-medium">{t("template")}</p>
                  <ChoiceSelect
                    aria-label={t("template")}
                    placeholder={t("selectTemplate")}
                    disabled={isDirty || locked}
                    value={selected ? String(selected) : null}
                    options={templates.map((item) => ({
                      value: String(item.id),
                      label: item.title,
                    }))}
                    onChange={(id) =>
                      switchTo(templates.find((item) => item.id === Number(id)))
                    }
                  />
                </div>
              )}
              {current && (
                <div className="space-y-2">
                  <p className="text-sm font-medium">{t("department")}</p>
                  {current.departments.length === 1 && assignment ? (
                    <output
                      aria-label={t("department")}
                      className="block font-medium wrap-anywhere"
                    >
                      {assignment.label}
                    </output>
                  ) : (
                    <DepartmentPicker
                      label={t("department")}
                      id={department ?? 0}
                      items={current.departments}
                      disabled={locked}
                      onChange={(id) => {
                        if (department && id !== department) {
                          const previous = current.departments.find(
                            (d) => d.id === department,
                          )?.vacations;
                          const next = current.departments.find(
                            (d) => d.id === id,
                          )?.vacations;
                          if (
                            JSON.stringify(previous) !== JSON.stringify(next)
                          ) {
                            const answers = { ...values };
                            for (const f of current.fields) {
                              const v = answers[f.key];
                              if (
                                f.type === "vacation" &&
                                v &&
                                typeof v === "object" &&
                                "leaveKey" in v
                              ) {
                                const period = { ...v };
                                Reflect.deleteProperty(period, "leaveKey");
                                answers[f.key] = period;
                              }
                            }
                            change(answers);
                          }
                        }
                        if (id !== department && choices.length)
                          selectApprovers([]);
                        setDepartment(id || undefined);
                        setPath(undefined);
                      }}
                    />
                  )}
                  {draft?.departmentId &&
                    !current.departments.some(
                      (d) => d.id === draft.departmentId,
                    ) && (
                      <p role="alert" className="text-sm text-destructive">
                        {t("route.staleDepartment")}
                      </p>
                    )}
                </div>
              )}
            </div>
            {current &&
              !!current.drafts?.length &&
              can("get", "approval.draft.get") && (
                <ChoiceSelect
                  aria-label={t("applicationDraft")}
                  disabled={isDirty || locked}
                  placeholder={t("applicationDraft")}
                  value={draft?.draftId ?? null}
                  options={current.drafts.map((d) => ({
                    value: d.draftId,
                    label: t("draftNumber", {
                      id: d.draftId,
                      revision: d.revision,
                    }),
                  }))}
                  onChange={load}
                />
              )}
            {current && (
              <>
                {!routed && (
                  <h3 className="border-t pt-4 text-base font-semibold">
                    {current.title}
                  </h3>
                )}
                <ApplicationFields
                  fields={current.fields.map((f) =>
                    f.type === "vacation"
                      ? {
                          ...f,
                          options:
                            current.departments.find((d) => d.id === department)
                              ?.vacations ?? [],
                        }
                      : evaluation.keys.includes(f.key)
                        ? {
                            ...f,
                            required: true,
                            requiredHint:
                              f.requiredHint || t("rule.requiredNow"),
                          }
                        : f,
                  )}
                  values={values}
                  change={change}
                  names={fileNames}
                  upload={
                    saving &&
                    can("upload", "file.upload") &&
                    can("upload", "approval.attachment.upload")
                      ? upload
                      : undefined
                  }
                />
                <ApplicationRoute
                  department={assignment?.label}
                  evaluation={evaluation}
                  requiresChoices={current.hasApproverChoices}
                  allSkipped={allSkipped}
                  choices={choices}
                  onChoose={selectApprovers}
                  onAdd={addCopies}
                  disabled={locked || !saving}
                />
                <div className="flex flex-wrap items-center justify-end gap-3 border-t pt-4">
                  {isDirty ? (
                    <span className="me-auto text-xs text-muted-foreground">
                      {t("saveToSwitch")}
                    </span>
                  ) : (
                    draft && (
                      <span className="me-auto text-xs text-muted-foreground">
                        {t("saved", { revision: draft.revision })}
                      </span>
                    )
                  )}
                  <Button
                    type="button"
                    variant="outline"
                    disabled={
                      !saving ||
                      (!!evaluatingChoices && choices.length > 0) ||
                      (!assignment &&
                        (!!draft?.departmentId ||
                          additionalCcAccountIds.length > 0))
                    }
                    onClick={() =>
                      void run("save", async (signal) => {
                        await save(signal);
                        if (runtime.events?.includes("reload"))
                          await runtime.emit("reload");
                      })
                    }
                  >
                    <Save />
                    {t("save")}
                  </Button>
                  <Button
                    type="button"
                    disabled={
                      !assignment ||
                      !saving ||
                      evaluation.pending ||
                      !!invalidRoute ||
                      evaluatingChoices ||
                      missingChoices ||
                      !can("preview", "approval.instance.preview")
                    }
                    onClick={() =>
                      void run("preview", async (signal) => {
                        setPath(undefined);
                        const d =
                          draft &&
                          !isDirty &&
                          draft.departmentId === department &&
                          approverChoices.length === choices.length
                            ? draft
                            : await save(signal);
                        setPath(
                          await request(
                            "preview",
                            {
                              draftId: d.draftId,
                              expectedRevision: d.revision,
                              departmentId: department,
                            },
                            preview,
                            signal,
                            true,
                          ),
                        );
                      })
                    }
                  >
                    <Eye />
                    {t("preview")}
                  </Button>
                </div>
              </>
            )}
          </div>
          {path && (
            <div className={panel}>
              <div className="flex flex-wrap justify-between gap-2">
                <h3 className="font-semibold">
                  {path.branchName || t("paths")}
                </h3>
                {path.total && (
                  <strong>{t("total", { total: path.total })}</strong>
                )}
              </div>
              <ol className="space-y-3">
                {path.nodes.map((n, i) => (
                  <li
                    key={i}
                    className="flex flex-wrap items-center gap-3 rounded-lg bg-muted/40 p-3 text-sm"
                  >
                    <StepTitle step={n} index={i} />
                    <strong>{n.names.join(", ")}</strong>
                    <span className="ms-auto">{t(`modes.${n.mode}`)}</span>
                  </li>
                ))}
              </ol>
              {!!path.ccNames.length && (
                <p>{t("ccNames", { names: path.ccNames.join(", ") })}</p>
              )}
              {!!path.materials?.length && (
                <section className="space-y-2 border-t pt-3">
                  <h4 className="text-sm font-medium">{t("rule.materials")}</h4>
                  <ul className="space-y-1 text-sm">
                    {path.materials.map((file, i) => (
                      <li className="flex flex-wrap gap-2" key={i}>
                        <span className="text-muted-foreground">
                          {file.label}
                        </span>
                        <span className="min-w-0 break-all">{file.name}</span>
                      </li>
                    ))}
                  </ul>
                </section>
              )}
              <Explanation
                key={path.previewId}
                runtime={runtime}
                event="explain"
                permission="approval.instance.explain"
                payload={{ draftId: path.draftId, previewId: path.previewId }}
              />
              <div className="flex justify-end">
                <Button
                  type="button"
                  disabled={!can("submit", "approval.instance.submit")}
                  onClick={() =>
                    void run("submit", async (signal) => {
                      const result = await request(
                        "submit",
                        {
                          draftId: path.draftId,
                          expectedRevision: path.expectedRevision,
                          previewId: path.previewId,
                        },
                        receipt,
                        signal,
                        true,
                      );
                      setSubmitted(result);
                      setPath(undefined);
                    })
                  }
                >
                  <Send />
                  {t("submit")}
                </Button>
              </div>
            </div>
          )}
        </fieldset>
      )}
      {submitted && (
        <div className={panel} role="status">
          <h3 className="flex items-center gap-2 font-semibold">
            {submitted.submissionStatus === "accepted" && <Check />}
            {t(`submission.${submitted.submissionStatus}`)}
          </h3>
          {submitted.externalNo && (
            <p>{t("serial", { serial: submitted.externalNo })}</p>
          )}
          {submitted.reasonCode && <p>{t(`reason.${submitted.reasonCode}`)}</p>}
          {submitted.submissionStatus === "accepted" && (
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                if (routed) {
                  void runtime.emit("another");
                  return;
                }
                switchTo();
                void runtime.emit("reload");
              }}
            >
              <Plus />
              {t("another")}
            </Button>
          )}
        </div>
      )}
      {!!busy && <p role="status">{t("busy")}</p>}
      <ActionError error={error} />
    </div>
  );
}
