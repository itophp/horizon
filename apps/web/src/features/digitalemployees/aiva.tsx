import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { useMutation } from "@tanstack/react-query";
import {
  Bot,
  Check,
  ChevronRight,
  MessageCircle,
  PanelRightClose,
  Send,
  Sparkles,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Textarea } from "@/components/ui/textarea";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { runtimeRead } from "@/lib/capabilities";
import {
  agentVersion,
  useAccess,
  useRecords,
  type Answer,
  type Ask,
  type Suggestion,
  type Agent,
} from "./workspace-api";

export function useEmployeeText() {
  const { t } = useTranslation("digitalEmployees");
  return (key: string, values?: Record<string, string | number>) =>
    t("work." + key, values);
}

export function AgentLabel({ agent }: { agent?: Agent }) {
  const label = useEmployeeText();
  return agent?.name
    ? label("version", { name: agent.name, version: agentVersion(agent) ?? "" })
    : label("unavailable");
}

type PanelProps = {
  page: "employees" | "setup" | "runs" | "detail" | "review";
  focus?: string;
  scope?: Omit<Ask, "question">;
  apply?: (suggestion: Suggestion) => void;
};
export function Surface({
  children,
  ...props
}: PanelProps & { children: ReactNode }) {
  const [folded, setFolded] = useState<boolean | undefined>(
    props.page === "employees" && props.scope?.postId ? false : undefined,
  );
  const label = useEmployeeText();
  return (
    <div className="@container min-w-0">
      <div
        className={
          "grid min-w-0 items-start gap-4 " +
          (folded ? "" : "@[920px]:grid-cols-[minmax(0,1fr)_19rem]")
        }
      >
        <section className="grid min-w-0 gap-3">
          {folded !== false && (
            <Button
              type="button"
              variant="outline"
              className={
                folded ? "justify-self-end" : "justify-self-end @[920px]:hidden"
              }
              onClick={() => setFolded(false)}
            >
              <MessageCircle />
              {label("aiva.open")}
            </Button>
          )}
          {children}
        </section>
        <aside
          hidden={folded}
          className={
            "min-w-0 @max-[920px]:order-first @[920px]:sticky @[920px]:top-2 " +
            (folded === undefined ? "@max-[920px]:hidden" : "")
          }
        >
          <Aiva
            key={JSON.stringify([
              props.page,
              props.scope?.runId,
              props.scope?.postId,
              props.scope?.agentRef,
            ])}
            {...props}
            close={() => setFolded(true)}
          />
        </aside>
      </div>
    </div>
  );
}

function Aiva({
  page,
  scope,
  focus,
  apply,
  close,
}: PanelProps & { close: () => void }) {
  const label = useEmployeeText();
  const { invokeAI, can } = useAccess();
  const enabled =
    invokeAI("aiva.ask") &&
    can("agent.list") &&
    (page !== "review" || can("run.get"));
  const catalog = useRecords("agent.list", {}, enabled);
  const [question, setQuestion] = useState("");
  const [applied, setApplied] = useState(false);
  const ask = useMutation({
    retry: false,
    mutationFn: (input: Ask) =>
      runtimeRead("digitalEmployee.aiva.ask", input) as Promise<Answer>,
  });
  const agent = catalog.data?.aiva;
  const send = (prompt: string) => {
    if (!enabled || !agent || !prompt.trim() || ask.isPending) return;
    setApplied(false);
    ask.mutate(
      { ...scope, question: prompt.trim() },
      { onSuccess: () => setQuestion("") },
    );
  };
  const suggestions =
    page === "employees" && !scope?.postId
      ? ["create", "team"]
      : page === "setup" || scope?.postId
        ? ["improve", "team", "instruction"]
        : page === "runs"
          ? ["guide"]
          : page === "review"
            ? ["check"]
            : ["why", "trace", "check"];
  return (
    <Card size="sm" className="max-h-[calc(100dvh-8rem)]">
      <CardHeader className="border-b">
        <div className="flex items-center gap-2">
          <div className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-primary/10 text-primary">
            <Bot aria-hidden />
          </div>
          <div className="min-w-0 grow">
            <CardTitle>
              {agent ? <AgentLabel agent={agent} /> : label("aiva.title")}
            </CardTitle>
            <p className="mt-1 text-xs text-muted-foreground">
              {label("aiva.role")}
            </p>
          </div>
          <Button
            variant="ghost"
            size="icon-sm"
            type="button"
            aria-label={label("aiva.close")}
            onClick={close}
          >
            <PanelRightClose />
          </Button>
        </div>
      </CardHeader>
      <CardContent className="grid content-start gap-3 overflow-y-auto text-sm wrap-anywhere">
        {!enabled ? (
          <p>{label("noAccess")}</p>
        ) : catalog.error ? (
          <ErrorBanner
            error={catalog.error}
            onRetry={() => void catalog.refetch()}
          />
        ) : catalog.isPending ? (
          <Loading />
        ) : !agent ? (
          <p>{label("aiva.missing")}</p>
        ) : (
          <>
            <div className="rounded-md bg-muted/70 p-2.5 text-xs leading-relaxed">
              <p className="mb-1 font-medium">
                {label("aiva.context", { value: focus || label(page) })}
              </p>
              <p className="text-muted-foreground">{label("aiva.hint")}</p>
            </div>
            <div className="grid gap-1">
              {suggestions.map((key) => (
                <Button
                  key={key}
                  type="button"
                  variant="ghost"
                  className="h-auto justify-start px-1 py-1.5 text-left text-xs whitespace-normal"
                  disabled={ask.isPending}
                  onClick={() => send(label("aiva." + key))}
                >
                  <Sparkles />
                  {label("aiva." + key)}
                  <ChevronRight className="ms-auto" />
                </Button>
              ))}
            </div>
            {ask.variables && (
              <p className="rounded-lg bg-primary/10 p-2.5">
                {ask.variables.question}
              </p>
            )}
            {ask.isPending && <p role="status">{label("aiva.busy")}</p>}
            {ask.error && <ErrorBanner error={ask.error} />}
            {ask.data && (
              <div role="status" className="grid gap-2">
                <strong className="text-xs text-primary">
                  <AgentLabel agent={ask.data.agent} />
                </strong>
                <p className="text-sm leading-relaxed whitespace-pre-wrap">
                  {ask.data.answer}
                </p>
                {ask.data.suggestion && (
                  <Preview
                    proposal={ask.data.suggestion}
                    agents={catalog.data.items}
                    applied={applied}
                    onApply={
                      apply
                        ? (next) => {
                            apply(next);
                            setApplied(true);
                          }
                        : undefined
                    }
                  />
                )}
              </div>
            )}
          </>
        )}
      </CardContent>
      {enabled && agent && (
        <form
          className="grid gap-2 border-t px-3 pt-3"
          onSubmit={(event) => {
            event.preventDefault();
            send(question);
          }}
        >
          <Textarea
            aria-label={label("aiva.input")}
            rows={3}
            maxLength={2000}
            placeholder={label("aiva.input")}
            value={question}
            disabled={ask.isPending}
            onChange={(e) => setQuestion(e.target.value)}
          />
          <Button
            type="submit"
            size="sm"
            className="justify-self-end"
            disabled={ask.isPending || !question.trim()}
          >
            <Send />
            {label("aiva.send")}
          </Button>
        </form>
      )}
    </Card>
  );
}

function Preview({
  proposal,
  agents,
  onApply,
  applied,
}: {
  proposal: Suggestion;
  agents: Agent[];
  onApply?: PanelProps["apply"];
  applied: boolean;
}) {
  const label = useEmployeeText();
  const fields = [
    "name",
    "role",
    "scope",
    "goal",
    "criteria",
    "limits",
    "instruction",
  ] as const;
  const safe: Suggestion = {};
  for (const key of fields)
    if (typeof proposal[key] === "string" && proposal[key]?.trim())
      safe[key] = proposal[key].trim();
  if (proposal.source === "mail" || proposal.source === "order")
    safe.source = proposal.source;
  if (proposal.mode === "multi" || proposal.mode === "main")
    safe.mode = proposal.mode;
  const team = Array.isArray(proposal.agents)
    ? proposal.agents.map((ref) => agents.find((item) => item.ref === ref))
    : [];
  if (
    team.length &&
    team.every(Boolean) &&
    new Set(proposal.agents).size === team.length
  )
    safe.agents = proposal.agents;
  return (
    <div className="grid gap-2 rounded-md border p-2.5 text-xs">
      <strong>{label("aiva.proposal")}</strong>
      {fields.map(
        (key) =>
          safe[key] && (
            <p key={key}>
              <span className="me-2 text-muted-foreground">{label(key)}</span>
              {safe[key]}
            </p>
          ),
      )}
      {safe.source && <p>{label("sourceTypes." + safe.source)}</p>}
      {safe.mode && <p>{label("modes." + safe.mode)}</p>}
      {team.map((agent, index) => (
        <p key={index}>
          <AgentLabel agent={agent} />
        </p>
      ))}
      {onApply && Object.keys(safe).length > 0 && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={applied}
          onClick={() => onApply(safe)}
        >
          <Check />
          {label(applied ? "aiva.applied" : "aiva.apply")}
        </Button>
      )}
    </div>
  );
}
