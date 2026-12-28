import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { TablePanelComponent } from "@/features/application-runtime/protocol/admin-workbench";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { ErrorBanner, Loading, RowActions } from "./shared";
import { SecurityConfirm } from "./security-confirm";
import { LogOut, RefreshCw } from "lucide-react";
import {
  identitySessions,
  identitySessionReauthenticate,
  identitySessionRevoke,
} from "@/lib/capabilities";
import { useAuth } from "./auth";

export function SecurityDevices({
  renderer,
  queryKey,
}: {
  renderer: ComponentRendererProps;
  queryKey: readonly unknown[];
}) {
  const { t } = useTranslation();
  const { renewSession } = useAuth();
  const [renewing, setRenewing] = useState(false);
  const sessions = useQuery({
    queryKey: [...queryKey, "devices"],
    queryFn: identitySessions,
    retry: false,
  });
  const [selected, setSelected] = useState<{ id: string; device: string }>();
  if (sessions.isPending) return <Loading />;
  if (sessions.error)
    return (
      <ErrorBanner
        error={sessions.error}
        onRetry={() => void sessions.refetch()}
      />
    );
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <p className="text-sm text-muted-foreground">
        {t("admin:security.devicesHelp")}
      </p>
      <TablePanelComponent
        {...renderer}
        data={sessions.data?.data.items.map((item) => ({
          ...item,
          publicId: item.id,
        }))}
        props={{
          keyField: "publicId",
          searchFields: ["device", "tenantId"],
          columns: [
            { name: "device", labelKey: "admin:security.device" },
            { name: "tenantId", labelKey: "admin:security.tenant" },
            {
              name: "current",
              labelKey: "admin:security.current",
              display: "yesno",
            },
            {
              name: "lastSeenAt",
              labelKey: "admin:security.lastSeen",
              display: "date",
            },
            {
              name: "expiresAt",
              labelKey: "admin:security.expires",
              display: "date",
            },
          ],
        }}
        renderRowActions={(row) =>
          row.current === true ? (
            renewSession && (
              <RowActions
                actions={[
                  {
                    label: t("admin:security.renewSession"),
                    icon: <RefreshCw />,
                    onClick: () => setRenewing(true),
                  },
                ]}
              />
            )
          ) : (
            <RowActions
              actions={[
                {
                  label: t("admin:security.revokeDevice"),
                  icon: <LogOut />,
                  danger: true,
                  onClick: () =>
                    setSelected({
                      id: String(row.publicId),
                      device: String(row.device),
                    }),
                },
              ]}
            />
          )
        }
      />
      {renewing && renewSession && (
        <SecurityConfirm
          title={t("admin:security.renewSession")}
          description={t("admin:security.renewSessionHelp")}
          showFactor
          onClose={() => setRenewing(false)}
          onConfirm={async (password, _key, signal, factor) => {
            await renewSession(
              { password, factor: factor || undefined },
              signal,
            );
            if (!signal.aborted) await sessions.refetch();
          }}
        />
      )}
      {selected && (
        <RevokeDeviceDialog
          selected={selected}
          onClose={() => setSelected(undefined)}
          onSaved={() => sessions.refetch()}
        />
      )}
    </div>
  );
}

export function RevokeDeviceDialog({
  selected,
  onClose,
  onSaved,
  handoff,
}: {
  selected: { id: string; device: string };
  onClose: () => void;
  onSaved: () => Promise<unknown>;
  handoff?: { handoffRef: string; handoffRevision: number };
}) {
  const { t } = useTranslation();
  return (
    <SecurityConfirm
      title={t("admin:security.revokeDevice")}
      description={t("admin:security.revokeDeviceHelp", {
        device: selected.device,
      })}
      onClose={onClose}
      onConfirm={async (password, key, signal) => {
        const proof = await identitySessionReauthenticate(
          { id: selected.id, password },
          key + ":reauth",
          signal,
        );
        if (signal.aborted) return;
        await identitySessionRevoke(
          { ...handoff, id: selected.id, proof: proof.data.proof },
          key + ":revoke",
          signal,
        );
        if (!signal.aborted) await onSaved();
      }}
    />
  );
}
