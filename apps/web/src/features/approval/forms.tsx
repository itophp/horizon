import { RuntimeRouteParams } from "@/features/application-runtime/route-params";
import { AlertCircle, Plus, Save, Send } from "lucide-react";
import { Alert } from "@/components/ui/alert";
import { useContext, useState } from "react";
import { useTranslation } from "react-i18next";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  AlertDialog,
  AlertDialogContent,
  AlertDialogTitle,
  AlertDialogFooter,
  AlertDialogCancel,
  AlertDialogAction,
} from "@/components/ui/alert-dialog";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { ErrorBanner } from "@/features/identity/shared";
import { useSession } from "@/features/identity/auth";
import {
  designSchema,
  blankDesign,
  templateIcons,
  publicationIssues,
  type Design,
} from "./design";
import { Fields } from "./fields";
import { Simulation } from "./simulation";
import { Paths } from "./paths";
import { Reference } from "./references";
import { Suggestions } from "./suggestions";
import { useTemplateEvents } from "./use-template-events";
import { Explanation } from "./runtime-actions";
import { TemplateIcon } from "./template-icon";
import { SummaryFields, retainedSummaryFields } from "./summary-fields";

const list = z.object({
  items: z.array(
    z.object({
      id: z.number().optional(),
      title: z.string(),
      templateCode: z.string(),
      canDescribe: z.boolean().optional(),
    }),
  ),
});

function publicationHint(stage: string, code: number, reason?: string) {
  switch (code) {
    case 60020:
      return "channelError.trustedIp";
    case 301055:
    case 301088:
      return "channelError.approvalPermission";
    case 301086:
      return stage === "createTemplate"
        ? "channelError.createParameters"
        : "channelError.controlParameters";
    case 301087:
      return "channelError.templateLimit";
    case 301115:
      return stage === "updateTemplate"
        ? "channelError.customPrintLayout"
        : "channelError.lookup";
    default:
      if (reason === "credentials" || reason === "rate_limited")
        return `reason.${reason}`;
      return "channelError.lookup";
  }
}

export function ApprovalTemplateEditor(props: ComponentRendererProps) {
  const session = useSession();
  const { templateId } = useContext(RuntimeRouteParams);
  const { t } = useTranslation("approval");
  const identity = [
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.authorizationVersion,
    props.readOnly,
    templateId,
  ].join(":");
  const allowed = props.events?.filter(
    (event) =>
      (event === "refresh" ||
        session.permissions.includes(`approval.template.${event}`)) &&
      (!["suggest", "describe"].includes(event) ||
        session.permissions.includes("assistant:use")),
  );
  const editing = templateId && templateId !== "new";
  const code = editing
    ? list
        .safeParse(props.data)
        .data?.items.find((item) => String(item.id) === templateId)
        ?.templateCode
    : undefined;
  if (editing && (!code || !allowed?.includes("get") || props.readOnly))
    return <p role="alert">{t("templateChanged")}</p>;
  return (
    <Editor
      key={identity}
      {...props}
      events={allowed}
      initialCode={code}
      routed={!!templateId}
    />
  );
}

function Editor(
  props: ComponentRendererProps & { initialCode?: string; routed: boolean },
) {
  const { t } = useTranslation("approval");
  const {
    control,
    register,
    reset,
    setValue,
    handleSubmit,
    formState: { isDirty, errors },
  } = useForm<Design>({
    defaultValues: blankDesign(),
    resolver: zodResolver(designSchema),
  });
  const design = useWatch({ control }) as Design;
  const {
    record,
    notice,
    error,
    busy,
    can,
    saveAction,
    open,
    start,
    submit,
    showPublishIssues,
  } = useTemplateEvents(props, reset, props.initialCode);
  const issues = showPublishIssues ? publicationIssues(design) : [];
  const drafts = list.safeParse(props.data);
  const canDescribe = drafts.data?.items.find(
    (item) => item.templateCode === record?.templateCode,
  )?.canDescribe;
  const [destination, setDestination] = useState<string>();
  function switchDraft(code: string) {
    if (isDirty) setDestination(code);
    else if (code) open(code);
    else start();
  }
  const organizationId = design.organizationIds[0] ?? 0;
  const editable = can(saveAction) || can("publish");
  const disabled = !editable || busy;
  const setBranches = (branches: Design["branches"]) =>
    setValue("branches", branches, { shouldDirty: true });
  function apply(next: Design) {
    reset(
      {
        ...next,
        templateCode: record?.templateCode ?? next.templateCode,
        groupName: design.groupName,
        icon: design.icon,
        summaryFields: retainedSummaryFields(design, next.fields),
      },
      { keepDefaultValues: true },
    );
  }
  const { initialCode } = props;
  if (initialCode && !record)
    return error ? (
      <ErrorBanner error={error} onRetry={() => open(initialCode)} />
    ) : (
      <p role="status">{t("busy")}</p>
    );
  return (
    <form
      className="mx-auto w-full max-w-[980px] space-y-5 pb-12"
      onSubmit={handleSubmit((next) => submit(next, false))}
    >
      <div className="flex flex-wrap items-center gap-3 border-b pb-4">
        <h2 className="text-xl font-semibold tracking-tight">
          {record ? design.title || t("untitled") : t("create")}
        </h2>
        {!props.routed &&
          can("get") &&
          drafts.success &&
          drafts.data.items.length > 0 && (
            <ChoiceSelect
              aria-label={t("drafts")}
              placeholder={t("open")}
              disabled={busy}
              value={record?.templateCode ?? null}
              options={drafts.data.items.map((item) => ({
                value: item.templateCode,
                label: `${item.title || t("untitled")} · ${item.templateCode}`,
              }))}
              onChange={switchDraft}
            />
          )}
        {!props.routed && can("create") && record && (
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={() => switchDraft("")}
          >
            <Plus />
            {t("create")}
          </Button>
        )}
        <div className="ms-auto flex flex-wrap items-center gap-2">
          {isDirty && (
            <span className="text-xs text-muted-foreground">{t("dirty")}</span>
          )}
          <Button
            type="submit"
            variant="outline"
            disabled={!can(saveAction) || busy}
          >
            <Save />
            {t("save")}
          </Button>
          <Button
            type="button"
            disabled={!can("publish") || busy || notice?.key === "unknown"}
            onClick={handleSubmit((next) => submit(next, true))}
          >
            <Send />
            {t("publish")}
          </Button>
        </div>
      </div>
      {!can("publish") && editable && (
        <p className="text-xs text-muted-foreground">{t("unavailable")}</p>
      )}
      {(Object.keys(errors).length > 0 ||
        (!drafts.success && props.data != null)) && (
        <p role="alert">{t("invalid")}</p>
      )}
      {busy && <p role="status">{t("busy")}</p>}
      {!!error && <ErrorBanner error={error} />}
      {issues.length > 0 && (
        <Alert className="admin-error" variant="destructive">
          <AlertCircle size={17} />
          <ul>
            {issues.map((issue) => (
              <li key={issue}>{t(`admin:errors.issue.${issue}`)}</li>
            ))}
          </ul>
        </Alert>
      )}
      {notice && (!isDirty || notice.key !== "saved") && (
        <p role="status">
          {t(notice.key, {
            revision: notice.revision,
            version: notice.version,
          })}
        </p>
      )}
      {notice?.targets?.map((target, index) => (
        <div key={index} className="text-sm text-muted-foreground">
          {t("targetStatus", {
            organization: target.organizationId,
            status: t(`publication.${target.status}`),
          })}
          {target.channelError ? (
            <span className="ms-2">
              {t("channelError.detail", {
                stage: t(`channelError.stage.${target.channelError.stage}`),
                code: target.channelError.code,
                hint: t(
                  publicationHint(
                    target.channelError.stage,
                    target.channelError.code,
                    target.status === "failed" ? target.reason : undefined,
                  ),
                ),
              })}
            </span>
          ) : (
            target.reason && (
              <span className="ms-2">{t(`reason.${target.reason}`)}</span>
            )
          )}
        </div>
      ))}
      {notice?.key === "active" &&
        record &&
        notice.version &&
        canDescribe !== false && (
          <Explanation
            key={notice.version}
            runtime={props}
            event="describe"
            permission="approval.template.describe"
            payload={{
              templateCode: record.templateCode,
              version: notice.version,
            }}
          />
        )}
      {editable && can("suggest") && (
        <Suggestions
          key={JSON.stringify(record)}
          design={design}
          emit={props.emit}
          apply={apply}
          disabled={disabled}
        />
      )}
      <fieldset
        disabled={disabled}
        className="grid min-w-0 items-start gap-4 rounded-2xl border bg-card p-5 md:grid-cols-3"
      >
        <Label className="grid content-start gap-2">
          {t("title")}
          <Input {...register("title")} />
        </Label>
        <Label className="grid content-start gap-2">
          {t("code")}
          <Input readOnly={!!record} {...register("templateCode")} />
        </Label>
        <div className="space-y-2">
          <p className="text-sm font-medium">{t("organization")}</p>
          <Reference
            source="organizations"
            label={t("organization")}
            id={organizationId}
            disabled={disabled}
            onChange={(id) => {
              setValue("organizationIds", id ? [id] : [], {
                shouldDirty: true,
              });
              setBranches(
                design.branches.map((b) => ({
                  ...b,
                  when: {
                    organizationId: id,
                    departmentId:
                      !b.when.organizationId || b.when.organizationId === id
                        ? b.when.departmentId
                        : 0,
                  },
                })),
              );
            }}
          />
          {!organizationId && can("publish") && !showPublishIssues && (
            <p className="text-xs text-muted-foreground">
              {t("organizationForPublish")}
            </p>
          )}
        </div>
        <Label className="grid content-start gap-2">
          {t("groupName")}
          <Input placeholder={t("ungrouped")} {...register("groupName")} />
        </Label>
        <div className="space-y-2">
          <p className="text-sm font-medium">{t("templateIcon")}</p>
          <ChoiceSelect
            aria-label={t("templateIcon")}
            className="w-full"
            disabled={disabled}
            value={design.icon ?? "clipboard"}
            options={templateIcons.map((icon) => ({
              value: icon,
              label: (
                <span className="inline-flex items-center gap-2">
                  <TemplateIcon name={icon} />
                  {t(`icons.${icon}`)}
                </span>
              ),
            }))}
            onChange={(value) =>
              setValue("icon", z.enum(templateIcons).parse(value), {
                shouldDirty: true,
              })
            }
          />
        </div>
      </fieldset>
      <fieldset disabled={disabled} className="grid min-w-0 gap-6">
        <section className="min-w-0 space-y-4 rounded-2xl border bg-card p-4 sm:p-5">
          <h3 className="flex items-center gap-2 text-base font-semibold">
            <span className="rounded-md bg-primary/10 px-2 py-1 text-xs tabular-nums text-primary">
              {t("first")}
            </span>
            {t("fieldList")}
            <span className="text-xs font-normal text-muted-foreground">
              {design.fields.length}
            </span>
          </h3>
          <Fields
            disabled={disabled}
            rows={design.fields}
            onChange={(fields) => {
              const retained = retainedSummaryFields(design, fields);
              if (retained && retained.length !== design.summaryFields?.length)
                setValue("summaryFields", retained, { shouldDirty: true });
              setValue("fields", fields, { shouldDirty: true });
            }}
          />
          <SummaryFields
            fields={design.fields}
            selected={design.summaryFields}
            disabled={disabled}
            onChange={(keys) =>
              setValue("summaryFields", keys, { shouldDirty: true })
            }
          />
        </section>
        <section className="min-w-0 space-y-4 rounded-2xl border bg-card p-4 sm:p-5">
          <h3 className="flex items-center gap-2 text-base font-semibold">
            <span className="rounded-md bg-primary/10 px-2 py-1 text-xs tabular-nums text-primary">
              {t("second")}
            </span>
            {t("paths")}
            <span className="text-xs font-normal text-muted-foreground">
              {design.branches.length}
            </span>
          </h3>
          <Paths
            fields={design.fields}
            rows={design.branches}
            disabled={disabled}
            organizationId={organizationId}
            onChange={setBranches}
          />
          {can("simulate") && (
            <Simulation
              key={record?.templateCode}
              runtime={props}
              design={design}
              disabled={disabled}
            />
          )}
        </section>
      </fieldset>
      <AlertDialog
        open={destination !== undefined}
        onOpenChange={(shown) => {
          if (!shown) setDestination(undefined);
        }}
      >
        <AlertDialogContent>
          <AlertDialogTitle>{t("runtime:discard")}</AlertDialogTitle>
          <AlertDialogFooter>
            <AlertDialogCancel type="button">
              {t("common:actions.cancel")}
            </AlertDialogCancel>
            <AlertDialogAction
              type="button"
              onClick={() => {
                if (destination) open(destination);
                else start();
                setDestination(undefined);
              }}
            >
              {t("discard")}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </form>
  );
}
