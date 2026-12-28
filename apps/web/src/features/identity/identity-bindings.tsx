import { useCursorQuery } from "./use-cursor-query";
import { CursorTable, CursorControls } from "./cursor-table";
import { useState } from "react";
import { Check, Pause, Unlink } from "lucide-react";
import { useTranslation } from "react-i18next";
import type { IdentityBindingListOutput } from "@/api/generated/capability-identity";
import { identityBindingChange, identityBindingList } from "@/lib/capabilities";
import { IAMDecisionDialog } from "./iam-decision-dialog";
import { RowActions, ShortDate, type AdminColumn } from "./shared";

type Binding = IdentityBindingListOutput["items"][number];
type Action = "approve" | "suspend" | "remove";

export function IdentityBindings({
  queryKey,
}: {
  queryKey: readonly unknown[];
}) {
  const { t } = useTranslation();
  const [after, setAfter] = useState("");
  const [selected, setSelected] = useState<{ id: string; action: Action }>();
  const bindings = useCursorQuery([...queryKey, after], (signal) =>
    identityBindingList(after ? { after } : {}, signal),
  );
  if (selected && bindings.isError) setSelected(undefined);
  const actions = {
    approve: { label: t("admin:bindings.approve"), icon: <Check /> },
    suspend: { label: t("admin:bindings.suspend"), icon: <Pause /> },
    remove: { label: t("admin:bindings.remove"), icon: <Unlink /> },
  };
  const statuses: Record<string, string> = {
    pending: t("admin:review.pending"),
    active: t("admin:status.active"),
    suspended: t("admin:bindings.suspended"),
    expired: t("admin:externalReview.expired"),
    revoked: t("admin:review.revoked"),
  };
  const columns: AdminColumn<Binding>[] = [
    {
      id: "identity",
      header: t("entity:identity_binding.label"),
      cell: (row) => `${row.identityType}@${row.identityVersion}`,
    },
    {
      id: "entity",
      header: t("admin:bindings.reference"),
      cell: (row) => row.entityId,
    },
    {
      id: "principal",
      header: t("admin:review.principal"),
      cell: (row) => row.principalId,
    },
    {
      id: "verification",
      header: t("admin:bindings.verification"),
      cell: (row) => row.verificationLevel,
    },
    {
      id: "expires",
      header: t("admin:security.expires"),
      cell: (row) => <ShortDate value={row.validUntil} />,
    },
    {
      id: "status",
      header: t("admin:review.status"),
      cell: (row) => statuses[row.status] ?? row.status,
    },
    {
      id: "actions",
      className: "actions-column",
      header: t("admin:fields.actions"),
      cell: (row) => {
        if (row.status === "revoked") return null;
        const allowed: Action[] = ["remove"];
        if (row.status === "active") allowed.unshift("suspend");
        if (row.status === "pending") allowed.unshift("approve");
        return (
          <RowActions
            actions={allowed.map((action) => ({
              ...actions[action],
              danger: action === "remove",
              onClick: () => setSelected({ id: row.id, action }),
            }))}
          />
        );
      },
    },
  ];
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <CursorTable
        query={bindings}
        rows={bindings.data?.data.items}
        columns={columns}
      />
      <CursorControls
        query={bindings}
        cursor={after}
        next={bindings.data?.data.nextAfter}
        onChange={setAfter}
      />
      {selected && (
        <IAMDecisionDialog
          title={actions[selected.action].label}
          description={t("admin:bindings.reasonHelp")}
          onConfirm={(reason, key, signal) =>
            identityBindingChange(
              selected.action,
              { id: selected.id, reason },
              key,
              signal,
            )
          }
          onClose={() => setSelected(undefined)}
          onSaved={() => {
            setSelected(undefined);
            void bindings.refetch();
          }}
        />
      )}
    </div>
  );
}
