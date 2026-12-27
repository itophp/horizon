import { ArrowUpRight, RefreshCw } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { Alert } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Empty, EmptyDescription } from "@/components/ui/empty";
import { useMenuCatalog } from "@/features/identity/console-menus";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { recordNavigation } from "@/lib/activity";
import { formatNumber } from "@/lib/format";
import {
  useWidgetData,
  type HomeLayout,
  type HomeSlot,
  type HomeWidget,
} from "./api";

export function widgetTitle(widget: HomeWidget, language: string) {
  return language.startsWith("zh") ? widget.title.zhCN : widget.title.en;
}

function WidgetBody({ widget }: { widget: HomeWidget }) {
  const { t, i18n } = useTranslation();
  const query = useWidgetData(widget);
  if (query.error)
    return (
      <ErrorBanner error={query.error} onRetry={() => void query.refetch()} />
    );
  if (!query.data) return <Loading />;
  const { count, rows } = query.data;
  if (widget.renderer === "count" && count !== undefined)
    return (
      <strong className="home-count">
        {formatNumber(count, i18n.language)}
      </strong>
    );
  // The provider accepts date strings. A bad value can throw during Intl formatting.
  if (
    widget.renderer === "list" &&
    rows &&
    rows.every(
      ({ dueDate }) => !dueDate || Number.isFinite(Date.parse(dueDate)),
    )
  ) {
    if (!rows.length)
      return (
        <Empty role="status">
          <EmptyDescription>
            {t("navigation:dashboard.noRows")}
          </EmptyDescription>
        </Empty>
      );
    const dates = new Intl.DateTimeFormat(i18n.language, {
      dateStyle: "medium",
      timeZone: "UTC",
    });
    return (
      <ul className="home-list">
        {rows.map((row, index) => {
          const status = `${widget.applicationId}:states.${row.status}`;
          return (
            <li key={index}>
              <span>{row.title}</span>
              {row.status && i18n.exists(status) && (
                <Badge variant="outline">{t(status)}</Badge>
              )}
              {row.dueDate && (
                <time dateTime={row.dueDate}>
                  {t("navigation:dashboard.due", {
                    date: dates.format(new Date(row.dueDate)),
                  })}
                </time>
              )}
            </li>
          );
        })}
      </ul>
    );
  }
  return (
    <Alert variant="destructive" className="home-conflict">
      <span>{t("navigation:dashboard.unavailable")}</span>
      <Button
        type="button"
        variant="ghost"
        onClick={() => void query.refetch()}
      >
        <RefreshCw aria-hidden />
        {t("admin:feedback.retry")}
      </Button>
    </Alert>
  );
}

export function WidgetGrid({
  layout,
  items,
}: {
  layout: HomeLayout;
  items: HomeSlot[];
}) {
  const { t, i18n } = useTranslation();
  const catalog = useMenuCatalog();
  if (!items.length)
    return (
      <Empty className="home-empty" role="status">
        <EmptyDescription>
          {t(
            layout.widgets.length
              ? "navigation:dashboard.hiddenAll"
              : "navigation:dashboard.empty",
          )}
        </EmptyDescription>
      </Empty>
    );

  return (
    <div className="protocol-layout protocol-grid home-widgets">
      {items.map((item) => {
        const widget = layout.widgets.find(
          (w) => w.key === item.key && w.version === item.version,
        );
        const menu =
          catalog?.routes && widget?.menuKey
            ? catalog.links.find((link) => link.menuKey === widget.menuKey)
            : undefined;
        const title = widget && widgetTitle(widget, i18n.language);
        const supported =
          widget?.rendererVersion === "1.0" &&
          (widget.renderer === "count" || widget.renderer === "list");
        return (
          <Card
            key={item.key}
            className="home-widget"
            data-width={item.size}
            render={<article aria-label={title} />}
          >
            <CardHeader>
              <CardTitle>
                <h3>
                  {menu ? (
                    <Link
                      to={menu.to}
                      onClick={() => recordNavigation(menu.to)}
                    >
                      {title}
                      <ArrowUpRight size={16} aria-hidden />
                    </Link>
                  ) : (
                    title
                  )}
                </h3>
              </CardTitle>
            </CardHeader>
            <CardContent>
              {supported ? (
                <WidgetBody widget={widget} />
              ) : (
                <Alert variant="destructive">
                  {t("navigation:dashboard.unavailable")}
                </Alert>
              )}
            </CardContent>
          </Card>
        );
      })}
    </div>
  );
}
