import { useTranslation } from "react-i18next";
import { agentVersion, type Agent } from "./workspace-api";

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
