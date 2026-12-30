import { Spinner } from "@/components/ui/spinner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardHeader,
  CardFooter,
} from "@/components/ui/card";
import {
  Trace,
  TraceLine,
  TraceTitle,
  TraceIcon,
  TraceCollapsible,
  TraceCollapsibleTrigger,
  TraceCollapsibleContent,
} from "@/components/ui/trace";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import { Check, ShieldAlert, X } from "lucide-react";
import type {
  AIRun,
  CapabilityApproval,
  CapabilityInvocation,
} from "@/api/generated/models";
import { useSession } from "@/features/identity/auth";
import { ErrorBanner, errorText } from "@/features/identity/shared";
import { ApiError } from "@/api/client/request";
import { capabilityLabel, formatMoment } from "@/lib/capability";
import { SecureApprovalForm, type DecideApproval } from "./secure-approval";

// Query keys include the trusted session scope so switching account or
// department never reuses another context's cache.
export function useAiKey(...parts: (string | number)[]) {
  const session = useSession();
  return [
    "ai",
    session.tenantId,
    session.account.id,
    session.identityBindingId,
    session.actingOrganizationId ?? 0,
    session.portal ?? "",
    session.authorizationVersion ?? "",
    ...parts,
  ] as const;
}

// Refresh only reads that subscribe to the invoked tools in this identity.
// A reported tool name triggers a re-read, never an assumed business result.
export function useRefreshAfterTools() {
  const client = useQueryClient();
  const scope = useAiKey();
  return (names: readonly string[]) => {
    if (!names.length) return;
    void client.invalidateQueries({
      queryKey: scope,
      predicate: (query) => {
        const actions = query.meta?.refreshAfterTools;
        return (
          Array.isArray(actions) && names.some((name) => actions.includes(name))
        );
      },
    });
  };
}

const riskTone: Record<string, string> = {
  low: "is-low",
  medium: "is-medium",
  high: "is-high",
  critical: "is-critical",
};

export function RiskBadge({ risk }: { risk: string }) {
  const { t } = useTranslation("capability");
  return (
    <Badge
      variant="outline"
      className={`ai-risk ${riskTone[risk] ?? "is-low"}`}
    >
      {t(`risk.${risk}`, { defaultValue: risk })}
    </Badge>
  );
}

export function RunStatusBadge({ status }: { status: string }) {
  const { t } = useTranslation("ai");
  return (
    <Badge variant="outline" className={`ai-status-${status}`}>
      {t(`runStatus.${status}`, { defaultValue: status })}
    </Badge>
  );
}

export function RunFailure({ run }: { run: AIRun }) {
  if (
    (run.status !== "failed" && run.status !== "cancelled") ||
    (!run.errorCode && !run.issue)
  )
    return null;
  return (
    <ErrorBanner
      error={ApiError.fromResult({
        errorCode: run.errorCode,
        issue: run.issue,
        invocationId: run.traceId,
      })}
    />
  );
}

function Invocation({ item }: { item: CapabilityInvocation }) {
  const { t, i18n } = useTranslation(["ai", "capability"]);
  const error = ApiError.fromResult({
    errorCode: item.errorCode,
    issue:
      item.result && typeof item.result === "object" && "issue" in item.result
        ? item.result.issue
        : undefined,
    invocationId: item.invocationId,
  });
  const tone =
    item.status === "failed"
      ? "is-failed"
      : item.status === "awaiting_approval"
        ? "is-pending"
        : "is-succeeded";
  return (
    <li className={`ai-step ${tone}`}>
      <TraceLine
        className="w-full items-start"
        status={
          item.status === "failed"
            ? "error"
            : item.status === "awaiting_approval"
              ? "pending"
              : undefined
        }
      >
        <TraceIcon className="mt-0.5">
          {item.status === "succeeded" ? (
            <Check />
          ) : item.status === "failed" ? (
            <X />
          ) : (
            <ShieldAlert />
          )}
        </TraceIcon>
        <span className="ai-step-body">
          <TraceTitle className="whitespace-normal">
            {capabilityLabel(i18n, item.capability)}
          </TraceTitle>
          <small>
            {t("trace.invocationMeta", {
              origin: t(`capability:invocations.origin.${item.origin}`, {
                defaultValue: item.origin,
              }),
              status: t(`capability:invocations.status.${item.status}`, {
                defaultValue: item.status,
              }),
              error: item.errorCode
                ? t("trace.errorSuffix", {
                    code:
                      error.issue ||
                      item.errorCode === "invalid" ||
                      !i18n.exists(`ai:code.${item.errorCode}`)
                        ? errorText(error, t)
                        : t(`ai:code.${item.errorCode}`),
                  })
                : "",
              duration: item.durationMs
                ? t("trace.durationSuffix", { ms: item.durationMs })
                : "",
            })}
          </small>
        </span>
      </TraceLine>
    </li>
  );
}

export function RunTrace({ run }: { run: AIRun }) {
  const { t } = useTranslation("ai");
  if (!run.invocations.length) return null;
  return (
    <Trace className="mt-3 border-t pt-3">
      <TraceCollapsible defaultOpen>
        <TraceCollapsibleTrigger>
          <TraceLine>
            <TraceIcon>
              <ShieldAlert />
            </TraceIcon>
            <TraceTitle>{t("trace.title")}</TraceTitle>
          </TraceLine>
        </TraceCollapsibleTrigger>
        <TraceCollapsibleContent>
          <ol className="ai-steps">
            {run.invocations.map((item) => (
              <Invocation key={item.invocationId} item={item} />
            ))}
          </ol>
          <p className="ai-trace-meta">
            {t("trace.meta", {
              tools: run.toolCalls,
              duration: run.durationMs,
              prompt: run.promptTokens,
              completion: run.completionTokens,
            })}
            {run.traceId
              ? ` · ${t("trace.id")}: ${run.traceId.slice(0, 12)}`
              : ""}
          </p>
        </TraceCollapsibleContent>
      </TraceCollapsible>
    </Trace>
  );
}

export function ApprovalCard({
  approval,
  busy,
  submitting = busy,
  onDecide,
}: {
  approval: CapabilityApproval;
  busy: boolean;
  submitting?: boolean;
  onDecide: DecideApproval;
}) {
  const { t, i18n } = useTranslation(["ai", "capability"]);
  const secure = Boolean(approval.secureFields?.length);
  return (
    <Card
      className="gap-3 border border-border bg-muted/30 py-4"
      aria-live="polite"
    >
      <CardHeader className="flex flex-row items-start gap-3">
        <ShieldAlert size={18} aria-hidden="true" />
        <div>
          <strong>
            {t(secure ? "ai:approval.secureTitle" : "ai:approval.title")}
          </strong>
          <small>
            {t("ai:approval.meta", {
              capability: capabilityLabel(i18n, approval.capability),
              time: t("ai:approval.expires", {
                time: formatMoment(i18n.language, approval.expiresAt),
              }),
            })}
          </small>
        </div>
        <RiskBadge risk={approval.risk} />
      </CardHeader>
      <CardContent>
        <dl className="ai-approval-arguments">
          {Object.entries(
            (approval.arguments as Record<string, unknown> | undefined) ?? {},
          ).map(([key, value]) => (
            <div key={key}>
              <dt>{t(`ai:argument.${key}`, { defaultValue: key })}</dt>
              <dd>
                {Array.isArray(value)
                  ? value
                      .map((item) =>
                        typeof item === "object" && item !== null
                          ? `${String((item as { kind?: string }).kind ?? "")}/${String((item as { id?: number }).id ?? "")}`
                          : String(item),
                      )
                      .join(", ")
                  : typeof value === "boolean"
                    ? value
                      ? t("ai:yes")
                      : t("ai:no")
                    : String(value)}
              </dd>
            </div>
          ))}
        </dl>
      </CardContent>
      {submitting && (
        <CardContent>
          <p
            className="flex items-center gap-2 text-sm text-muted-foreground"
            role="status"
          >
            <Spinner
              className="size-4 animate-spin motion-reduce:animate-none"
              aria-hidden="true"
            />
            {t("ai:approval.submittingDecision")}
          </p>
        </CardContent>
      )}
      {secure ? (
        <CardContent>
          <SecureApprovalForm
            key={approval.id}
            approval={approval}
            busy={busy}
            onDecide={onDecide}
          />
        </CardContent>
      ) : (
        <CardFooter className="flex gap-2">
          <Button
            type="button"
            variant="default"
            disabled={busy}
            onClick={() => void onDecide(true, "")}
          >
            {t("ai:approval.approve")}
          </Button>
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={() => void onDecide(false, "")}
          >
            {t("ai:approval.reject")}
          </Button>
        </CardFooter>
      )}
    </Card>
  );
}
