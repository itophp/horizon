import { RuntimeRouteParams } from "@/features/application-runtime/route-params";
import { useContext, useState, useRef, useEffect, useEffectEvent } from "react";
import { useTranslation } from "react-i18next";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  Check,
  FileText,
  Plus,
  RefreshCw,
  Save,
  Send,
  Sparkles,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Label } from "./form-controls";
import { Textarea } from "@/components/ui/textarea";
import { ChoiceSelect } from "../ui/choice-select";
import { DepartmentPicker } from "@/features/approval/department-picker";
import { choicesSchema } from "@/features/approval/approver-choices";
import { ApplicationRoute } from "@/features/approval/application-route";
import { useRequirements } from "@/features/approval/step-display";
import {
  ApplicationFields,
  ReadValues,
  type Values,
} from "@/features/approval/application-fields";
import {
  useActions,
  useWorkspaceKey,
  type RuntimeProps,
} from "@/features/approval/runtime-actions";
import { Spinner } from "@/components/ui/spinner";
import { ApiError } from "@/api/client/request";
import {
  available,
  type Template,
  initialDepartment,
  form,
  record,
  inputDraft,
  checkedRoute,
  receipt,
  suggestion,
  missingValue,
} from "./application-model";
import { useApplicationFeedback } from "./application-feedback";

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
  const { can, canAI, run, request, error, busy, clearError } =
    useActions(runtime);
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
  const retry = useRef<z.infer<typeof checkedRoute> | undefined>(undefined);
  const [waiting, setWaiting] = useState<"submit" | "save">();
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
    can("evaluate") && !finished,
  );
  const candidate =
    proposal &&
    templates.find(
      (item) =>
        item.templateCode === proposal.templateCode &&
        item.version === proposal.version,
    );
  const saving = can("save");
  const locked = !!busy || !!waiting || runtime.readOnly;
  const evaluatingChoices =
    (current?.hasApproverChoices || choices.length > 0) &&
    (evaluation.pending || !!evaluation.error || evaluation.unavailable);
  const approverChoices = choices.filter(
    (choice) =>
      choice.accountIds.length &&
      evaluation.nodes.some((node) => node.nodeId === choice.nodeId),
  );
  const missingChoice = evaluation.nodes.find(
    (node) =>
      node.mode !== "single" &&
      !approverChoices.some((c) => c.nodeId === node.nodeId),
  );
  const allSkipped =
    !!evaluation.nodes.length &&
    evaluation.nodes.length === evaluation.route?.routeNodes.length &&
    evaluation.nodes.every((node) => node.mode === "single") &&
    !approverChoices.length;
  const fields =
    current?.fields.map((field) => {
      const input =
        field.type === "vacation"
          ? { ...field, options: assignment?.vacations ?? [] }
          : field;
      return evaluation.keys.includes(field.key)
        ? {
            ...input,
            required: true,
            requiredHint: field.requiredHint || t("rule.requiredNow"),
          }
        : input;
    }) ?? [];
  const { container, toast, ...feedback } = useApplicationFeedback(
    fields,
    error,
  );
  const canSubmit = saving && can("preview") && can("submit");
  const action = waiting ?? busy;

  function invalidate() {
    retry.current = undefined;
    setSubmitted(undefined);
    clearError();
    feedback.dismiss();
  }
  function addCopies(ids: number[]) {
    setValue("additionalCcAccountIds", [...additionalCcAccountIds, ...ids], {
      shouldDirty: true,
    });
    invalidate();
  }
  function selectApprovers(next: z.infer<typeof choicesSchema>) {
    setValue("approverChoices", next, { shouldDirty: true });
    invalidate();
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
    invalidate();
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
  }
  function change(next: Values) {
    setValue("values", next, { shouldDirty: true });
    invalidate();
    setProposal(undefined);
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
    retry.current = undefined;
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
  function perform(intent: "submit" | "save") {
    if (!current || busy || !saving || (intent === "submit" && !canSubmit))
      return;
    clearError();
    feedback.dismiss();

    if (
      !assignment &&
      (intent === "submit" ||
        draft?.departmentId ||
        additionalCcAccountIds.length)
    ) {
      return feedback.departmentRequired();
    }
    if (intent === "submit") {
      if (current.needsAccountLink)
        return feedback.notify(t("accountLinkRequired"));
      // Only published requirements are current while the rules recalculate.
      const missing = missingValue(
        evaluation.pending ? current.fields : fields,
        values,
      );
      if (missing) return feedback.required(missing);
    }
    if (evaluation.pending && (intent === "submit" || choices.length)) {
      setWaiting(intent);
      return;
    }
    if (evaluation.error && (intent === "submit" || choices.length))
      return feedback.report(evaluation.error);
    if (evaluatingChoices && (intent === "submit" || choices.length))
      return feedback.notify(t("choiceUnavailable"));

    if (intent === "save") {
      void run("save", async (signal) => {
        await save(signal);
        feedback.notify(t("mobile:draftSaved"), "success");
        if (runtime.events?.includes("reload")) await runtime.emit("reload");
      });
      return;
    }
    if (
      !assignment ||
      !feedback.checkRoute(evaluation, missingChoice, allSkipped)
    )
      return;
    void run("submit", async (signal) => {
      const saved =
        draft &&
        !isDirty &&
        draft.departmentId === assignment.id &&
        approverChoices.length === choices.length
          ? draft
          : await save(signal);
      // The submit contract is bound to a server-checked draft revision.
      // Keep that exact payload for a manual retry after a transport failure.
      const checked =
        retry.current ??
        (await request(
          "preview",
          {
            draftId: saved.draftId,
            expectedRevision: saved.revision,
            departmentId: assignment.id,
          },
          checkedRoute,
          signal,
          true,
        ));
      retry.current = checked;
      try {
        const result = await request(
          "submit",
          {
            draftId: checked.draftId,
            expectedRevision: checked.expectedRevision,
            previewId: checked.previewId,
          },
          receipt,
          signal,
          true,
        );
        retry.current = undefined;
        setSubmitted(result);
        if (result.submissionStatus === "failed") {
          feedback.notify(
            result.reasonCode
              ? t("reason." + result.reasonCode)
              : t("submission.failed"),
          );
        }
      } catch (problem) {
        if (problem instanceof ApiError && problem.code === "conflict")
          retry.current = undefined;
        throw problem;
      }
    });
  }

  // The last keystroke may still be within useRequirements' debounce.
  // Only resume the explicit tap, using the newly evaluated choices and keys.
  const resume = useEffectEvent((intent: "save" | "submit") => {
    setWaiting(undefined);
    perform(intent);
  });
  useEffect(() => {
    if (!waiting || evaluation.pending) return;
    const frame = requestAnimationFrame(() => resume(waiting));
    return () => cancelAnimationFrame(frame);
  }, [waiting, evaluation.pending]);

  const panel = "space-y-4 rounded-2xl border bg-card p-5";
  return (
    <div className="mobile-application">
      {toast}
      {!routed && (
        <header className="flex flex-wrap items-center justify-between gap-2">
          <h2 className="text-xl font-semibold">{t("applyTitle")}</h2>
          <div className="flex flex-wrap gap-2">
            {can("mine") && (
              <Button
                type="button"
                variant="outline"
                disabled={locked}
                onClick={() => void runtime.emit("mine")}
              >
                <FileText />
                {t("instancesTitle")}
              </Button>
            )}
            {can("reload") && (
              <Button
                type="button"
                variant="outline"
                disabled={locked || isDirty}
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
        <fieldset ref={container} className="min-w-0" disabled={locked}>
          {current?.needsAccountLink && (
            <p role="alert" className="text-sm text-destructive">
              {t("accountLinkRequired")}
            </p>
          )}
          {canAI("suggest") && (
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
                <div className="mobile-department space-y-2">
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
                        invalidate();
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
            {current && !!current.drafts?.length && can("get") && (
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
                <div className="mobile-answer-fields">
                  <ApplicationFields
                    fields={fields}
                    values={values}
                    computedValues={evaluation.computedValues}
                    change={change}
                    names={fileNames}
                    upload={saving && can("upload") ? upload : undefined}
                  />
                </div>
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
                <div className="mobile-submit-bar">
                  <Button
                    type="button"
                    variant="outline"
                    disabled={locked || !saving}
                    onClick={() => perform("save")}
                    aria-busy={action === "save"}
                  >
                    {action === "save" ? <Spinner aria-hidden /> : <Save />}
                    {t("save")}
                  </Button>
                  <Button
                    type="button"
                    disabled={locked || !canSubmit}
                    onClick={() => perform("submit")}
                    aria-busy={action === "submit"}
                  >
                    {action === "submit" ? <Spinner aria-hidden /> : <Send />}
                    {t(
                      action === "submit"
                        ? "mobile:submitting"
                        : "mobile:submitAction",
                    )}
                  </Button>
                </div>
              </>
            )}
          </div>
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
    </div>
  );
}
