import { useContext, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import { Check, Undo2 } from "lucide-react";
import { MenuPlacementRows } from "./menu-placement-rows";
import { Button } from "@/components/ui/button";
import { useSession } from "@/features/identity/auth";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { isTransientQueryError } from "@/lib/query-state";
import { runtimeNavigationQueryKey, useRuntimeNavigation } from "../catalog";
import { ProtocolRuntimeContext } from "./runtime-context";
import { runtimeIdentity } from "./runtime-invalidation";
import type { ComponentRendererProps } from "./component-registry";
import { MenuPlacementDialog } from "./menu-placement-dialog";
import {
  placementChanges,
  updateGroup,
  type MenuRow,
  type PlacementEdit,
} from "./menu-placement-model";

export function MenuPlacementPanel({
  data,
  emit,
  readOnly,
}: ComponentRendererProps) {
  const { t } = useTranslation("runtime");
  const runtime = useContext(ProtocolRuntimeContext);
  if (readOnly && !runtime?.invocation)
    return <p className="muted-text">{t("design.previewHint")}</p>;
  // The bound management provider is available only with navigation.menu.read.
  if (!Array.isArray(data)) return <Loading />;
  return <AuthorizedMenuEditor emit={emit} readOnly={readOnly} />;
}

function AuthorizedMenuEditor({
  emit,
  readOnly,
}: Pick<ComponentRendererProps, "emit" | "readOnly">) {
  const session = useSession();
  const catalog = useRuntimeNavigation(session);
  // The route reports transient catalog failures and offers retry. Keep the
  // tenant's current edits in place, but require a fresh revision to save.
  if (catalog.error && (!catalog.data || !isTransientQueryError(catalog.error)))
    return (
      <ErrorBanner
        error={catalog.error}
        onRetry={() => void catalog.refetch()}
      />
    );
  if (!catalog.data?.revision) return <Loading />;
  const menus = catalog.data.items.filter(
    (item): item is MenuRow => !!item.position,
  );
  return (
    <PlacementEditor
      key={JSON.stringify([
        runtimeIdentity(session),
        menus.map((row) => row.key).sort(),
      ])}
      revision={catalog.data.revision}
      menus={menus}
      writable={session.permissions.includes("navigation.menu.order")}
      refreshFailed={readOnly || catalog.isError}
      emit={emit}
    />
  );
}

type Draft = {
  base: MenuRow[];
  rows: MenuRow[];
  revision: string;
  operationKey: string;
};

function PlacementEditor({
  menus,
  revision,
  writable,
  refreshFailed,
  emit,
}: {
  menus: MenuRow[];
  revision: string;
  writable: boolean;
  refreshFailed: boolean;
  emit: ComponentRendererProps["emit"];
}) {
  const { t } = useTranslation("governance");
  const client = useQueryClient();
  const [draft, setDraft] = useState<Draft>();
  const [edit, setEdit] = useState<PlacementEdit & { revision: string }>();
  const [pending, setPending] = useState(false);
  const [saved, setSaved] = useState(false);
  const rows = draft?.rows ?? menus;
  const patch = useMemo(
    () => draft && placementChanges(draft.base, draft.rows),
    [draft],
  );
  const changes = patch
    ? patch.orders.length + patch.domains.length + patch.groups.length
    : 0;
  const stale =
    (!!draft && draft.revision !== revision) ||
    (!!edit && edit.revision !== revision);
  const disabled = !writable || pending || stale || refreshFailed;
  if (!rows.length) return <p className="muted-text">{t("menusEmpty")}</p>;

  function preview(next: MenuRow[]) {
    if (disabled) return;
    setSaved(false);
    setDraft({
      base: draft?.base ?? menus,
      rows: next,
      revision,
      operationKey: crypto.randomUUID(),
    });
  }
  async function save() {
    if (!draft || !patch || !changes || disabled) return;
    setPending(true);
    try {
      if (
        (await emit("save", {
          ...patch,
          revision: draft.revision,
          operationKey: draft.operationKey,
        })) === true
      ) {
        await Promise.all([
          client.invalidateQueries({ queryKey: runtimeNavigationQueryKey }),
          emit("saved"),
        ]);
        setDraft(undefined);
        setSaved(true);
      }
    } finally {
      setPending(false);
    }
  }
  return (
    <div className="grid gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm text-muted-foreground" role="status">
          {stale
            ? t("placement.conflict")
            : saved
              ? t("placement.saved")
              : changes
                ? t("placement.pending", { count: changes })
                : t("placement.description")}
        </span>
        {writable && (
          <div className="flex gap-2">
            <Button
              type="button"
              variant="outline"
              disabled={pending || (!draft && !stale)}
              onClick={() => {
                setEdit(undefined);
                setDraft(undefined);
              }}
            >
              <Undo2 />
              {t("placement.cancel")}
            </Button>
            <Button
              type="button"
              disabled={disabled || !changes}
              onClick={() => void save()}
            >
              <Check />
              {t("placement.save")}
            </Button>
          </div>
        )}
      </div>
      <MenuPlacementRows
        rows={rows}
        writable={writable}
        disabled={disabled}
        setEdit={(change) => setEdit({ ...change, revision })}
        preview={preview}
      />
      {edit && writable && !pending && !stale && (
        <MenuPlacementDialog
          edit={edit}
          close={() => setEdit(undefined)}
          apply={(target) => {
            if (disabled) return;
            preview(updateGroup(rows, edit, target));
            setEdit(undefined);
          }}
        />
      )}
    </div>
  );
}
