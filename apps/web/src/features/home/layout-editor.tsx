import { ArrowDown, ArrowUp, EyeOff, Plus, RotateCcw } from "lucide-react";
import { useTranslation } from "react-i18next";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import type { HomeLayout, HomeSlot } from "./api";
import { widgetTitle } from "./widget";

type Preview = {
  layout: HomeLayout;
  items: HomeSlot[];
};

function useSizeLabel() {
  const { t } = useTranslation();
  return (size: string) =>
    t(
      size === "half"
        ? "navigation:dashboard.half"
        : "navigation:dashboard.full",
    );
}

export function ProposalChanges({ layout, items }: Preview) {
  const { t, i18n } = useTranslation();
  const sizeLabel = useSizeLabel();
  const describe = (list: HomeSlot[], index: number) =>
    index < 0
      ? t("navigation:dashboard.hidden")
      : t("navigation:dashboard.position", {
          position: index + 1,
          size: sizeLabel(list[index].size),
        });
  return (
    <Card size="sm" className="home-editor" role="status">
      <h3>{t("navigation:dashboard.proposal")}</h3>
      <ul className="home-changes">
        {layout.widgets.map((widget) => {
          const before = layout.items.findIndex(
            (item) => item.key === widget.key,
          );
          const after = items.findIndex((item) => item.key === widget.key);
          if (
            before === after &&
            layout.items[before]?.size === items[after]?.size
          )
            return null;
          return (
            <li key={widget.key}>
              <strong>{widgetTitle(widget, i18n.language)}</strong>
              <span>
                {t("navigation:dashboard.change", {
                  before: describe(layout.items, before),
                  after: describe(items, after),
                })}
              </span>
            </li>
          );
        })}
      </ul>
    </Card>
  );
}

export function LayoutEditor({
  layout,
  items,
  busy,
  onChange,
}: Preview & {
  busy: boolean;
  onChange: (items: HomeSlot[]) => void;
}) {
  const { t, i18n } = useTranslation();
  const sizeLabel = useSizeLabel();
  const available = layout.widgets.filter(
    (widget) => !items.some((item) => item.key === widget.key),
  );

  function move(from: number, to: number) {
    const next = [...items];
    next.splice(to, 0, next.splice(from, 1)[0]);
    onChange(next);
  }

  return (
    <Card size="sm" className="home-editor">
      <div className="home-section-bar">
        <h3>{t("navigation:dashboard.order")}</h3>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={busy}
          onClick={() => onChange(layout.defaults)}
        >
          <RotateCcw aria-hidden /> {t("navigation:dashboard.restore")}
        </Button>
      </div>
      {!!items.length && (
        <ol className="home-editor-list">
          {items.map((item, index) => {
            const widget = layout.widgets.find((w) => w.key === item.key)!;
            const title = widgetTitle(widget, i18n.language);
            const up = t("navigation:dashboard.up", { title });
            const down = t("navigation:dashboard.down", { title });
            const hide = t("navigation:dashboard.hide", { title });
            return (
              <li key={item.key}>
                <span>{title}</span>
                <div className="home-widget-controls">
                  {widget.sizes.length > 1 ? (
                    <ChoiceSelect
                      size="sm"
                      aria-label={t("navigation:dashboard.resize", { title })}
                      disabled={busy}
                      value={item.size}
                      options={widget.sizes.map((size) => ({
                        value: size,
                        label: sizeLabel(size),
                      }))}
                      onChange={(size) =>
                        onChange(
                          items.map((slot) =>
                            slot === item ? { ...slot, size } : slot,
                          ),
                        )
                      }
                    />
                  ) : (
                    <small>{sizeLabel(item.size)}</small>
                  )}
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    title={up}
                    aria-label={up}
                    disabled={busy || !index}
                    onClick={() => move(index, index - 1)}
                  >
                    <ArrowUp aria-hidden />
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    title={down}
                    aria-label={down}
                    disabled={busy || index === items.length - 1}
                    onClick={() => move(index, index + 1)}
                  >
                    <ArrowDown aria-hidden />
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    title={hide}
                    aria-label={hide}
                    disabled={busy}
                    onClick={() =>
                      onChange(items.filter((slot) => slot !== item))
                    }
                  >
                    <EyeOff aria-hidden />
                  </Button>
                </div>
              </li>
            );
          })}
        </ol>
      )}
      {!!available.length && (
        <div className="home-widget-add">
          {available.map((widget) => {
            const title = widgetTitle(widget, i18n.language);
            return (
              <Button
                key={widget.key}
                type="button"
                size="sm"
                variant="outline"
                disabled={busy}
                onClick={() =>
                  onChange([
                    ...items,
                    {
                      key: widget.key,
                      version: widget.version,
                      size: widget.defaultSize,
                    },
                  ])
                }
              >
                <Plus aria-hidden /> {t("navigation:dashboard.add", { title })}
              </Button>
            );
          })}
        </div>
      )}
    </Card>
  );
}
