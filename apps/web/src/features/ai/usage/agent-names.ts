import { useMemo } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { aiStatus } from "@/api/generated/baseline";
import type {
  AiConfigReadInput,
  AiConfigReadOutput,
} from "@/api/generated/capability-ai-config";
import { useSession } from "@/features/identity/auth";
import { runtimeRead } from "@/lib/capabilities";
import { useAiKey } from "../shared";

export function useUsageAgentNames(enabled: boolean) {
  const session = useSession();
  const queryKey = useAiKey(
    "usage-agent-names",
    session.actingOrganizationId ?? 0,
    session.authorizationVersion ?? "",
  );
  // The workbench already returns display names for published Agents. Use
  // that projection only to label records returned by the usage capabilities.
  const canReadWorkbench =
    enabled && session.permissions.includes("assistant:use");
  const workbench = useQuery({
    queryKey: [...queryKey, "workbench"],
    enabled: canReadWorkbench,
    queryFn: async ({ signal }) => {
      const result = await aiStatus({ signal });
      return result.status === 200 ? (result.data.agents ?? []) : [];
    },
    retry: false,
    staleTime: 60_000,
  });
  const canReadSettings =
    enabled &&
    session.permissions.includes("ai.config.read") &&
    (!canReadWorkbench || workbench.isError || workbench.data?.length === 0);
  const settings = useQuery({
    queryKey: [...queryKey, "settings"],
    enabled: canReadSettings,
    queryFn: async ({ signal }) => {
      // Search returns a bounded name and version projection. The settings
      // capability independently enforces tenant-wide read authorization.
      const input: AiConfigReadInput = { agentSearch: {} };
      const result = (await runtimeRead(
        "ai.config.read",
        input,
        signal,
      )) as AiConfigReadOutput;
      return result.agentOptions ?? [];
    },
    retry: false,
    staleTime: 60_000,
  });
  const options = canReadSettings
    ? settings.data
    : canReadWorkbench
      ? workbench.data
      : undefined;
  const names = useMemo(() => {
    const latest = new Map<string, NonNullable<typeof options>[number]>();
    for (const agent of options ?? []) {
      const suffix = `@${agent.version}`;
      if (!agent.ref.endsWith(suffix)) continue;
      const id = agent.ref.slice(0, -suffix.length);
      if (id && agent.version > (latest.get(id)?.version ?? 0)) {
        latest.set(id, agent);
      }
    }
    return latest;
  }, [options]);
  return {
    nameFor: (id: string) => {
      const agent = names.get(id);
      const name = agent?.name.trim();
      return name && name !== id && name !== agent?.ref ? name : undefined;
    },
    isLoading: canReadSettings
      ? settings.isLoading
      : canReadWorkbench && workbench.isLoading,
    isError: canReadSettings
      ? settings.isError
      : canReadWorkbench && workbench.isError,
  };
}

export function useUsageAgentLabel(enabled = true) {
  const { t } = useTranslation("ai");
  const names = useUsageAgentNames(enabled);
  return (id?: string) => {
    if (!id) return t("usage.unattributed");
    return (
      names.nameFor(id) ??
      t(names.isLoading ? "usage.loading" : "usage.agentNameUnavailable")
    );
  };
}
