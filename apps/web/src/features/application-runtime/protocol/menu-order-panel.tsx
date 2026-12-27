import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowDown, ArrowUp, Check, ListOrdered } from "lucide-react";
import { Button } from "@/components/ui/button";
import { isConsoleMenuRoute } from "@/features/identity/console-menu-visibility";
import { Loading } from "@/components/shared/feedback";
import { runtimeNavigationQueryKey } from "../catalog";
import type { ComponentRendererProps } from "./component-registry";

type MenuRow = {
  key: string;
  applicationId: string;
  applicationLabelKey: string;
  labelKey: string;
  route: string;
  sort?: number;
};

// Saving persists the display order for the sidebar.
export function MenuOrderPanel({
  data,
  readOnly,
  props,
  emit,
}: ComponentRendererProps) {
  const { t } = useTranslation("governance");
  const queryClient = useQueryClient();
  const rows = useMemo<MenuRow[]>(() => {
    if (!Array.isArray(data)) return [];
    return data.filter(
      (row): row is MenuRow => isMenuRow(row) && isConsoleMenuRoute(row.route),
    );
  }, [data]);
  const [draft, setDraft] = useState<string[] | null>(null);
  const [pending, setPending] = useState(false);
  const [saved, setSaved] = useState(false);
  const items = useMemo(() => applyDraft(rows, draft), [rows, draft]);
  if (data == null) return <Loading />;
  if (!rows.length) return <p className="muted-text">{t("menusEmpty")}</p>;

  const move = (index: number, delta: number) => {
    if (readOnly || pending) return;
    const target = index + delta;
    if (target < 0 || target >= items.length) return;
    const keys = items.map((item) => item.key);
    [keys[index], keys[target]] = [keys[target], keys[index]];
    setDraft(keys);
    setSaved(false);
  };
  const save = async () => {
    if (readOnly || pending || !draft) return;
    setPending(true);
    setSaved(false);
    try {
      const orders = items.map((item, index) => ({
        key: item.key,
        sort: index + 1,
      }));
      if ((await emit("save", { orders })) === true) {
        setSaved(true);
        await Promise.all([
          emit("saved"),
          queryClient.invalidateQueries({
            queryKey: runtimeNavigationQueryKey,
          }),
        ]);
        setDraft(null);
      }
    } finally {
      setPending(false);
    }
  };
  const dirty =
    draft !== null &&
    (draft.length !== rows.length ||
      draft.some((key, index) => key !== rows[index]?.key));

  return (
    <div className="menu-order-panel">
      <ol className="menu-order-list">
        {items.map((item, index) => (
          <li key={item.key} className="menu-order-row">
            <span className="menu-order-position">
              <ListOrdered size={14} aria-hidden />
              {item.sort
                ? t("menusOrdered", { sort: item.sort })
                : t("menusDefault")}
            </span>
            <span className="menu-order-label">
              <strong>{t(item.labelKey)}</strong>
              <small>{t(item.applicationLabelKey)}</small>
            </span>
            <span className="menu-order-actions">
              <Button
                type="button"
                variant="outline"
                size="icon-sm"
                disabled={readOnly || pending || index === 0}
                onClick={() => move(index, -1)}
                aria-label={t("menusMoveUp")}
              >
                <ArrowUp size={14} aria-hidden />
              </Button>
              <Button
                type="button"
                variant="outline"
                size="icon-sm"
                disabled={readOnly || pending || index === items.length - 1}
                onClick={() => move(index, 1)}
                aria-label={t("menusMoveDown")}
              >
                <ArrowDown size={14} aria-hidden />
              </Button>
            </span>
          </li>
        ))}
      </ol>
      <div className="menu-order-footer">
        <Button
          type="button"
          disabled={readOnly || pending || !dirty}
          onClick={() => void save()}
        >
          <Check size={15} aria-hidden />
          {String(props.saveLabelKey ? t(String(props.saveLabelKey)) : "")}
        </Button>
        {saved && (
          <p className="muted-text" role="status">
            {t("menusSaved")}
          </p>
        )}
      </div>
    </div>
  );
}

function isMenuRow(value: unknown): value is MenuRow {
  return (
    typeof value === "object" &&
    value !== null &&
    typeof (value as MenuRow).key === "string" &&
    typeof (value as MenuRow).labelKey === "string"
  );
}

function applyDraft(rows: MenuRow[], draft: string[] | null): MenuRow[] {
  if (!draft) return rows;
  const byKey = new Map(rows.map((row) => [row.key, row]));
  const ordered = draft
    .map((key) => byKey.get(key))
    .filter((row): row is MenuRow => Boolean(row));
  const orderedKeys = new Set(draft);
  for (const row of rows) {
    if (!orderedKeys.has(row.key)) ordered.push(row);
  }
  return ordered;
}
