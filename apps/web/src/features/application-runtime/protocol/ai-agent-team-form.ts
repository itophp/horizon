import { useForm } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import type {
  AiConfigAgentPublishInput,
  AiConfigReadOutput,
} from "@/api/generated/capability-ai-config";

export type Agent = NonNullable<AiConfigReadOutput["agents"]>[number];
type Team = Pick<
  AiConfigAgentPublishInput,
  "collaboration" | "tokenBudget" | "subAgents"
>;
export type Draft = {
  mode: "solo" | NonNullable<Team["collaboration"]>;
  members: NonNullable<Team["subAgents"]>;
  budget: string;
};

export function useAgentTeam(agent?: Agent) {
  return useForm<Draft>({
    defaultValues: {
      mode: agent?.collaboration ?? "solo",
      members: agent?.subAgents ?? [],
      budget: agent?.tokenBudget?.toString() ?? "",
    },
  });
}

export function teamInput({ mode, members, budget }: Draft): Team | string {
  if (mode === "solo") return {};
  if (!members.length) return "team.required";
  if (members.some(({ description }) => !description.trim()))
    return "team.missingTask";
  const tokens = z.coerce.number().int().positive().safeParse(budget);
  if (budget && !tokens.success) return "team.invalidBudget";
  return {
    collaboration: mode,
    subAgents: members.map(({ ref, description, dependsOn, allowWrites }) => ({
      ref,
      description: description.trim(),
      ...(allowWrites ? { allowWrites: true } : {}),
      ...(mode === "workflow" && dependsOn?.length ? { dependsOn } : {}),
    })),
    ...(tokens.success ? { tokenBudget: tokens.data } : {}),
  };
}

export function useTeamLabels(agents: Agent[]) {
  const { t } = useTranslation("governance");
  const versions = new Map(
    agents.map((agent) => [agent.id + "@" + agent.version, agent]),
  );
  function label(ref: string) {
    const agent = versions.get(ref);
    return agent
      ? t("aiSettings.agents.namedVersion", {
          name:
            agent.name && agent.name !== agent.id
              ? agent.name
              : t("aiSettings.agents.unnamed"),
          version: agent.version,
        })
      : t("aiSettings.agents.unavailableAgent");
  }
  return { versions, label };
}

// A new edge is only available if it cannot complete a cycle.
export function descendants(members: Draft["members"], ref: string) {
  const blocked = new Set([ref]);
  for (const current of blocked) {
    for (const candidate of members) {
      if (candidate.dependsOn?.includes(current)) blocked.add(candidate.ref);
    }
  }
  return blocked;
}
