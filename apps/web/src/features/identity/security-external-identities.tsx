import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { TablePanelComponent } from "@/features/application-runtime/protocol/admin-workbench";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import { ErrorBanner, Loading, RowActions } from "./shared";
import { SecurityConfirm } from "./security-confirm";
import { Unlink } from "lucide-react";
import {
  externalIdentityList,
  externalIdentityUnlink,
} from "@/lib/capabilities";
import { FederationProviders } from "./federation-providers";
import { ExternalIdentityReviews } from "./external-identity-reviews";

export function SecurityExternalIdentities({
  renderer,
  queryKey,
}: {
  renderer: ComponentRendererProps;
  queryKey: readonly unknown[];
}) {
  const { t } = useTranslation();
  const linked = useQuery({
    queryKey: [...queryKey, "external"],
    queryFn: externalIdentityList,
    retry: false,
  });
  const [selected, setSelected] = useState<{ id: string; provider: string }>();
  if (linked.isPending) return <Loading />;
  if (linked.error)
    return (
      <ErrorBanner error={linked.error} onRetry={() => void linked.refetch()} />
    );
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <p className="text-sm text-muted-foreground">
        {t("admin:security.externalHelp")}
      </p>
      <FederationProviders purpose="link" />
      <TablePanelComponent
        {...renderer}
        data={linked.data?.data.items.map((item) => ({
          ...item,
          publicId: item.id,
        }))}
        props={{
          keyField: "publicId",
          searchFields: ["providerId"],
          columns: [
            { name: "providerId", labelKey: "admin:security.provider" },
            {
              name: "linkedAt",
              labelKey: "admin:security.linkedAt",
              display: "date",
            },
            {
              name: "revokedAt",
              labelKey: "admin:security.revokedAt",
              display: "date",
            },
          ],
        }}
        renderRowActions={(row) =>
          row.revokedAt ? null : (
            <RowActions
              actions={[
                {
                  label: t("admin:security.unlink"),
                  icon: <Unlink />,
                  danger: true,
                  onClick: () =>
                    setSelected({
                      id: String(row.publicId),
                      provider: String(row.providerId),
                    }),
                },
              ]}
            />
          )
        }
      />
      <ExternalIdentityReviews
        key={JSON.stringify(queryKey)}
        queryKey={queryKey}
      />
      {selected && (
        <SecurityConfirm
          title={t("admin:security.unlink")}
          description={t("admin:security.unlinkHelp", {
            provider: selected.provider,
          })}
          onClose={() => setSelected(undefined)}
          onConfirm={async (password, key, signal) => {
            await externalIdentityUnlink(
              { id: selected.id, password },
              key,
              signal,
            );
            if (!signal.aborted) await linked.refetch();
          }}
        />
      )}
    </div>
  );
}
