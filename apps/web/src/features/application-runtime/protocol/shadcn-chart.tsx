import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible";
import { Button } from "@/components/ui/button";
import { ChevronDown, ChevronRight } from "lucide-react";
import {
  Area,
  AreaChart,
  Bar,
  BarChart,
  CartesianGrid,
  Line,
  LineChart,
  LabelList,
  Pie,
  PieChart,
  PolarAngleAxis,
  PolarGrid,
  PolarRadiusAxis,
  Radar,
  RadarChart,
  RadialBar,
  RadialBarChart,
  XAxis,
  YAxis,
} from "recharts";
import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from "@/components/ui/chart";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import type { ComponentRendererProps } from "./component-registry";
import { useUI } from "./shadcn-props";

export function RuntimeChart(
  p: ComponentRendererProps & {
    onSelectRow?: (index: number) => void;
    horizontal?: boolean;
    tableTotal?: { field: string; labelKey: string };
    unknownLabelKey?: string;
    numberFormatOptions?: Intl.NumberFormatOptions;
    valueDomain?: [number, number];
  },
) {
  const { title, label, string, t, i18n } = useUI(p);
  const labelField = string("labelField") ?? "label";
  const variant = string("variant");
  const circular =
    variant === "pie" || variant === "donut" || variant === "radial-bar";
  const seen = new Set<string>();
  const configured = Array.isArray(p.props.series)
    ? p.props.series.slice(0, 10).flatMap((item: unknown) => {
        if (
          !item ||
          typeof item !== "object" ||
          !("field" in item) ||
          typeof item.field !== "string" ||
          !item.field ||
          seen.has(item.field) ||
          !("labelKey" in item) ||
          typeof item.labelKey !== "string"
        )
          return [];
        seen.add(item.field);
        return [{ field: item.field, label: t(item.labelKey) }];
      })
    : [];
  const series = (
    configured.length
      ? circular
        ? configured.slice(0, 1)
        : configured
      : [{ field: string("valueField") ?? "value", label }]
  ).map((item, index) => ({
    ...item,
    key: `series${index}`,
    color: `var(--chart-${(index % 5) + 1})`,
  }));
  const rows = Array.isArray(p.data)
    ? p.data.slice(0, 500).flatMap((row: unknown, index) => {
        if (!row || typeof row !== "object" || !Object.hasOwn(row, labelField))
          return [];
        const record = row as Record<string, unknown>;
        const name = record[labelField];
        if (typeof name !== "string") return [];
        const values = series.map(({ field }) => {
          const value = Object.hasOwn(record, field)
            ? record[field]
            : undefined;
          return typeof value === "number" &&
            Number.isFinite(value) &&
            (!circular || value > 0)
            ? value
            : null;
        });
        const total =
          p.tableTotal && Object.hasOwn(record, p.tableTotal.field)
            ? record[p.tableTotal.field]
            : undefined;
        return p.unknownLabelKey || values.some((value) => value !== null)
          ? [{ name, values, index, total }]
          : [];
      })
    : [];
  const data = rows.map(({ name, values, index }) => ({
    name,
    index,
    ...Object.fromEntries(series.map(({ key }, index) => [key, values[index]])),
  }));
  const config: ChartConfig = Object.fromEntries(
    series.map(({ key, label, color }) => [key, { label, color }]),
  );
  const formatter = new Intl.NumberFormat(
    i18n.resolvedLanguage,
    p.numberFormatOptions,
  );
  const unknownLabel = p.unknownLabelKey ? t(p.unknownLabelKey) : null;
  const selectRow = p.readOnly ? undefined : p.onSelectRow;
  const axes = (
    <>
      <CartesianGrid vertical={false} />
      {p.horizontal ? (
        <>
          <XAxis type="number" hide />
          <YAxis dataKey="name" type="category" width={120} tickLine={false} />
        </>
      ) : (
        <>
          <XAxis dataKey="name" />
          <YAxis
            tickFormatter={(value: number) => formatter.format(value)}
            domain={p.valueDomain}
            width={64}
          />
        </>
      )}
      <ChartTooltip
        content={
          <ChartTooltipContent
            numberFormatter={p.numberFormatOptions && formatter.format}
          />
        }
      />
      {(p.props.legend === true ||
        (p.props.legend !== false && series.length > 1)) && (
        <ChartLegend content={<ChartLegendContent />} />
      )}
    </>
  );
  const circularData = circular
    ? data.map((row, index) => ({
        ...row,
        fill: `var(--chart-${(index % 5) + 1})`,
      }))
    : [];
  const stackId = p.props.stacked === true ? "total" : undefined;
  return (
    <figure aria-label={title ?? label}>
      {title && <figcaption>{title}</figcaption>}
      {data.length === 0 ? (
        <p>{t("protocol.empty")}</p>
      ) : (
        <>
          <ChartContainer
            config={config}
            className={p.horizontal ? "aspect-auto w-full" : "min-h-48 w-full"}
            style={
              p.horizontal
                ? { height: Math.max(72, rows.length * 34) }
                : undefined
            }
          >
            {variant === "line" ? (
              <LineChart accessibilityLayer data={data}>
                {axes}
                {series.map(({ key }) => (
                  <Line
                    key={key}
                    dataKey={key}
                    stroke={`var(--color-${key})`}
                  />
                ))}
              </LineChart>
            ) : variant === "area" ? (
              <AreaChart accessibilityLayer data={data}>
                {axes}
                {series.map(({ key }) => (
                  <Area
                    key={key}
                    dataKey={key}
                    stackId={stackId}
                    stroke={`var(--color-${key})`}
                    fill={`var(--color-${key})`}
                    fillOpacity={0.3}
                  />
                ))}
              </AreaChart>
            ) : variant === "radar" ? (
              <RadarChart accessibilityLayer data={data}>
                <PolarGrid />
                <PolarAngleAxis dataKey="name" />
                <PolarRadiusAxis />
                <ChartTooltip content={<ChartTooltipContent />} />
                {(p.props.legend === true ||
                  (p.props.legend !== false && series.length > 1)) && (
                  <ChartLegend content={<ChartLegendContent />} />
                )}
                {series.map(({ key }) => (
                  <Radar
                    key={key}
                    dataKey={key}
                    stroke={`var(--color-${key})`}
                    fill={`var(--color-${key})`}
                    fillOpacity={0.25}
                  />
                ))}
              </RadarChart>
            ) : variant === "radial-bar" ? (
              <RadialBarChart
                accessibilityLayer
                data={circularData}
                innerRadius="20%"
                outerRadius="85%"
              >
                <PolarAngleAxis type="number" tick={false} />
                <ChartTooltip content={<ChartTooltipContent hideLabel />} />
                <RadialBar dataKey={series[0].key} />
              </RadialBarChart>
            ) : circular ? (
              <PieChart accessibilityLayer>
                <ChartTooltip
                  content={<ChartTooltipContent nameKey="name" />}
                />
                <Pie
                  nameKey="name"
                  dataKey={series[0].key}
                  innerRadius={variant === "donut" ? "55%" : undefined}
                  data={circularData}
                />
              </PieChart>
            ) : (
              <BarChart
                accessibilityLayer
                data={data}
                layout={p.horizontal ? "vertical" : "horizontal"}
                margin={p.horizontal ? { right: 66 } : undefined}
              >
                {axes}
                {series.map(({ key }) => (
                  <Bar
                    key={key}
                    dataKey={key}
                    stackId={stackId}
                    fill={`var(--color-${key})`}
                    radius={4}
                    cursor={selectRow ? "pointer" : undefined}
                    onClick={
                      selectRow
                        ? (entry) => {
                            const index: unknown = entry.payload?.index;
                            if (typeof index === "number") selectRow(index);
                          }
                        : undefined
                    }
                  >
                    {p.horizontal && (
                      <LabelList
                        dataKey={key}
                        position="right"
                        className="fill-foreground"
                        formatter={(value) =>
                          typeof value === "number"
                            ? formatter.format(value)
                            : ""
                        }
                      />
                    )}
                  </Bar>
                ))}
              </BarChart>
            )}
          </ChartContainer>
          <Collapsible>
            <CollapsibleTrigger render={<Button variant="ghost" size="sm" />}>
              <ChevronDown aria-hidden />
              {t("components.chartData")}
            </CollapsibleTrigger>
            <CollapsibleContent keepMounted>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("components.chartCategory")}</TableHead>
                    {series.map(({ key, label }) => (
                      <TableHead key={key}>{label}</TableHead>
                    ))}
                    {p.tableTotal && (
                      <TableHead>{t(p.tableTotal.labelKey)}</TableHead>
                    )}
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {rows.map(({ name, values, index, total }) => (
                    <TableRow key={index}>
                      <TableCell>
                        {selectRow ? (
                          <Button
                            variant="link"
                            onClick={() => selectRow(index)}
                          >
                            <ChevronRight aria-hidden />
                            {name}
                          </Button>
                        ) : (
                          name
                        )}
                      </TableCell>
                      {series.map(({ key }, index) => (
                        <TableCell key={key}>
                          {values[index] === null
                            ? unknownLabel
                            : formatter.format(values[index])}
                        </TableCell>
                      ))}
                      {p.tableTotal && (
                        <TableCell>
                          {typeof total === "number"
                            ? formatter.format(total)
                            : unknownLabel}
                        </TableCell>
                      )}
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </CollapsibleContent>
          </Collapsible>
        </>
      )}
    </figure>
  );
}
