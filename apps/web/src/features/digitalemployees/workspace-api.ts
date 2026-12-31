import { createContext, useContext, useEffect, useRef } from "react";
import {
  matchQuery,
  useQuery,
  useMutation,
  useQueryClient,
} from "@tanstack/react-query";
import { ApiError } from "@/api/client/request";
import { useAiKey } from "@/features/ai/shared";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import { PresentationPermissions } from "@/features/application-runtime/protocol/component-registry";
import { runtimeExecute, runtimeRead } from "@/lib/capabilities";

export const home = "/digital-employees";
export const runs = home + "/runs";
export const draftUrl = (id: number) => home + "/drafts/" + id;
export const WorkspaceReadOnly = createContext(true);

export function useAccess() {
  const permissions = useContext(PresentationPermissions);
  const readOnly = useContext(WorkspaceReadOnly);
  const has = (name: string) => permissions.includes(name);
  const can = (action: string) => has("digitalEmployee." + action);
  return {
    can,
    readOnly,
    inspectExchange:
      can("run.get") &&
      has("assistant:use") &&
      has("ai.usage.list") &&
      has("ai.usage.get"),
    write: (action: string) => !readOnly && can(action),
    invokeAI: (action: string) =>
      !readOnly && can(action) && has("assistant:use"),
    publish:
      !readOnly && has("ai.config.read") && has("ai.config.agent.publish"),
  };
}

export type Agent = { ref: string; name: string };
export const triggers = ["event", "interval", "review", "manual"] as const;
export type Trigger = (typeof triggers)[number];
export type Source = {
  ref: string;
  title: string;
  readOnly: boolean;
  events: string[];
  input: string;
};
export type Post = {
  name: string;
  role: string;
  scope: string;
  goal: string;
  criteria: string;
  limits: string;
  mode: "multi" | "main";
  agents: string[];
  source: string;
  events: string[];
  allow: string[];
  deny: string[];
  parameters?: Record<string, unknown>;
  constraints?: Record<string, Record<string, unknown>>;
  triggers: Trigger[];
  intervalMinutes?: number;
  reviewMinutes?: number;
};
export type SavedPost = Post & {
  resolved: Agent[];
  id: number;
  revision: number;
  enabled: boolean;
};
export type PostRow = Pick<
  SavedPost,
  | "id"
  | "name"
  | "role"
  | "mode"
  | "triggers"
  | "source"
  | "enabled"
  | "revision"
> & { agents: Agent[] };
export type Start = {
  id: number;
  revision: number;
  trigger: "manual" | "test";
};
export type Run = {
  id: number;
  postId: number;
  revision: number;
  name: string;
  role: string;
  trigger: string;
  state: string;
  createdAt: string;
  elapsedMs: number;
  agents: Agent[];
  hasDraft: boolean;
};
export type Step = Agent & {
  stage: string;
  input: string;
  output: string;
  error?: string;
  elapsedMs: number;
  startedAt: string;
};
export type RunDetail = Run & {
  mode: string;
  planned: Agent[];
  reason: string;
  goal: string;
  steps: Step[];
  error?: string;
  review?: string;
};
type Page<T> = { items: T[]; total: number };
type Reads = {
  "agent.list": { items: Agent[] };
  "source.list": { items: Source[] };
  "post.list": Page<PostRow>;
  "run.list": Page<Run>;
  "post.get": SavedPost;
  "run.get": RunDetail;
  "draft.get": {
    id: number;
    content: string;
    createdAt: string;
    review: string;
    note?: string;
  };
};
type Commands = {
  "post.save": Post & { id?: number; revision?: number };
  "post.enable": { id: number; revision: number };
  "post.pause": { id: number; revision: number };
  "post.remove": { id: number; revision: number };
  "run.start": Start;
  "draft.review": {
    id: number;
    review: "approved" | "returned";
    note?: string;
  };
};

export function active(run: Run) {
  return ["queued", "running"].includes(run.state);
}

const refreshAfterTools = [
  "digitalEmployee.post.create",
  "digitalEmployee.post.save",
  "digitalEmployee.post.enable",
  "digitalEmployee.post.pause",
  "digitalEmployee.post.remove",
  "digitalEmployee.run.start",
  "digitalEmployee.draft.review",
];

function readRecords(
  action: keyof Reads,
  input: Record<string, unknown>,
  signal: AbortSignal,
) {
  switch (action) {
    case "source.list":
      return runtimeRead("digitalEmployee.source.list", input, signal);
    case "agent.list":
      return runtimeRead("digitalEmployee.agent.list", input, signal);
    case "post.list":
      return runtimeRead("digitalEmployee.post.list", input, signal);
    case "post.get":
      return runtimeRead("digitalEmployee.post.get", input, signal);
    case "run.list":
      return runtimeRead("digitalEmployee.run.list", input, signal);
    case "run.get":
      return runtimeRead("digitalEmployee.run.get", input, signal);
    case "draft.get":
      return runtimeRead("digitalEmployee.draft.get", input, signal);
  }
}

// Assistant and workbench confirmations share an identity-scoped approval cache.
export function useCreatedPostRefresh(enabled: boolean) {
  const client = useQueryClient();
  const approvals = useAiKey("approval-result");
  const posts = useAiKey("digitalemployees", "post.list");
  useEffect(() => {
    if (!enabled) return;
    return client.getQueryCache().subscribe((event) => {
      if (
        event.type !== "updated" ||
        event.action.type !== "success" ||
        !matchQuery({ queryKey: approvals }, event.query)
      )
        return;
      const result = event.action.data;
      if (
        result &&
        typeof result === "object" &&
        "capability" in result &&
        result.capability === "digitalEmployee.post.create" &&
        "status" in result &&
        result.status === "succeeded"
      )
        void client.invalidateQueries({ queryKey: posts });
    });
  }, [client, enabled, approvals, posts]);
}

export function useRecords<K extends keyof Reads>(
  action: K,
  input: Record<string, unknown> = {},
  enabled = true,
) {
  const key = useAiKey("digitalemployees", action);
  const access = useAccess();
  const visible = useWorkspaceActive();
  return useQuery({
    queryKey: [...key, input],
    meta: { refreshAfterTools },
    queryFn: ({ signal }) =>
      readRecords(action, input, signal) as Promise<Reads[K]>,
    enabled: visible && enabled && access.can(action),
    retry: false,
    refetchInterval: ({ state: { data, error } }) => {
      if (!data || error) return false;
      if (action === "run.get" && active(data as RunDetail)) return 2500;
      if (action === "run.list" && (data as Page<Run>).items.some(active))
        return 5000;
      return false;
    },
  });
}

function command(
  action: keyof Commands | "ai.config.agent.publish",
  input: Record<string, unknown>,
  key: string,
) {
  const correlation = crypto.randomUUID();
  switch (action) {
    case "post.save":
      return runtimeExecute(
        "digitalEmployee.post.save",
        "1.0.0",
        input,
        key,
        correlation,
      );
    case "post.enable":
      return runtimeExecute(
        "digitalEmployee.post.enable",
        "1.0.0",
        input,
        key,
        correlation,
      );
    case "post.remove":
      return runtimeExecute(
        "digitalEmployee.post.remove",
        "1.0.0",
        input,
        key,
        correlation,
      );
    case "post.pause":
      return runtimeExecute(
        "digitalEmployee.post.pause",
        "1.0.0",
        input,
        key,
        correlation,
      );
    case "run.start":
      return runtimeExecute(
        "digitalEmployee.run.start",
        "1.0.0",
        input,
        key,
        correlation,
      );
    case "draft.review":
      return runtimeExecute(
        "digitalEmployee.draft.review",
        "1.0.0",
        input,
        key,
        correlation,
      );
    case "ai.config.agent.publish":
      return runtimeExecute(
        "ai.config.agent.publish",
        "1.0.0",
        input,
        key,
        correlation,
      );
  }
}

export async function execute<T>(
  name: keyof Commands | "ai.config.agent.publish",
  input: Record<string, unknown>,
  key: string,
) {
  const result = await command(name, input, key);
  if (result.status !== "succeeded") throw ApiError.fromResult(result);
  return result.data as T;
}

export function useCommand<K extends keyof Commands>(action: K) {
  const client = useQueryClient();
  const scope = useAiKey("digitalemployees");
  const last = useRef<{ signature: string; key: string } | undefined>(
    undefined,
  );
  return useMutation({
    retry: false,
    mutationFn: (input: Commands[K]) => {
      const signature = JSON.stringify([action, input]);
      if (last.current?.signature !== signature)
        last.current = { signature, key: crypto.randomUUID() };
      return execute<{ id: number }>(action, input, last.current.key);
    },
    onSuccess() {
      last.current = undefined;
      void client.invalidateQueries({ queryKey: scope });
    },
  });
}

export const agentVersion = (agent: Agent) => agent.ref.split("@").at(-1);
