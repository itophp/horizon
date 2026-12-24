import { useState } from "react";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { ChevronRight, Download, RefreshCw, ArrowLeft } from "lucide-react";
import { Button } from "@/components/ui/button";
import { ShortDate } from "@/features/identity/shared";
import { downloadContent } from "@/features/governance/shared";
import {
  Explanation,
  ActionError,
  useActions,
  useWorkspaceKey,
  type RuntimeProps,
} from "./runtime-actions";
import { StepTitle, stepMeta } from "./step-display";
import { ReadValues } from "./application-fields";
import { useNodeLabels } from "./references";
import { designSchema } from "./design";

const summary = z.object({
  instanceId: z.string(),
  title: z.string(),
  templateCode: z.string(),
  version: z.number(),
  externalNo: z.string().optional(),
  submittedAt: z.string().optional(),
  submissionStatus: z.string(),
  businessStatus: z.string(),
  syncStatus: z.string(),
});
const list = z.object({ items: z.array(summary) });
const detail = summary.extend({
  branchName: z.string().optional(),
  planned: z
    .array(
      stepMeta.extend({
        accountIds: z.array(z.number()),
        names: z.array(z.string()).optional(),
        mode: z.string(),
      }),
    )
    .optional(),
  fields: designSchema.shape.fields,
  values: z.record(z.string(), z.unknown()),
  syncedAt: z.string().optional(),
  total: z.string().optional(),
  nodes: z.array(
    z.object({
      id: z.string(),
      mode: z.string(),
      participants: z.array(
        z.object({
          accountId: z.number(),
          status: z.string(),
          time: z.string().optional(),
          opinion: z.string().optional(),
        }),
      ),
    }),
  ),
  ccAccountIds: z.array(z.number()),
  comments: z.array(
    z.object({
      id: z.string(),
      authorId: z.number(),
      time: z.string().optional(),
      text: z.string(),
    }),
  ),
  attachments: z.array(
    z.object({
      id: z.string(),
      name: z.string(),
      origin: z.string(),
      sourceRef: z.string(),
      available: z.boolean(),
    }),
  ),
});
const file = z.object({
  name: z.string(),
  mime: z.string(),
  contentBase64: z.string(),
});
const refresh = z.object({ instanceId: z.string(), syncStatus: z.string() });
type Instance = z.infer<typeof detail>;

export function ApprovalInstanceDetail(runtime: RuntimeProps) {
  const key = useWorkspaceKey(runtime);
  const { t } = useTranslation("approval");
  const item = detail.safeParse(runtime.data);
  if (!item.success)
    return <p role="status">{t(runtime.data == null ? "busy" : "invalid")}</p>;
  return (
    <Workspace
      key={JSON.stringify([key, item.data.instanceId])}
      runtime={runtime}
      initial={item.data}
      items={[]}
    />
  );
}

export function ApprovalInstanceList(runtime: RuntimeProps) {
  const key = useWorkspaceKey(runtime);
  const { t } = useTranslation("approval");
  const items = list.safeParse(runtime.data);
  if (!items.success)
    return <p role="status">{t(runtime.data == null ? "busy" : "invalid")}</p>;
  return <Workspace key={key} runtime={runtime} items={items.data.items} />;
}
function Workspace({
  runtime,
  items,
  initial,
}: {
  initial?: Instance;
  runtime: RuntimeProps;
  items: z.infer<typeof summary>[];
}) {
  const { t } = useTranslation("approval");
  const { can, busy, error, run, request, clearError } = useActions(runtime);
  const [opened, setCurrent] = useState<Instance>();
  const current = initial ?? opened;
  async function open(instanceId: string, signal: AbortSignal) {
    const result = await request("get", { instanceId }, detail, signal);
    if (result.instanceId !== instanceId) throw new Error();
    if (!initial) setCurrent(result);
    return result.syncStatus;
  }
  return (
    <section className="mx-auto w-full max-w-[920px] space-y-5 pb-12">
      <header className="flex flex-wrap items-center gap-3">
        {current && !initial && (
          <Button
            variant="outline"
            type="button"
            disabled={!!busy}
            onClick={() => {
              setCurrent(undefined);
              clearError();
            }}
          >
            <ArrowLeft />
            {t("instancesTitle")}
          </Button>
        )}
        <h2 className="grow text-xl font-semibold">
          {current?.title || t("instancesTitle")}
        </h2>
        {current
          ? can("refresh", "approval.instance.refresh") &&
            current.submissionStatus === "accepted" && (
              <Button
                disabled={!!busy}
                variant="outline"
                type="button"
                onClick={() =>
                  void run("refresh", async (signal) => {
                    const instanceId = current.instanceId;
                    await request(
                      "refresh",
                      { instanceId },
                      refresh,
                      signal,
                      true,
                    );
                    // Refresh only queues a read. Poll the local projection
                    // while the worker fetches WeCom, never enqueue a retry.
                    let status = await open(instanceId, signal);
                    for (const delay of [1500, 2000, 3000, 4000]) {
                      if (status !== "pending" || signal.aborted) break;
                      await new Promise((resolve) =>
                        setTimeout(resolve, delay),
                      );
                      if (signal.aborted) return;
                      status = await open(instanceId, signal);
                    }
                    await runtime.emit("reload");
                  })
                }
              >
                <RefreshCw />
                {t("refreshInstance")}
              </Button>
            )
          : can("reload", "approval.instance.list") && (
              <Button
                type="button"
                variant="outline"
                disabled={!!busy}
                onClick={() => void runtime.emit("reload")}
              >
                <RefreshCw />
                {t("reloadList")}
              </Button>
            )}
      </header>
      <ActionError error={error} />
      {!!busy && <p role="status">{t("busy")}</p>}
      {current ? (
        <Detail
          item={current}
          runtime={runtime}
          busy={!!busy}
          download={
            can("attachment", "approval.attachment.get")
              ? (attachmentId) =>
                  void run("attachment", async (signal) => {
                    const result = await request(
                      "attachment",
                      { instanceId: current.instanceId, attachmentId },
                      file,
                      signal,
                    );
                    const bytes = Uint8Array.from(
                      atob(result.contentBase64),
                      (c) => c.charCodeAt(0),
                    );
                    if (!signal.aborted)
                      downloadContent(result.name, bytes, result.mime);
                  })
              : undefined
          }
        />
      ) : (
        <div className="divide-y overflow-hidden rounded-xl border bg-card">
          {!items.length && (
            <p className="p-8 text-center text-muted-foreground">
              {t("noInstances")}
            </p>
          )}
          {items.map((item) => (
            <div
              key={item.instanceId}
              className="flex flex-wrap items-center gap-3 p-4"
            >
              <div className="min-w-40 flex-1 space-y-1">
                <strong>{item.title || item.templateCode}</strong>
                <div className="flex flex-wrap gap-2 text-sm text-muted-foreground">
                  {item.externalNo && <span>{item.externalNo}</span>}
                  {item.submittedAt && <ShortDate value={item.submittedAt} />}
                </div>
              </div>
              <span className="rounded-md bg-muted px-2 py-1 text-sm">
                {item.submissionStatus === "accepted"
                  ? t(`business.${item.businessStatus}`)
                  : t(`submission.${item.submissionStatus}`)}
              </span>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                disabled={!!busy || !can("get", "approval.instance.get")}
                onClick={() =>
                  void run("get", async (signal) => {
                    await open(item.instanceId, signal);
                  })
                }
              >
                {t("detail")}
                <ChevronRight />
              </Button>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
function Detail({
  item,
  runtime,
  download,
  busy,
}: {
  item: Instance;
  runtime: RuntimeProps;
  busy: boolean;
  download?: (id: string) => void;
}) {
  const { t } = useTranslation("approval");
  const people = useNodeLabels(
    "accounts",
    [
      ...item.ccAccountIds,
      ...(item.planned ?? []).flatMap((n) => n.accountIds),
      ...item.nodes.flatMap((n) => n.participants.map((p) => p.accountId)),
      ...item.comments.map((c) => c.authorId),
    ],
    runtime.readOnly,
  );
  const aligned =
    item.planned?.length === item.nodes.length &&
    item.planned.every(
      (p, i) =>
        p.accountIds.length === item.nodes[i].participants.length &&
        p.accountIds.every((id) =>
          item.nodes[i].participants.some((a) => a.accountId === id),
        ),
    );
  const name = (id: number) =>
    people?.find((p) => p.id === id)?.label || t("unknownPerson");
  const panel = "space-y-3 rounded-xl border bg-card p-5";
  return (
    <>
      <section className={panel}>
        <div
          id="approval-status"
          tabIndex={-1}
          className="flex scroll-mt-24 flex-wrap items-center gap-3"
        >
          <strong>
            {item.submissionStatus === "accepted"
              ? t(`business.${item.businessStatus}`)
              : t(`submission.${item.submissionStatus}`)}
          </strong>
          {item.externalNo && (
            <span>{t("serial", { serial: item.externalNo })}</span>
          )}
          <span className="ms-auto text-sm text-muted-foreground">
            {t(`sync.${item.syncStatus}`)}{" "}
            {item.syncedAt && <ShortDate value={item.syncedAt} />}
          </span>
        </div>
        <Explanation
          key={item.instanceId + item.syncedAt}
          runtime={runtime}
          event="summarize"
          permission="approval.instance.summarize"
          payload={{ instanceId: item.instanceId }}
        />
        <ReadValues fields={item.fields} values={item.values} />
        {item.total && (
          <p className="text-end font-semibold">
            {t("total", { total: item.total })}
          </p>
        )}
      </section>
      <section className={panel}>
        {!!item.planned?.length && (
          <div className="space-y-2 border-b pb-4">
            <h3 className="font-semibold">
              {t("rule.planned")} {item.branchName}
            </h3>
            {item.planned.map((n, i) => (
              <div key={i} className="flex flex-wrap gap-2 text-sm">
                <StepTitle step={n} index={i} />
                <span>
                  {n.accountIds
                    .map(
                      (id, j) =>
                        n.names?.[j] ||
                        people?.find((p) => p.id === id)?.label ||
                        t("unknownPerson"),
                    )
                    .join(", ")}
                </span>
                <span className="text-muted-foreground">
                  {t(`modes.${n.mode}`)}
                </span>
              </div>
            ))}
            {!aligned && (
              <p className="text-xs text-muted-foreground">
                {t("rule.unmatched")}
              </p>
            )}
          </div>
        )}
        <h3 className="font-semibold">{t("timeline")}</h3>
        {!item.nodes.length && (
          <p className="text-sm text-muted-foreground">{t("noProgress")}</p>
        )}
        {item.nodes.map((node, i) => (
          <article
            id={"approval-step-" + i}
            tabIndex={-1}
            key={node.id}
            className="scroll-mt-24 space-y-2 border-s-2 ps-4"
          >
            <p className="text-sm font-medium">
              <StepTitle
                step={aligned ? item.planned?.[i] : undefined}
                index={i}
              />{" "}
              {t(`modes.${node.mode}`)}
            </p>
            {node.participants.map((p, j) => (
              <div className="space-y-1 text-sm" key={j}>
                <div className="flex flex-wrap gap-2">
                  <span>{name(p.accountId)}</span>
                  <span className="text-muted-foreground">
                    {t(`business.${p.status}`)}
                  </span>
                  {p.time && <ShortDate value={p.time} />}
                </div>
                {p.opinion && (
                  <p className="whitespace-pre-wrap">{p.opinion}</p>
                )}
              </div>
            ))}
          </article>
        ))}
        {!!item.ccAccountIds.length && (
          <p className="text-sm">
            {t("ccNames", { names: item.ccAccountIds.map(name).join(", ") })}
          </p>
        )}
      </section>
      <section className={panel}>
        <h3 className="font-semibold">{t("comments")}</h3>
        {!item.comments.length && (
          <p className="text-sm text-muted-foreground">{t("noComments")}</p>
        )}
        {item.comments.map((comment, i) => (
          <article
            key={comment.id}
            id={"approval-comment-" + i}
            className="space-y-1 text-sm"
          >
            <div className="flex gap-2 font-medium">
              {name(comment.authorId)}
              {comment.time && <ShortDate value={comment.time} />}
            </div>
            <p className="whitespace-pre-wrap">{comment.text}</p>
          </article>
        ))}
      </section>
      {!!item.attachments.length && (
        <section className={panel}>
          <h3 className="font-semibold">{t("attachments")}</h3>
          {item.attachments.map((a, index) => (
            <div key={a.id} className="flex flex-wrap items-center gap-3">
              <span className="break-all">
                {a.name || t("attachmentNumber", { index: index + 1 })}
              </span>
              <span className="text-xs text-muted-foreground">
                {t(`origin.${a.origin}`)}
                {a.origin === "comment" &&
                  item.comments.map((c, i) =>
                    c.id === a.sourceRef ? (
                      <a
                        key={c.id}
                        className="ms-2 underline underline-offset-2"
                        href={"#approval-comment-" + i}
                      >
                        {name(c.authorId)}
                      </a>
                    ) : null,
                  )}
                {a.origin === "opinion" &&
                  item.nodes.map((n, i) =>
                    a.sourceRef.startsWith(n.id + "/") ? (
                      <a
                        key={n.id}
                        className="ms-2 underline underline-offset-2"
                        href={"#approval-step-" + i}
                      >
                        <StepTitle
                          step={aligned ? item.planned?.[i] : undefined}
                          index={i}
                        />
                      </a>
                    ) : null,
                  )}
                {a.origin === "form" &&
                  item.fields.map((f) =>
                    a.sourceRef.startsWith("values." + f.key + "[") ? (
                      <span className="ms-2" key={f.key}>
                        {f.label}
                      </span>
                    ) : null,
                  )}
              </span>
              {a.available && download ? (
                <Button
                  className="ms-auto"
                  size="sm"
                  variant="outline"
                  type="button"
                  disabled={busy}
                  onClick={() => download(a.id)}
                >
                  <Download />
                  {t("download")}
                </Button>
              ) : (
                <span>{t("noDownload")}</span>
              )}
            </div>
          ))}
        </section>
      )}
    </>
  );
}
