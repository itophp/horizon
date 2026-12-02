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
  Line,
  LineChart,
  XAxis,
  YAxis,
} from "recharts";

export function SeriesChart({
  title,
  data,
  variant,
}: {
  title: string;
  data: { label: string; value: number }[];
  variant: "area" | "bar" | "line";
}) {
  const axes = (
    <>
      <CartesianGrid vertical={false} />
      <XAxis dataKey="label" tickLine={false} axisLine={false} />
      <YAxis tickLine={false} axisLine={false} width={32} />
      <ChartTooltip content={<ChartTooltipContent />} />
    </>
  );
  return (
    <ChartContainer
      aria-label={title}
      className="h-60 w-full"
      config={{ value: { label: title, color: "var(--app-green)" } }}
    >
      {variant === "bar" ? (
        <BarChart data={data} margin={{ top: 18 }} accessibilityLayer>
          {axes}
          <Bar
            dataKey="value"
            fill="var(--color-value)"
            radius={4}
            isAnimationActive={false}
          >
            <LabelList
              dataKey="value"
              position="top"
              className="fill-foreground"
            />
          </Bar>
        </BarChart>
      ) : variant === "area" ? (
        <AreaChart data={data} accessibilityLayer>
          {axes}
          <Area
            dataKey="value"
            type="linear"
            fill="var(--color-value)"
            fillOpacity={0.18}
            stroke="var(--color-value)"
            strokeWidth={2}
            dot
            isAnimationActive={false}
          />
        </AreaChart>
      ) : (
        <LineChart data={data} margin={{ top: 18 }} accessibilityLayer>
          {axes}
          <Line
            dataKey="value"
            type="linear"
            stroke="var(--color-value)"
            strokeWidth={2}
            isAnimationActive={false}
          >
            <LabelList
              dataKey="value"
              position="top"
              className="fill-foreground"
            />
          </Line>
        </LineChart>
      )}
    </ChartContainer>
  );
}
