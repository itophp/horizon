import { ChevronDown } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { Bar, BarChart, CartesianGrid, XAxis, YAxis } from "recharts";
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
import type { AiUsageSeriesOutput } from "@/api/generated/capability-ai-config";

export type UsageBucket = AiUsageSeriesOutput["items"][number];

export function UsageChart({
  rows,
  label,
  title,
  inputLabel,
  outputLabel,
  countLabel,
  otherLabel,
  unknownLabel,
  timeLabel,
  dataLabel,
  chartDescription,
  onSelect,
  measure,
  format,
}: {
  rows: UsageBucket[];
  label: (item: UsageBucket) => string;
  title: string;
  inputLabel: string;
  outputLabel: string;
  countLabel: string;
  otherLabel: string;
  unknownLabel: string;
  timeLabel: string;
  dataLabel: string;
  chartDescription: string;
  onSelect: (item: UsageBucket) => void;
  measure: "tokens" | "requests" | "runs";
  format: (value: number) => string;
}) {
  const config = {
    inputTokens: { label: inputLabel, color: "var(--chart-1)" },
    outputTokens: { label: outputLabel, color: "var(--chart-2)" },
    otherTokens: { label: otherLabel, color: "var(--chart-3)" },
    [measure === "tokens" ? "totalTokens" : measure]: {
      label: countLabel,
      color: "var(--chart-1)",
    },
  } satisfies ChartConfig;
  const data = rows.map((row) => ({
    ...row,
    label: label(row),
    inputTokens: row.requests && !row.inputMeasured ? null : row.inputTokens,
    outputTokens: row.requests && !row.outputMeasured ? null : row.outputTokens,
    otherTokens: Math.max(
      0,
      row.totalTokens - row.inputTokens - row.outputTokens,
    ),
  }));
  const hasOther = data.some((row) => row.otherTokens > 0);
  const valueKeys =
    measure === "tokens"
      ? ["inputTokens", "outputTokens", ...(hasOther ? ["otherTokens"] : [])]
      : [measure];

  return (
    <section aria-label={title} className="grid min-w-0 gap-3">
      <p className="text-xs text-muted-foreground">{chartDescription}</p>
      <ChartContainer config={config} className="h-[290px] w-full">
        <BarChart accessibilityLayer data={data} margin={{ right: 12 }}>
          <CartesianGrid vertical={false} />
          <XAxis
            dataKey="label"
            tickLine={false}
            axisLine={false}
            minTickGap={22}
          />
          <YAxis
            tickFormatter={(value: number) => format(value)}
            width={68}
            tickLine={false}
            axisLine={false}
            allowDecimals={false}
          />
          <ChartTooltip content={<ChartTooltipContent />} />
          <ChartLegend content={<ChartLegendContent />} />
          {valueKeys.map((key) => (
            <Bar
              key={key}
              dataKey={key}
              stackId="usage"
              fill={`var(--color-${key})`}
              isAnimationActive={false}
              cursor="pointer"
              onClick={(entry) => {
                const item = rows.find(
                  (row) => row.bucket === entry.payload?.bucket,
                );
                if (item) onSelect(item);
              }}
            />
          ))}
        </BarChart>
      </ChartContainer>
      <Collapsible className="text-sm">
        <CollapsibleTrigger render={<Button variant="ghost" />}>
          <ChevronDown aria-hidden />
          {dataLabel}
        </CollapsibleTrigger>
        <CollapsibleContent>
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{timeLabel}</TableHead>
                {measure === "tokens" && (
                  <>
                    <TableHead className="text-right">{inputLabel}</TableHead>
                    <TableHead className="text-right">{outputLabel}</TableHead>
                  </>
                )}
                <TableHead className="text-right">{countLabel}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => (
                <TableRow key={row.bucket}>
                  <TableCell>
                    <Button
                      variant="link"
                      className="underline underline-offset-4"
                      onClick={() => onSelect(row)}
                    >
                      {label(row)}
                    </Button>
                  </TableCell>
                  {measure === "tokens" && (
                    <>
                      <TableCell className="text-right tabular-nums">
                        {row.requests && !row.inputMeasured
                          ? unknownLabel
                          : format(row.inputTokens)}
                      </TableCell>
                      <TableCell className="text-right tabular-nums">
                        {row.requests && !row.outputMeasured
                          ? unknownLabel
                          : format(row.outputTokens)}
                      </TableCell>
                    </>
                  )}
                  <TableCell className="text-right tabular-nums">
                    {format(
                      row[measure === "tokens" ? "totalTokens" : measure],
                    )}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </CollapsibleContent>
      </Collapsible>
    </section>
  );
}
