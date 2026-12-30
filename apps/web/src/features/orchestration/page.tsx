import { MenuActivated } from "@/features/identity/menu-activation";
import { Badge } from "@/components/ui/badge";
import { EmptyDescription } from "@/components/ui/empty";
import { Spinner } from "@/components/ui/spinner";
import { PageHeading } from "@/components/shared/page-heading";
import { Textarea } from "@/components/ui/textarea";
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Play, RefreshCw, Square } from "lucide-react";
import {
  capabilityApprovals,
  capabilityDecide,
  capabilityInvocations,
} from "@/api/generated/baseline";
import type {
  CapabilityApproval,
  CapabilityInvocation,
  CapabilityResult,
} from "@/api/generated/models";
import { ApiError, readIssue } from "@/api/client/request";
import {
  ErrorBanner,
  Loading,
  SuccessNotice,
} from "@/components/shared/feedback";
import { errorText } from "@/lib/error-text";
import { useSession } from "@/features/identity/auth";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { ApprovalCard, RunStatusBadge } from "@/features/ai/shared";
import { invokeCapability } from "@/lib/capabilities";
import { useCapabilityKey } from "@/features/capabilities/shared";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { WorkflowViewer } from "./viewer";
import type { Diagram } from "./graph";
import "./orchestration.css";

type WorkflowSummary = {
  name: string;
  version: string;
  hash: string;
  inputSchema?: unknown;
};

const LIST = "orchestration.workflow.list";
const DIAGRAM = "orchestration.workflow.diagram";
const RUN = "orchestration.workflow.run";
const GET = "orchestration.workflow.get";
const CANCEL = "orchestration.workflow.cancel";

function record(value: unknown): Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};
}
function textOf(value: unknown): string {
  return typeof value === "string" ? value : "";
}
function numberOf(value: unknown): number | undefined {
  return typeof value === "number" && Number.isSafeInteger(value) && value > 0
    ? value
    : undefined;
}
function workflowsOf(result: CapabilityResult | undefined): WorkflowSummary[] {
  const items = record(result?.data).workflows;
  if (!Array.isArray(items)) return [];
  const out: WorkflowSummary[] = [];
  for (const item of items) {
    const entry = record(item);
    const name = textOf(entry.name);
    const version = textOf(entry.version);
    if (!name || !version) continue;
    out.push({
      name,
      version,
      hash: textOf(entry.hash),
      inputSchema: entry.inputSchema,
    });
  }
  return out;
}
function diagramOf(result: CapabilityResult | undefined): Diagram | undefined {
  const data = record(result?.data);
  if (!Array.isArray(data.nodes) || !Array.isArray(data.edges))
    return undefined;
  return data as unknown as Diagram;
}
const active = (status: string) =>
  status === "running" || status === "awaiting_approval";

// A sample body is only a hint: the gateway still validates the real input
// against the capability schema, so a wrong guess fails closed.
function sampleInput(diagram: Diagram) {
  const properties = diagram.input?.properties ?? {};
  const out: Record<string, unknown> = {};
  for (const [key, raw] of Object.entries(properties)) {
    switch (textOf(record(raw).type)) {
      case "integer":
      case "number":
        out[key] = 0;
        break;
      case "boolean":
        out[key] = false;
        break;
      case "object":
        out[key] = {};
        break;
      case "array":
        out[key] = [];
        break;
      default:
        out[key] = "";
    }
  }
  return JSON.stringify(out, null, 2);
}

export function OrchestrationPage() {
  const { t } = useTranslation("orchestration");
  const session = useSession();
  const client = useQueryClient();
  const scope = useCapabilityKey();
  const [picked, setPicked] = useState("");
  const [search, setSearch] = useState("");
  const canRead = session.permissions.includes(LIST);

  const list = useQuery({
    queryKey: [...scope, "workflows"],
    queryFn: () => invokeCapability(LIST, {}),
    enabled: canRead,
    retry: false,
  });
  const workflows = workflowsOf(list.data);
  const searchTerm = search.toLowerCase();
  const visibleWorkflows = workflows.filter((item) =>
    `${item.name}@${item.version}`.toLowerCase().includes(searchTerm),
  );
  const selected: WorkflowSummary | undefined =
    workflows.find((item) => `${item.name}@${item.version}` === picked) ??
    workflows[0];

  const diagram = useQuery({
    queryKey: [...scope, "diagram", selected?.name, selected?.version],
    queryFn: () =>
      invokeCapability(DIAGRAM, {
        flow: selected?.name,
        version: selected?.version,
      }),
    enabled: canRead && !!selected,
    retry: false,
  });
  const graph = diagramOf(diagram.data);

  if (!canRead) return <ErrorBanner error={new ApiError("forbidden", 403)} />;
  if (list.isPending) return <Loading />;
  if (list.error)
    return (
      <ErrorBanner error={list.error} onRetry={() => void list.refetch()} />
    );

  return (
    <>
      <MenuActivated />
      <PageHeading title={t("title")}>
        <Badge variant="outline" className="ai-badge">
          {t("summary.workflows", { total: workflows.length })}
        </Badge>
      </PageHeading>

      <div className="orchestration-layout">
        <Card render={<section />} variant="flush">
          <header className="ai-chat-heading">
            <div>
              <strong>{t("list.title")}</strong>
              <small>{t("list.hint")}</small>
            </div>
            <Button
              variant="ghost"
              type="button"
              className="ai-button is-ghost"
              onClick={() => {
                void list.refetch();
                void client.invalidateQueries({ queryKey: scope });
              }}
              aria-label={t("list.refresh")}
            >
              <RefreshCw size={14} aria-hidden="true" />
            </Button>
          </header>
          <CardContent className="orchestration-card-content">
            <Input
              className="orchestration-search"
              aria-label={t("list.search")}
              placeholder={t("list.search")}
              value={search}
              onChange={(event) => setSearch(event.target.value)}
            />
            {visibleWorkflows.length === 0 ? (
              <EmptyDescription className="orchestration-empty">
                {t(workflows.length ? "list.noMatches" : "list.empty")}
              </EmptyDescription>
            ) : (
              <ul className="orchestration-items">
                {visibleWorkflows.map((item) => {
                  const key = `${item.name}@${item.version}`;
                  return (
                    <li key={key}>
                      <Button
                        variant="ghost"
                        type="button"
                        aria-pressed={selected === item}
                        className={selected === item ? "is-active" : ""}
                        onClick={() => setPicked(key)}
                      >
                        <strong>{item.name}</strong>
                        <small>
                          {t("list.meta", {
                            version: item.version,
                            hash: item.hash.slice(0, 8),
                          })}
                        </small>
                      </Button>
                    </li>
                  );
                })}
              </ul>
            )}
          </CardContent>
        </Card>

        {graph && selected ? (
          <WorkflowDetail
            key={`${selected.name}@${selected.version}`}
            diagram={graph}
            flow={selected.name}
            version={selected.version}
          />
        ) : (
          <Card render={<section />} variant="flush">
            <CardContent className="orchestration-card-content">
              {diagram.error ? (
                <ErrorBanner error={diagram.error} />
              ) : (
                <EmptyDescription className="orchestration-empty">
                  {diagram.isPending ? t("detail.loading") : t("detail.empty")}
                </EmptyDescription>
              )}
            </CardContent>
          </Card>
        )}
      </div>
    </>
  );
}

// Remounting on the workflow key resets the run form without an effect, so the
// sample body can never leak from one definition into another.
function WorkflowDetail({
  diagram,
  flow,
  version,
}: {
  diagram: Diagram;
  flow: string;
  version: string;
}) {
  const { t, i18n } = useTranslation(["orchestration", "ai", "capability"]);
  const session = useSession();
  const pageActive = useWorkspaceActive();
  const client = useQueryClient();
  const scope = useCapabilityKey();
  const [input, setInput] = useState(() => sampleInput(diagram));
  const [inputError, setInputError] = useState("");
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<unknown>(null);
  const [runId, setRunId] = useState<number>();
  const [traceId, setTraceId] = useState("");

  const canRun = session.permissions.includes(RUN);
  const canCancel = session.permissions.includes(CANCEL);

  const run = useQuery({
    queryKey: [...scope, "run", runId],
    queryFn: () => invokeCapability(GET, { runId }),
    enabled: pageActive && runId !== undefined,
    retry: false,
    refetchInterval: (query) =>
      active(textOf(record(query.state.data?.data).status)) ? 2000 : false,
  });
  const status = runId
    ? textOf(record(run.data?.data).status) || "running"
    : "";
  const running = active(status);
  const result = record(run.data?.data);
  const errorCode = textOf(result.errorCode);
  const issue = readIssue(result.issue);

  const invocations = useQuery({
    queryKey: [...scope, "trace", traceId],
    queryFn: () => capabilityInvocations({ limit: 100 }),
    enabled: pageActive && !!traceId,
    refetchInterval: running ? 2000 : false,
    retry: false,
  });
  const trace: CapabilityInvocation[] = useMemo(
    () =>
      invocations.data?.status === 200
        ? invocations.data.data.filter((item) => item.correlationId === traceId)
        : [],
    [invocations.data, traceId],
  );

  const approvals = useQuery({
    queryKey: [...scope, "approvals", traceId],
    queryFn: () => capabilityApprovals(),
    enabled: pageActive && !!traceId && running,
    refetchInterval: running ? 2000 : false,
    retry: false,
  });
  const invocationIds = new Set(trace.map((item) => item.invocationId));
  const cards: CapabilityApproval[] =
    approvals.data?.status === 200
      ? approvals.data.data.filter(
          (card) =>
            card.status === "pending" &&
            !card.secureFields?.length &&
            invocationIds.has(card.invocationId),
        )
      : [];

  const refresh = () => client.invalidateQueries({ queryKey: scope });

  const start = useMutation({
    mutationFn: async (body: Record<string, unknown>) =>
      invokeCapability(
        RUN,
        { flow, version, input: body },
        crypto.randomUUID(),
      ),
    onSuccess: async (result) => {
      const id = numberOf(record(result.data).runId);
      setTraceId(result.traceId);
      setRunId(id);
      setNotice(t("notice.started", { id: id ?? "?" }));
      setError(null);
      await refresh();
    },
    onError: setError,
    retry: false,
  });

  const cancel = useMutation({
    mutationFn: () =>
      invokeCapability(CANCEL, { runId }, `orchestration:cancel:${runId}`),
    onSuccess: async (result) => {
      setNotice(
        result.status === "awaiting_approval"
          ? t("notice.cancelPending")
          : t("notice.cancelled", { id: runId ?? "?" }),
      );
      await refresh();
    },
    onError: setError,
    retry: false,
  });

  const decide = useMutation({
    mutationFn: async ({ id, approve }: { id: number; approve: boolean }) => {
      const result = await capabilityDecide(id, { approve });
      if (result.status !== 200)
        throw new ApiError("unavailable", result.status);
      if (
        result.data.status !== "succeeded" &&
        result.data.status !== "cancelled"
      )
        throw ApiError.fromResult(result.data, result.headers);
      return result.data;
    },
    onSuccess: refresh,
    onError: setError,
    retry: false,
  });

  function submit() {
    let body: unknown;
    try {
      body = JSON.parse(input);
    } catch {
      setInputError(t("run.invalidJson"));
      return;
    }
    if (typeof body !== "object" || body === null || Array.isArray(body)) {
      setInputError(t("run.objectOnly"));
      return;
    }
    setInputError("");
    setNotice(null);
    start.mutate(body as Record<string, unknown>);
  }

  return (
    <div className="orchestration-detail">
      <Card render={<section />} variant="flush">
        <header className="ai-chat-heading">
          <div>
            <strong>{flow}</strong>
            <small>
              {t("detail.hash", { hash: diagram.hash.slice(0, 16) })}
            </small>
          </div>
          <Badge variant="outline" className="ai-badge">
            {t("detail.nodes", { total: diagram.nodes.length })}
          </Badge>
          {status && <RunStatusBadge status={status} />}
        </header>
        <CardContent className="orchestration-card-content">
          <WorkflowViewer key={diagram.hash} diagram={diagram} />
          <EmptyDescription className="orchestration-empty">
            {t("editor.runtimeHint")}
          </EmptyDescription>
          <Collapsible className="orchestration-step-table">
            <CollapsibleTrigger className="cursor-pointer text-left focus-visible:outline-2 focus-visible:outline-ring">
              {t("viewer.stepTable")}
            </CollapsibleTrigger>
            <CollapsibleContent keepMounted>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("columns.id")}</TableHead>
                    <TableHead>{t("columns.type")}</TableHead>
                    <TableHead>{t("columns.target")}</TableHead>
                    <TableHead>{t("columns.depends")}</TableHead>
                    <TableHead>{t("columns.extra")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {diagram.nodes
                    .filter(
                      (node) => node.kind !== "start" && node.kind !== "end",
                    )
                    .map((node) => (
                      <TableRow key={node.id}>
                        <TableCell>
                          <code>{node.id}</code>
                        </TableCell>
                        <TableCell>{t(`kind.${node.kind}`)}</TableCell>
                        <TableCell>
                          {node.capability ? (
                            <span>{node.capability}</span>
                          ) : node.tools?.length ? (
                            <span>{node.tools.join(", ")}</span>
                          ) : (
                            <span>{t("value.none")}</span>
                          )}
                        </TableCell>
                        <TableCell>
                          {node.dependsOn?.length
                            ? node.dependsOn.join(", ")
                            : t("value.none")}
                        </TableCell>
                        <TableCell>
                          {node.maxAttempts
                            ? t("extra.retry", { total: node.maxAttempts })
                            : node.compensation
                              ? t("extra.compensation", {
                                  capability: node.compensation,
                                })
                              : t("value.none")}
                        </TableCell>
                      </TableRow>
                    ))}
                </TableBody>
              </Table>
            </CollapsibleContent>
          </Collapsible>
        </CardContent>
      </Card>

      <Card render={<section />} variant="flush">
        <header className="ai-chat-heading">
          <div>
            <strong>{t("run.title")}</strong>
            <small>{t("run.hint")}</small>
          </div>
          {status && <RunStatusBadge status={status} />}
        </header>
        <CardContent className="orchestration-card-content">
          {notice && (
            <SuccessNotice message={notice} onClose={() => setNotice(null)} />
          )}
          {!!error && (
            <ErrorBanner error={error} onRetry={() => void refresh()} />
          )}
          {!canRun && (
            <EmptyDescription className="orchestration-empty">
              {t("run.forbidden")}
            </EmptyDescription>
          )}
          {canRun && (
            <>
              <label className="orchestration-field">
                <span>{t("run.input")}</span>
                <Textarea
                  value={input}
                  spellCheck={false}
                  rows={8}
                  onChange={(event) => setInput(event.target.value)}
                  aria-label={t("run.input")}
                />
              </label>
              {!!inputError && (
                <p className="orchestration-problem">{inputError}</p>
              )}
              {!!errorCode && (
                <p className="orchestration-problem">
                  {t("run.failed", {
                    code:
                      issue || errorCode === "invalid"
                        ? errorText(
                            new ApiError(
                              errorCode,
                              400,
                              issue,
                              textOf(result.correlationId),
                            ),
                            t,
                          )
                        : t(`ai:code.${errorCode}`, {
                            defaultValue: errorCode,
                          }),
                  })}
                </p>
              )}
              <div className="orchestration-actions">
                <Button
                  variant="ghost"
                  type="button"
                  className="ai-button"
                  disabled={start.isPending || running}
                  onClick={submit}
                >
                  {start.isPending ? (
                    <Spinner
                      className="size-[14px] is-spinning"
                      aria-hidden="true"
                    />
                  ) : (
                    <Play size={14} aria-hidden="true" />
                  )}
                  {running ? t("run.running") : t("run.start")}
                </Button>
                {!!runId && canCancel && (
                  <Button
                    variant="ghost"
                    type="button"
                    className="ai-button is-ghost"
                    disabled={cancel.isPending}
                    onClick={() => cancel.mutate()}
                  >
                    <Square size={13} aria-hidden="true" />
                    {t("run.cancel")}
                  </Button>
                )}
                {!!runId && (
                  <span className="orchestration-run-id">
                    {t("run.id", { id: runId })}
                  </span>
                )}
              </div>
            </>
          )}

          {cards.map((card) => (
            <ApprovalCard
              key={card.invocationId}
              approval={card}
              busy={decide.isPending}
              onDecide={async (approve) => {
                await decide.mutateAsync({ id: card.id, approve });
                await refresh();
              }}
            />
          ))}

          <div className="orchestration-trace">
            <strong>{t("trace.title")}</strong>
            {!trace.length && (
              <EmptyDescription className="orchestration-empty">
                {t("trace.empty")}
              </EmptyDescription>
            )}
            {!!trace.length && (
              <ul>
                {trace.map((item) => (
                  <li key={item.invocationId}>
                    <Badge
                      variant="outline"
                      className={`ai-badge ai-status-${item.status}`}
                    >
                      {t(`capability:invocations.status.${item.status}`, {
                        defaultValue: item.status,
                      })}
                    </Badge>
                    <span>{item.capability}</span>
                    <small>
                      {new Intl.DateTimeFormat(i18n.language, {
                        hour: "2-digit",
                        minute: "2-digit",
                        second: "2-digit",
                      }).format(new Date(item.createdAt))}
                    </small>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </CardContent>
      </Card>
    </div>
  );
}
