import { useCursorQuery } from "./use-cursor-query";
import { CursorTable, CursorControls } from "./cursor-table";
import { useState } from "react";
import { X } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { IdentityAgentDelegationListOutput } from "@/api/generated/capability-identity";
import { agentDelegationList, agentDelegationRevoke } from "@/lib/capabilities";
import { SecurityConfirm } from "./security-confirm";
import { RowActions, ShortDate, type AdminColumn } from "./shared";

type Delegation = IdentityAgentDelegationListOutput["items"][number];

export function AgentDelegations({
  queryKey,
}: {
  queryKey: readonly unknown[];
}) {
  const { t } = useTranslation();
  const [after, setAfter] = useState("");
  const [selected, setSelected] = useState<Delegation>();
  const grants = useCursorQuery(
    [...queryKey, "agent-delegations", after],
    (signal) => agentDelegationList(after ? { after } : {}, signal),
  );
  if (selected && grants.isError) setSelected(undefined);
  const columns: AdminColumn<Delegation>[] = [
    {
      id: "agent",
      header: t("admin:delegations.agent"),
      cell: (row) => row.agentAccountId,
    },
    {
      id: "capability",
      header: t("admin:machine.capabilities"),
      cell: (row) => [row.capability, ...row.additionalCapabilities].join(", "),
    },
    {
      id: "resource",
      header: t("admin:delegations.resource"),
      cell: (row) => row.resourceId,
    },
    {
      id: "remaining",
      header: t("admin:delegations.remaining"),
      cell: (row) => row.remainingUses,
    },
    {
      id: "expires",
      header: t("admin:security.expires"),
      cell: (row) => <ShortDate value={row.expiresAt} />,
    },
    {
      id: "actions",
      className: "actions-column",
      header: t("admin:fields.actions"),
      cell: (row) =>
        row.revokedAt ? (
          <ShortDate value={row.revokedAt} />
        ) : (
          <RowActions
            actions={[
              {
                label: t("admin:delegations.revoke"),
                icon: <X />,
                danger: true,
                onClick: () => setSelected(row),
              },
            ]}
          />
        ),
    },
  ];
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <CursorTable
        query={grants}
        rows={grants.data?.data.items}
        columns={columns}
      />
      <CursorControls
        query={grants}
        cursor={after}
        next={grants.data?.data.nextAfter}
        onChange={setAfter}
      />
      {selected && (
        <SecurityConfirm
          title={t("admin:delegations.revoke")}
          description={t("admin:delegations.revokeHelp", {
            capability: selected.capability,
          })}
          onClose={() => setSelected(undefined)}
          onConfirm={async (password, key, signal) => {
            await agentDelegationRevoke(
              { id: selected.id, password },
              key,
              signal,
            );
            if (!signal.aborted) void grants.refetch();
          }}
        />
      )}
    </div>
  );
}
