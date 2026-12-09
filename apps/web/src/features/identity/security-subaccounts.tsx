import { useState } from "react";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { KeyRound, Pencil, Plus, Power } from "lucide-react";
import type { IAMSubaccount } from "@/api/types";
import { Button } from "@/components/ui/button";
import { TablePanelComponent } from "@/features/application-runtime/protocol/admin-workbench";
import type { ComponentRendererProps } from "@/features/application-runtime/protocol/component-registry";
import {
  iamSubaccountEligible,
  iamSubaccountList,
  iamSubaccountSetStatus,
} from "@/lib/capabilities";
import { ErrorBanner, Loading, RowActions } from "./shared";
import { SubaccountConfirm, SubaccountEditor } from "./subaccount-forms";

import { SubaccountKeys } from "./subaccount-keys";

type AccountEditor = { account?: IAMSubaccount };
const label = "admin:subaccounts";

export function SecuritySubaccounts({
  renderer,
  queryKey,
}: {
  renderer: ComponentRendererProps;
  queryKey: readonly unknown[];
}) {
  const { t } = useTranslation();
  const [selectedID, setSelectedID] = useState<string>();
  const [editor, setEditor] = useState<AccountEditor>();
  const [changeStatus, setChangeStatus] = useState<IAMSubaccount>();
  const list = useInfiniteQuery({
    queryKey: [...queryKey, "subaccounts"],
    queryFn: ({ pageParam, signal }) => iamSubaccountList(pageParam, signal),
    getNextPageParam: (page) => page.data.after,
    initialPageParam: undefined as string | undefined,
  });
  const eligible = useQuery({
    queryKey: [...queryKey, "subaccount-eligible"],
    queryFn: ({ signal }) => iamSubaccountEligible(signal),
    enabled: !!editor,
  });
  if (list.isPending) return <Loading />;
  if (list.error && !list.data)
    return (
      <ErrorBanner error={list.error} onRetry={() => void list.refetch()} />
    );
  const accounts = list.data?.pages.flatMap((page) => page.data.items) ?? [];
  const selected = accounts.find(({ id }) => id === selectedID);
  const refresh = () => {
    void list.refetch();
  };

  return (
    <div className="flex min-w-0 flex-col gap-4">
      {selected ? (
        <SubaccountKeys
          key={selected.id}
          account={selected}
          renderer={renderer}
          queryKey={queryKey}
          onBack={() => setSelectedID(undefined)}
          onChanged={refresh}
        />
      ) : (
        <>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <p className="text-sm text-muted-foreground">
              {t(`${label}.scopeHelp`)}
            </p>
            <Button onClick={() => setEditor({})}>
              <Plus /> {t(`${label}.create`)}
            </Button>
          </div>
          {accounts.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t(`${label}.empty`)}
            </p>
          ) : (
            <TablePanelComponent
              {...renderer}
              data={accounts.map((account) => ({
                ...account,
                publicId: account.id,
                modeLabel: t(
                  account.mode === "inherit"
                    ? `${label}.inherit`
                    : `${label}.selected`,
                ),
                statusLabel: t(
                  account.status === "active"
                    ? `${label}.active`
                    : `${label}.disabled`,
                ),
              }))}
              props={{
                keyField: "publicId",
                searchFields: ["name"],
                columns: [
                  { name: "name", labelKey: `${label}.name` },
                  { name: "modeLabel", labelKey: `${label}.mode` },
                  { name: "statusLabel", labelKey: `${label}.status` },
                  { name: "activeKeys", labelKey: `${label}.activeKeys` },
                  {
                    name: "lastUsedAt",
                    labelKey: `${label}.lastUsedAt`,
                    display: "date",
                  },
                ],
              }}
              renderRowActions={(row) => {
                const account = accounts.find(({ id }) => id === row.publicId);
                if (!account) return null;
                return (
                  <div className="flex items-center gap-2">
                    <Button
                      variant="outline"
                      size="sm"
                      onClick={() => setSelectedID(account.id)}
                    >
                      <KeyRound /> {t(`${label}.manageKeys`)}
                    </Button>
                    <RowActions
                      actions={[
                        {
                          label: t(`${label}.edit`),
                          icon: <Pencil />,
                          onClick: () => setEditor({ account }),
                        },
                        {
                          label: t(
                            account.status === "active"
                              ? `${label}.disable`
                              : `${label}.enable`,
                          ),
                          icon: <Power />,
                          danger: account.status === "active",
                          onClick: () => setChangeStatus(account),
                        },
                      ]}
                    />
                  </div>
                );
              }}
            />
          )}
          {!!list.error && <ErrorBanner error={list.error} onRetry={refresh} />}
          {list.hasNextPage && (
            <Button
              variant="outline"
              disabled={list.isFetchingNextPage}
              onClick={() => void list.fetchNextPage()}
            >
              <Plus /> {t(`${label}.more`)}
            </Button>
          )}
        </>
      )}
      {editor &&
        (eligible.error ? (
          <ErrorBanner
            error={eligible.error}
            onRetry={() => void eligible.refetch()}
          />
        ) : eligible.data ? (
          <SubaccountEditor
            account={editor.account}
            eligible={eligible.data.data.items}
            onClose={() => setEditor(undefined)}
            onSaved={() => {
              setEditor(undefined);
              refresh();
            }}
          />
        ) : (
          <Loading />
        ))}
      {changeStatus && (
        <SubaccountConfirm
          title={t(
            changeStatus.status === "active"
              ? `${label}.disable`
              : `${label}.enable`,
          )}
          description={t(
            changeStatus.status === "active"
              ? `${label}.disableHelp`
              : `${label}.enableHelp`,
          )}
          onClose={() => setChangeStatus(undefined)}
          onConfirm={(key, signal) =>
            iamSubaccountSetStatus(
              changeStatus.id,
              changeStatus.status === "active" ? "disabled" : "active",
              key,
              signal,
            )
          }
          onSaved={() => {
            setChangeStatus(undefined);
            refresh();
          }}
        />
      )}
    </div>
  );
}
