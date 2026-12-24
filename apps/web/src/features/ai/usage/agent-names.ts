import { useTranslation } from "react-i18next";
import type { AiUsageGetOutput } from "@/api/generated/capability-ai-config";
import type { UsageBucket } from "./charts";

// Labels are resolved by the usage capability for this exact identity and
// published version. The workbench catalog contains only today's choices.
type Label = Pick<AiUsageGetOutput, "agentName" | "agentNameStatus"> &
  Pick<
    UsageBucket,
    "agentCount" | "versionCount" | "unattributedRequests" | "directRequests"
  >;

export function useUsageAgentLabel() {
  const { t } = useTranslation("ai");
  return (row: Label) => {
    const {
      agentName,
      agentNameStatus,
      agentCount,
      versionCount,
      directRequests,
      unattributedRequests,
    } = row;
    const parts: string[] = [];
    if (agentNameStatus === "multiple") {
      parts.push(
        agentCount === 1
          ? t("usage.oneAgent")
          : t("usage.multipleAgents", { count: agentCount }),
      );
    } else if (agentNameStatus === "published" && agentName) {
      parts.push(agentName);
    } else if (agentNameStatus && agentNameStatus !== "published") {
      parts.push(t(`usage.agentNames.${agentNameStatus}`));
    } else {
      parts.push(t("usage.agentNames.unrecorded"));
    }
    if (versionCount && versionCount > 1 && agentCount === 1)
      parts.push(t("usage.multipleVersions", { count: versionCount }));
    if (directRequests && agentNameStatus !== "direct")
      parts.push(t("usage.directRequests", { count: directRequests }));
    if (unattributedRequests && agentCount)
      parts.push(
        t("usage.unattributedRequests", { count: unattributedRequests }),
      );
    return parts.join(" · ");
  };
}
