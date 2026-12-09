import { useState } from "react";
import { useInfiniteQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { ArrowLeft, Ban, History, Plus } from "lucide-react";
import type { IAMSubaccount } from "@/api/types";
import { Button, buttonVariants } from "@/components/ui/button";
import { TablePanelComponent } from "@/features/application-runtime/protocol/admin-workbench";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import {
  iamSubaccountKeyList,
  iamSubaccountKeyRevoke,
} from "@/lib/capabilities";
import { formatDate } from "@/lib/format";
import { ErrorBanner, Loading, RowActions } from "./shared";
import { SubaccountConfirm, SubaccountKeyEditor } from "./subaccount-forms";

const label = "admin:subaccounts";

export function SubaccountKeys({
  account,
  renderer,
  queryKey,
  onBack,
  onChanged,
}: {
  account: IAMSubaccount;
  renderer: ComponentRendererProps;
  queryKey: readonly unknown[];
  onBack: () => void;
  onChanged: () => void;
}) {
  const { t, i18n } = useTranslation();
  const [register, setRegister] = useState(false);
  const [revoke, setRevoke] = useState<string>();
  const keys = useInfiniteQuery({
    queryKey: [...queryKey, "subaccount-keys", account.id],
    queryFn: ({ pageParam, signal }) =>
      iamSubaccountKeyList(account.id, pageParam, signal),
    getNextPageParam: (page) => page.data.after,
    initialPageParam: undefined as string | undefined,
  });
  const items = keys.data?.pages.flatMap((page) => page.data.items) ?? [];
  const refresh = () => {
    void keys.refetch();
    onChanged();
  };
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="flex flex-wrap items-center gap-2">
        <Button variant="outline" onClick={onBack}>
          <ArrowLeft /> {t(`${label}.back`)}
        </Button>
        <Button onClick={() => setRegister(true)}>
          <Plus /> {t(`${label}.addKey`)}
        </Button>
        <Link
          className={buttonVariants({ variant: "outline" })}
          to={`?tab=audit&subaccountAudit=${account.id}`}
        >
          <History /> {t(`${label}.audit`)}
        </Link>
      </div>
      <div>
        <h2 className="text-lg font-semibold">{account.name}</h2>
        <p className="break-all text-sm text-muted-foreground">
          {t(`${label}.subaccountId`, { id: account.id })}
        </p>
        {account.mode === "selected" && (
          <p className="break-words text-sm text-muted-foreground">
            {t(`${label}.selectedSummary`, {
              count: account.capabilities.length,
            })}
          </p>
        )}
      </div>
      {keys.isPending && <Loading />}
      {!!keys.error && (
        <ErrorBanner error={keys.error} onRetry={() => void keys.refetch()} />
      )}
      {keys.isSuccess && items.length === 0 && (
        <p className="text-sm text-muted-foreground">{t(`${label}.noKeys`)}</p>
      )}
      {items.length > 0 && (
        <p className="text-sm text-muted-foreground">
          {t(`${label}.signingKeyHelp`)}
        </p>
      )}
      {items.length > 0 && (
        <TablePanelComponent
          {...renderer}
          data={items.map((key) => ({
            ...key,
            publicId: key.id,
            expiryLabel: key.expiresAt
              ? formatDate(
                  key.expiresAt,
                  i18n.language,
                  Intl.DateTimeFormat().resolvedOptions().timeZone,
                )
              : t(`${label}.neverExpires`),
            statusLabel:
              key.status === "revoked"
                ? t(`${label}.revoked`)
                : key.status === "expired"
                  ? t(`${label}.expired`)
                  : t(`${label}.active`),
          }))}
          props={{
            keyField: "publicId",
            searchFields: ["source", "fingerprint"],
            columns: [
              { name: "source", labelKey: `${label}.source` },
              { name: "publicId", labelKey: `${label}.keyId` },
              { name: "fingerprint", labelKey: `${label}.fingerprint` },
              { name: "statusLabel", labelKey: `${label}.status` },
              { name: "expiryLabel", labelKey: `${label}.expiresAt` },
            ],
          }}
          renderRowActions={(row) =>
            row.status === "revoked" ? null : (
              <RowActions
                actions={[
                  {
                    label: t(`${label}.revoke`),
                    icon: <Ban />,
                    danger: true,
                    onClick: () => setRevoke(String(row.publicId)),
                  },
                ]}
              />
            )
          }
        />
      )}
      {keys.hasNextPage && (
        <Button
          variant="outline"
          disabled={keys.isFetchingNextPage}
          onClick={() => void keys.fetchNextPage()}
        >
          <Plus /> {t(`${label}.more`)}
        </Button>
      )}
      {register && (
        <SubaccountKeyEditor
          id={account.id}
          onClose={() => setRegister(false)}
          onSaved={() => {
            setRegister(false);
            refresh();
          }}
        />
      )}
      {revoke && (
        <SubaccountConfirm
          title={t(`${label}.revoke`)}
          description={t(`${label}.revokeHelp`)}
          onClose={() => setRevoke(undefined)}
          onConfirm={(key, signal) =>
            iamSubaccountKeyRevoke(account.id, revoke, key, signal)
          }
          onSaved={() => {
            setRevoke(undefined);
            refresh();
          }}
        />
      )}
    </div>
  );
}
