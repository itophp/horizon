import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type PropsWithChildren,
} from "react";
import { useQuery } from "@tanstack/react-query";
import {
  assistantAgent,
  assistantStatus,
  aiRunDetail,
} from "@/api/generated/baseline";
import type {
  AIRun,
  AssistantTool,
  AssistantReply,
} from "@/api/generated/models";
import { getPageReference } from "@/features/application-runtime/semantic-store";
import { ApiError } from "@/api/client/request";
import { useWebMcp } from "@/features/webmcp/provider";
import { useSession } from "@/features/identity/auth";
import { orderApprovalContinuations } from "@/features/ai/approval-results";
import { useRefreshAfterTools } from "@/features/ai/shared";
import {
  assistantRunTurn,
  readConversation,
  rememberConversation,
  useRestoredConversation,
} from "./conversation";

export interface AssistantTurn {
  id: string;
  role: "user" | "assistant" | "tool";
  content: string;
  toolCalls?: AssistantReply["toolCalls"];
  tools?: string[];
  approvalIds?: number[];
  runId?: number;
  run?: AIRun;
  toolCallId?: string;
  toolName?: string;
  status?: "pending" | "failed";
}

export interface AssistantContextValue {
  sessionId?: string;
  messages: AssistantTurn[];
  historyLoading: boolean;
  historyFailed: boolean;
  busy: boolean;
  error: string | ApiError | null;
  model: string;
  ready: boolean;
  configured: boolean;
  toolCount: number;
  send: (text: string) => Promise<void>;
  appendContinuation: (run: AIRun) => void;
  stop: () => void;
  clear: () => void;
}

const Context = createContext<AssistantContextValue | null>(null);

const maximumRounds = 13;
const maximumToolResult = 12000;

function identifier() {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 8)}`;
}

// Tool results arrive as MCP CallToolResult already serialised by the registry.
function toolText(result: { content?: unknown; isError?: boolean }) {
  const parts = Array.isArray(result.content) ? result.content : [];
  const text = parts
    .map((part) =>
      typeof part === "object" &&
      part !== null &&
      typeof (part as { text?: unknown }).text === "string"
        ? (part as { text: string }).text
        : "",
    )
    .filter(Boolean)
    .join("\n");
  return text || JSON.stringify({ code: result.isError ? "failed" : "empty" });
}

export function AssistantProvider({ children }: PropsWithChildren) {
  const session = useSession();
  const identityKey = `${session.tenantId}:${session.account?.id}:${session.identityBindingId}:${session.authorizationVersion ?? ""}`;
  return (
    <ScopedAssistantProvider key={identityKey} identityKey={identityKey}>
      {children}
    </ScopedAssistantProvider>
  );
}

function ScopedAssistantProvider({
  children,
  identityKey,
}: PropsWithChildren<{ identityKey: string }>) {
  const { connection, toolCount } = useWebMcp();
  const refreshAfterTools = useRefreshAfterTools();
  const session = useSession();
  const allowed = session.permissions.includes("assistant:use");
  const [liveMessages, setMessages] = useState<AssistantTurn[]>([]);
  const [followUps, setFollowUps] = useState<AssistantTurn[]>([]);
  const [restoredId, setRestoredId] = useState(() =>
    allowed ? readConversation(identityKey) : undefined,
  );
  const [sessionId, setSessionId] = useState(restoredId);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | ApiError | null>(null);
  const controller = useRef<AbortController | null>(null);
  const mounted = useRef(true);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      controller.current?.abort();
    };
  }, []);

  const status = useQuery({
    queryKey: ["assistant-status", identityKey],
    queryFn: () => assistantStatus(),
    retry: false,
    staleTime: 60000,
    // Hiding the entry point is a convenience; the endpoint re-checks the grant.
    enabled: allowed,
  });
  const snapshot = status.data?.status === 200 ? status.data.data : undefined;
  const ready = allowed && Boolean(snapshot?.enabled);
  const configured = Boolean(snapshot?.configured && snapshot?.agentEnabled);
  const model = snapshot?.model ?? "";
  const history = useRestoredConversation(identityKey, restoredId, ready);
  const historyLoading =
    ready && Boolean(restoredId) && (history.isPending || history.isFetching);
  const historyFailed = ready && history.isError;
  const messages = useMemo(() => {
    const turns = new Map(
      [...(history.data ?? []), ...liveMessages, ...followUps].map((turn) => [
        turn.id,
        turn,
      ]),
    );
    return orderApprovalContinuations([...turns.values()]);
  }, [history.data, liveMessages, followUps]);
  const appendContinuation = useCallback((run: AIRun) => {
    setFollowUps((current) =>
      current.some((turn) => turn.run?.id === run.id)
        ? current
        : [...current, assistantRunTurn(run)],
    );
  }, []);

  // Page tools reach the model only when the workspace switch is on and a model is
  // configured; the same registry still powers the remote MCP connection.
  useEffect(() => {
    if (!ready || !configured) return;
    void connection.ensureLocalTools().catch(() => {
      console.error(
        "WebMCP page tools could not be published; the assistant has no tools.",
      );
    });
  }, [ready, configured, connection]);

  const tools = useCallback((): AssistantTool[] => {
    return connection.registry
      .list()
      .slice(0, 40)
      .map((tool) => ({
        name: tool.name,
        description: tool.description,
        parameters: tool.inputSchema,
      }));
  }, [connection]);

  const stop = useCallback(() => {
    controller.current?.abort();
    controller.current = null;
    setBusy(false);
  }, []);

  const clear = useCallback(() => {
    stop();
    setMessages([]);
    setFollowUps([]);
    setRestoredId(undefined);
    setSessionId(undefined);
    rememberConversation(identityKey);
    setError(null);
  }, [identityKey, stop]);

  const send = useCallback(
    async (text: string) => {
      const question = text.trim();
      if (
        !question ||
        !ready ||
        !configured ||
        historyLoading ||
        busy ||
        controller.current
      )
        return;
      const id = sessionId ?? crypto.randomUUID();
      setSessionId(id);
      rememberConversation(identityKey, id);
      setError(null);
      setBusy(true);
      const abort = new AbortController();
      controller.current = abort;
      let history: AssistantTurn[] = [
        ...liveMessages,
        { id: identifier(), role: "user", content: question },
      ];
      setMessages(history);
      try {
        const inventory = tools();
        let continuation:
          | {
              runId: number;
              resumeToken: string;
              toolCallId: string;
              toolResult: string;
            }
          | undefined;
        for (let round = 0; round < maximumRounds; round += 1) {
          if (abort.signal.aborted) return;
          const result = await assistantAgent(
            {
              question,
              page: getPageReference(window.location.pathname),
              sessionId: id,
              ...(continuation ?? { tools: inventory }),
            },
            { signal: abort.signal },
          );
          if (abort.signal.aborted || !mounted.current) return;
          if (result.status !== 200)
            throw new ApiError("unavailable", result.status);
          const reply = result.data;
          const call = reply.pageCall;
          if (!call) {
            refreshAfterTools(reply.tools);
            setMessages([
              ...history,
              {
                id: reply.runId ? `run-${reply.runId}-answer` : identifier(),
                role: "assistant",
                content: reply.content,
                tools: reply.tools,
                approvalIds: reply.approvalIds,
                runId: reply.runId,
              },
            ]);
            return;
          }
          if (!reply.runId || !reply.resumeToken)
            throw new ApiError("assistant_continuation_missing", 400);
          history = [
            ...history,
            {
              id: identifier(),
              role: "assistant",
              content: reply.content,
              toolCalls: [call],
            },
          ];
          setMessages(history);
          // The frozen manifest is not authority: the current registry must
          // still expose this exact tool/schema after navigation or revocation.
          const expected = inventory.find((tool) => tool.name === call.name);
          const current = tools().find((tool) => tool.name === call.name);
          const executed: AssistantTurn =
            expected &&
            current &&
            JSON.stringify(expected.parameters) ===
              JSON.stringify(current.parameters)
              ? await execute(call, reply.runId)
              : {
                  id: identifier(),
                  role: "tool",
                  content: JSON.stringify({ code: "tool_unavailable" }),
                  toolCallId: call.id,
                  toolName: call.name,
                  status: "failed",
                };
          if (abort.signal.aborted || !mounted.current) return;
          let toolResult = JSON.stringify({
            content: executed.content,
            isError: executed.status === "failed",
          });
          if (toolResult.length > maximumToolResult) {
            executed.content = JSON.stringify({ code: "result_too_large" });
            executed.status = "failed";
            toolResult = JSON.stringify({
              code: "result_too_large",
              isError: true,
            });
          }
          history = [...history, executed];
          setMessages(history);
          continuation = {
            runId: reply.runId,
            resumeToken: reply.resumeToken,
            toolCallId: call.id,
            toolResult,
          };
        }
        throw new ApiError("assistant_round_limit", 400);
      } catch (caught) {
        if (abort.signal.aborted) return;
        const code =
          caught instanceof ApiError
            ? caught.code
            : caught instanceof DOMException && caught.name === "TimeoutError"
              ? "timeout"
              : "internal";
        if (mounted.current) {
          setError(
            code === "forbidden" || code === "unauthenticated"
              ? "forbidden"
              : code === "unavailable"
                ? "unavailable"
                : code === "timeout"
                  ? "timeout"
                  : caught instanceof ApiError
                    ? caught
                    : "failed",
          );
        }
      } finally {
        if (controller.current === abort) {
          controller.current = null;
          if (mounted.current) setBusy(false);
        }
      }

      // Page tools run in the page and keep their own permission checks; the model
      // only ever requests a tool, it never executes one.
      async function execute(
        call: NonNullable<AssistantReply["toolCalls"]>[number],
        runId?: number,
      ): Promise<AssistantTurn> {
        let input: unknown;
        try {
          input = call.arguments ? JSON.parse(call.arguments) : {};
        } catch {
          return {
            id: identifier(),
            role: "tool",
            content: JSON.stringify({ code: "invalid_arguments" }),
            toolCallId: call.id,
            toolName: call.name,
            status: "failed",
          };
        }
        try {
          let invocation:
            import("@/lib/webmcp/runtime").PageToolInvocation | undefined;
          if (call.name.startsWith("rt_") && runId) {
            const detail = await aiRunDetail(runId);
            if (detail.status !== 200)
              throw new ApiError("unavailable", detail.status);
            invocation = {
              runId,
              correlationId: detail.data.traceId,
              callId: call.id,
            };
          }
          const result = await connection.registry.invoke(
            call.name,
            input,
            invocation,
          );
          return {
            id: identifier(),
            role: "tool",
            content: toolText(result),
            toolCallId: call.id,
            toolName: call.name,
            status: result.isError ? "failed" : undefined,
          };
        } catch {
          return {
            id: identifier(),
            role: "tool",
            content: JSON.stringify({ code: "operation_failed" }),
            toolCallId: call.id,
            toolName: call.name,
            status: "failed",
          };
        }
      }
    },
    [
      busy,
      configured,
      connection,
      historyLoading,
      identityKey,
      sessionId,
      liveMessages,
      ready,
      refreshAfterTools,
      tools,
    ],
  );

  const value = useMemo<AssistantContextValue>(
    () => ({
      sessionId,
      messages,
      historyLoading,
      historyFailed,
      busy,
      error,
      model,
      ready,
      configured,
      toolCount,
      send,
      appendContinuation,
      stop,
      clear,
    }),
    [
      sessionId,
      messages,
      historyLoading,
      historyFailed,
      busy,
      error,
      model,
      ready,
      configured,
      toolCount,
      send,
      appendContinuation,
      stop,
      clear,
    ],
  );
  return <Context.Provider value={value}>{children}</Context.Provider>;
}

export function useAssistant() {
  const value = useContext(Context);
  if (!value) throw new Error("AssistantProvider required");
  return value;
}
