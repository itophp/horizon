import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useSearchParams } from "react-router";
import { CheckCircle, PencilLine, Plus } from "lucide-react";
import { z } from "zod";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ErrorBanner, Loading } from "@/features/identity/shared";
import { ack } from "./contract";
import { LifecycleDialog } from "./lifecycle-dialog";
import { IndicatorForm, TemplateForm } from "./performance-forms";
import { type RuntimeProps, useHR, useScopeKey } from "./runtime";

const status = z.enum(["active", "draft", "superseded", "historical"]);
const detail = ack.extend({
  name: z.string(),
  scope: z.string(),
  status,
  latestRevision: z.number(),
  versions: z.array(z.object({ revision: z.number(), status })),
});
const indicator = detail.extend({
  kind: z.literal("indicator"),
  ownerId: z.number(),
  source: z.string(),
  window: z.string(),
  unit: z.string(),
  direction: z.enum(["higher", "lower", "milestone"]),
  target: z.string(),
  scoring: z.string(),
  lowerLimit: z.string(),
  upperLimit: z.string(),
  weightBps: z.number(),
  evidence: z.string(),
});
const template = detail.extend({
  kind: z.literal("performanceTemplate"),
  cycle: z.enum(["monthly", "quarterly", "annual"]),
  indicators: z.array(
    z.object({ versionId: z.number(), weightBps: z.number() }),
  ),
});
const source = z.union([
  indicator,
  template,
  z.object({
    kind: z.enum(["indicator", "performanceTemplate"]),
    items: z.array(ack),
  }),
]);
export type Indicator = z.infer<typeof indicator>;
export type Template = z.infer<typeof template>;
type Source = z.infer<typeof source>;
type Draft = {
  event: "create" | "update" | "activate";
  snapshot?: Indicator | Template;
};

export function PerformanceEditor(runtime: RuntimeProps) {
  const identity = useScopeKey();
  const { t } = useTranslation("hr");
  if (!runtime.data) return <Loading />;
  const result = source.safeParse(runtime.data);
  if (!result.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  const data = result.data;
  return (
    <PerformanceActions
      key={identity + data.kind + ("id" in data ? data.id : "")}
      runtime={runtime}
      data={data}
    />
  );
}

function PerformanceActions({
  runtime,
  data,
}: {
  runtime: RuntimeProps;
  data: Source;
}) {
  const api = useHR(runtime);
  const { t } = useTranslation("hr");
  const [params, setParams] = useSearchParams();
  const [draft, setDraft] = useState<Draft>();
  const record = "id" in data ? data : undefined;
  const event = record ? "update" : "create";
  const latest = !record || record.revision === record.latestRevision;
  const permission = (action: string) => "hr." + data.kind + "." + action;
  const canWrite =
    api.can(event, permission(event)) &&
    (data.kind === "indicator"
      ? api.directory("accounts").allowed &&
        api.permissions.includes("identity.accounts.read")
      : api.directory("indicator").allowed);
  const canActivate =
    record?.kind === "performanceTemplate" &&
    api.can("activate", permission("activate"));
  const activate = latest && canActivate && record.status === "draft";
  const balanced =
    record?.kind === "performanceTemplate" &&
    record.indicators.reduce((total, row) => total + row.weightBps, 0) ===
      10000;
  function close() {
    api.clear();
    setDraft(undefined);
  }
  function open(action: Draft["event"]) {
    api.clear();
    setDraft({ event: action, snapshot: record });
  }
  const label = (action: string) =>
    t("performance.permissions." + data.kind + "." + action);
  const snapshot = draft?.snapshot;
  function save(definition?: Record<string, unknown>) {
    if (!draft) return;
    const target = snapshot
      ? { id: snapshot.id, revision: snapshot.revision }
      : {};
    return api.run(draft.event, async (signal) => {
      await api.request(
        draft.event,
        definition ? { ...target, definition } : target,
        ack,
        signal,
        true,
      );
      close();
      await api.emit("reload");
    });
  }
  const dialog = {
    api,
    close,
    save,
    title: label(event),
    stale: !!record && (record.revision !== snapshot?.revision || !latest),
  };
  return (
    <>
      {record && (
        <ChoiceSelect
          aria-label={t("performance.revision")}
          value={String(record.revision)}
          disabled={!!api.busy}
          options={record.versions.map((v) => ({
            value: String(v.revision),
            label: t("performance.version", {
              revision: v.revision,
              state: t("performance.states." + v.status),
            }),
          }))}
          onChange={(revision) => {
            const next = new URLSearchParams(params);
            if (Number(revision) === record.latestRevision)
              next.delete("performanceRevision");
            else next.set("performanceRevision", revision);
            setParams(next);
          }}
        />
      )}
      {latest && canWrite && (
        <Button type="button" disabled={!!api.busy} onClick={() => open(event)}>
          {record ? <PencilLine /> : <Plus />}
          {label(event)}
        </Button>
      )}
      {activate &&
        (balanced ? (
          <Button
            type="button"
            disabled={!!api.busy}
            onClick={() => open("activate")}
          >
            <CheckCircle />
            {label("activate")}
          </Button>
        ) : (
          <p
            role="status"
            className="self-center text-sm text-muted-foreground"
          >
            {t("performance.activationRequired")}
          </p>
        ))}
      {draft?.event === "activate" && canActivate && snapshot ? (
        <LifecycleDialog
          api={api}
          title={label("activate")}
          description={t("performance.activateHint", {
            name: snapshot.name,
            revision: snapshot.revision,
          })}
          action={label("activate")}
          close={close}
          dirty={false}
          stale={dialog.stale}
          submit={(e) => {
            e.preventDefault();
            void save();
          }}
        />
      ) : draft && canWrite ? (
        data.kind === "indicator" ? (
          <IndicatorForm
            {...dialog}
            record={snapshot?.kind === "indicator" ? snapshot : undefined}
          />
        ) : (
          <TemplateForm
            {...dialog}
            record={
              snapshot?.kind === "performanceTemplate" ? snapshot : undefined
            }
          />
        )
      ) : api.error ? (
        <ErrorBanner error={api.error} />
      ) : null}
    </>
  );
}
