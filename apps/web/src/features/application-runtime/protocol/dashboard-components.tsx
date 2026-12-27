import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
} from "@/components/ui/chart";
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  LabelList,
  Pie,
  PieChart,
  XAxis,
  YAxis,
} from "recharts";
import { EmptyDescription } from "@/components/ui/empty";
import { useId, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Building2, Network, ShieldCheck, Users } from "lucide-react";
import { useConfiguration } from "@/features/governance/runtime";
import { evaluate } from "../expression";
import type { ComponentRendererProps } from "./component-registry";
import type { Expression } from "./types";

const icons = {
  users: Users,
  building: Building2,
  shield: ShieldCheck,
  network: Network,
};

function useNumberFormat() {
  const { i18n } = useTranslation();
  const config = useConfiguration();
  return new Intl.NumberFormat(i18n.resolvedLanguage, {
    useGrouping: Boolean(config.value("display.grouping", true)),
  });
}

export function MetricValue({ props, dataMap }: ComponentRendererProps) {
  const { t } = useTranslation();
  const number = useNumberFormat();
  const value = props.value;
  if (typeof value !== "number" || !Number.isFinite(value)) return null;
  const Icon = icons[props.icon as keyof typeof icons];
  const args = Object.fromEntries(
    Object.entries((props.detailArgs ?? {}) as Record<string, Expression>).map(
      ([name, expression]) => [name, evaluate(expression, { data: dataMap })],
    ),
  );
  return (
    <RuntimeMetric
      title={t(String(props.titleKey))}
      value={number.format(value)}
      icon={Icon && <Icon size={20} aria-hidden />}
      detail={
        typeof props.detailKey === "string"
          ? t(props.detailKey, args)
          : undefined
      }
    />
  );
}

export function RuntimeMetric({
  title,
  value,
  icon,
  detail,
}: {
  title: string;
  value: string;
  icon?: ReactNode;
  detail?: string;
}) {
  return (
    <div className="protocol-metric grid">
      <div className="protocol-metric-heading">
        <h2>{title}</h2>
        {icon}
      </div>
      <strong>{value}</strong>
      {detail && (
        <p>
          <span className="stat-dot" aria-hidden />
          {detail}
        </p>
      )}
    </div>
  );
}

type ChartPoint = { label: string; value: number };

function chartPoints(items: unknown, label: string): ChartPoint[] {
  if (!Array.isArray(items)) return [];
  return items.flatMap((item: unknown) => {
    if (item === null || typeof item !== "object") return [];
    const row = item as Record<string, unknown>;
    const name = row[label];
    const value = row.value;
    return typeof name === "string" &&
      typeof value === "number" &&
      Number.isFinite(value)
      ? [{ label: name, value }]
      : [];
  });
}

export function TimeSeries({ props, data }: ComponentRendererProps) {
  const { t, i18n } = useTranslation();
  const number = useNumberFormat();
  const label = useId();
  const formatDate = new Intl.DateTimeFormat(i18n.resolvedLanguage, {
    month: "short",
    day: "numeric",
    timeZone: "UTC",
  });
  const series = chartPoints(props.items ?? data, "date").flatMap((point) => {
    const date = new Date(point.label);
    return Number.isNaN(date.valueOf())
      ? []
      : [{ ...point, formatted: formatDate.format(date) }];
  });
  if (!series.length)
    return (
      <EmptyDescription className="gov-empty">
        {t("runtime:protocol.empty")}
      </EmptyDescription>
    );

  const step = Math.max(
    1,
    Math.ceil(Math.max(...series.map((point) => point.value)) / 3),
  );
  const ticks = [0, step, 2 * step, 3 * step];
  const title = t(String(props.labelKey));
  return (
    <figure className="growth-chart" aria-labelledby={label}>
      <figcaption className="sr-only" id={label}>
        {title}
      </figcaption>
      <ChartContainer
        className="h-full min-w-0 flex-1 aspect-auto"
        config={{ value: { label: title, color: "var(--app-green)" } }}
      >
        <AreaChart data={series} accessibilityLayer>
          <CartesianGrid vertical={false} />
          <XAxis dataKey="formatted" tickLine={false} axisLine={false} />
          <YAxis
            ticks={ticks}
            domain={[0, ticks[3]]}
            tickFormatter={(value) => number.format(value)}
            width={36}
          />
          <ChartTooltip content={<ChartTooltipContent />} />
          <Area
            dataKey="value"
            type="linear"
            stroke="var(--color-value)"
            fill="var(--color-value)"
            fillOpacity={0.14}
            dot
            isAnimationActive={false}
          />
        </AreaChart>
      </ChartContainer>
      <ul className="sr-only">
        {series.map((point) => (
          <li key={point.label}>
            <time dateTime={point.label}>{point.formatted}</time>{" "}
            <data value={point.value}>{number.format(point.value)}</data>
          </li>
        ))}
      </ul>
    </figure>
  );
}

export function HorizontalBars({ props, data }: ComponentRendererProps) {
  const { t } = useTranslation();
  const number = useNumberFormat();
  const rows = chartPoints(props.items ?? data, "label");
  if (!rows.length)
    return (
      <EmptyDescription className="gov-empty">
        {t("runtime:protocol.empty")}
      </EmptyDescription>
    );
  const maximum = Math.max(
    1,
    ...rows.map(({ value }) => value),
    typeof props.maximum === "number" && Number.isFinite(props.maximum)
      ? props.maximum
      : 0,
  );
  const title = t(String(props.labelKey));
  return (
    <figure aria-label={title} className="department-bars">
      <ChartContainer
        config={{ value: { label: title, color: "var(--app-green)" } }}
        className="w-full aspect-auto"
        style={{ height: Math.max(64, rows.length * 30) }}
      >
        <BarChart
          data={rows}
          layout="vertical"
          margin={{ right: 42 }}
          accessibilityLayer
        >
          <XAxis type="number" domain={[0, maximum]} hide />
          <YAxis
            dataKey="label"
            type="category"
            width={100}
            tickLine={false}
            axisLine={false}
          />
          <ChartTooltip content={<ChartTooltipContent />} />
          <Bar
            dataKey="value"
            fill="var(--color-value)"
            radius={4}
            isAnimationActive={false}
          >
            <LabelList
              dataKey="value"
              position="right"
              className="fill-foreground"
              formatter={(value) =>
                typeof value === "number" ? number.format(value) : String(value)
              }
            />
          </Bar>
        </BarChart>
      </ChartContainer>
      <ul className="sr-only" aria-label={title}>
        {rows.map(({ label, value }, index) => (
          <li key={`${label}-${index}`}>
            {label} {number.format(value)}
          </li>
        ))}
      </ul>
    </figure>
  );
}

export function DistributionPie({ props, data }: ComponentRendererProps) {
  const { t, i18n } = useTranslation();
  const titleId = useId();
  const number = useNumberFormat();
  const percentage = new Intl.NumberFormat(i18n.resolvedLanguage, {
    style: "percent",
    maximumFractionDigits: 1,
  });
  const rows = chartPoints(props.items ?? data, "label").filter(
    ({ value }) => value >= 0,
  );
  const total = rows.reduce((sum, row) => sum + row.value, 0);
  const segments = rows.map((row, index) => ({
    ...row,
    fill: `var(--pie-category-${(index % 5) + 1})`,
  }));
  const title = t(String(props.labelKey));
  return (
    <figure className="protocol-distribution-pie" aria-labelledby={titleId}>
      <figcaption>
        <strong id={titleId}>{title}</strong>
        {typeof props.descriptionKey === "string" && (
          <small>{t(props.descriptionKey)}</small>
        )}
      </figcaption>
      {total > 0 ? (
        <>
          <ChartContainer
            className="protocol-pie-disc min-w-0"
            config={{ value: { label: title } }}
          >
            <PieChart accessibilityLayer>
              <ChartTooltip content={<ChartTooltipContent />} />
              <Pie
                data={segments}
                dataKey="value"
                nameKey="label"
                outerRadius="94%"
                stroke="none"
                isAnimationActive={false}
              />
            </PieChart>
          </ChartContainer>
          <ul className="protocol-pie-legend">
            {segments.map(({ label, value, fill }, index) => (
              <li key={`${label}-${index}`}>
                <span
                  className="protocol-pie-swatch"
                  aria-hidden
                  style={{ background: fill }}
                />
                <span>{label}</span>
                <span>
                  {`${number.format(value)} · ${percentage.format(value / total)}`}
                </span>
              </li>
            ))}
          </ul>
        </>
      ) : (
        <EmptyDescription className="gov-empty protocol-pie-empty">
          {t("runtime:protocol.empty")}
        </EmptyDescription>
      )}
    </figure>
  );
}
