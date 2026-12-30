import { useTranslation } from "react-i18next";
import type { AiUsageGetOutput } from "@/api/generated/capability-ai-config";
import { Badge } from "@/components/ui/badge";
import { capabilityLabel } from "@/lib/capability";
import { formatNumber } from "@/lib/format";

type Exchange = NonNullable<AiUsageGetOutput["trace"]>;
type Receipt = NonNullable<Exchange["capabilityCalls"]>[number];

function Content({ value, partial }: { value: string; partial: boolean }) {
  const { t } = useTranslation("ai");
  if (partial && value === '{"omitted":"input_too_large"}')
    return <p className="text-xs">{t("usage.calls.inputTooLarge")}</p>;
  if (partial && value === '{"omitted":"result_too_large"}')
    return <p className="text-xs">{t("usage.calls.resultTooLarge")}</p>;
  if (!value) return <p className="text-xs">{t("usage.calls.unavailable")}</p>;
  return (
    <pre className="max-h-52 overflow-auto rounded-md bg-muted/60 p-2 text-xs whitespace-pre-wrap">
      {value}
    </pre>
  );
}

function Call({ call, partial }: { call: Receipt; partial: boolean }) {
  const { t, i18n } = useTranslation(["ai", "capability"]);
  const name = capabilityLabel(i18n, call.capability);
  const reference = `${call.capability}@${call.version}`;
  const failed = call.status === "failed";
  return (
    <li className="grid min-w-0 gap-2 p-3 wrap-anywhere">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">
          {name === call.capability ? reference : name}
        </span>
        <Badge variant={failed ? "destructive" : "outline"}>
          {call.status === "awaiting_approval"
            ? t("handoff.state.awaiting_approval")
            : t("capability:invocations.status." + call.status, {
                defaultValue: call.status,
              })}
        </Badge>
        <span className="text-xs text-muted-foreground">
          {t("usage.durationValue", {
            value: formatNumber(call.durationMs, i18n.language),
          })}
        </span>
      </div>
      {name !== call.capability && (
        <code className="text-xs text-muted-foreground">{reference}</code>
      )}
      {call.approvalId !== undefined && (
        <p>{t("usage.calls.approval", { id: call.approvalId })}</p>
      )}
      {call.status === "awaiting_approval" && <p>{t("usage.calls.pending")}</p>}
      {call.errorCode && (
        <p className={failed ? "text-destructive" : "text-muted-foreground"}>
          {i18n.exists("ai:code." + call.errorCode) && (
            <span className="mr-2">{t("code." + call.errorCode)}</span>
          )}
          {failed ? (
            t("usage.calls.errorCode", { code: call.errorCode })
          ) : (
            <code>{call.errorCode}</code>
          )}
        </p>
      )}
      <dl className="grid min-w-0 gap-1">
        {(["input", "output"] as const).map((field) => (
          <div className="grid min-w-0 gap-1" key={field}>
            <dt className="text-xs text-muted-foreground">
              {t("usage.calls." + field)}
            </dt>
            <dd>
              <Content value={call[field]} partial={partial} />
            </dd>
          </div>
        ))}
      </dl>
      {call.invocationId && (
        <p className="text-xs text-muted-foreground">
          {t("usage.invocation")} <code>{call.invocationId}</code>
        </p>
      )}
      {call.toolCallId && (
        <p className="text-xs text-muted-foreground">
          {t("usage.calls.toolCallId")} <code>{call.toolCallId}</code>
        </p>
      )}
    </li>
  );
}

export function CapabilityCalls({ trace }: { trace: Exchange }) {
  const { t } = useTranslation("ai");
  const calls = trace.capabilityCalls;
  if (!calls?.length) {
    const state = trace.partial ? "incomplete" : calls ? "empty" : "unrecorded";
    return <p className="text-muted-foreground">{t("usage.calls." + state)}</p>;
  }
  return (
    <>
      <p className="text-xs text-muted-foreground">
        {t("usage.calls.inputHint")}
      </p>
      <ol className="min-w-0 divide-y rounded-lg border">
        {calls.map((call, index) => (
          <Call key={index} call={call} partial={trace.partial} />
        ))}
      </ol>
    </>
  );
}
