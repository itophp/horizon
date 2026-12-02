import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
} from "@/components/ui/chart";
import { CartesianGrid, Line, LineChart, YAxis } from "recharts";
import { useTranslation } from "react-i18next";
import {
  Card,
  CardHeader,
  CardTitle,
  CardDescription,
  CardContent,
} from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Progress } from "@/components/ui/progress";
import { ErpTable, type ErpColumn } from "./erp-table";
import { purchaseOrders } from "./erp-data";
type Order = (typeof purchaseOrders)[number];
export function ErpOverview({
  metrics,
  rows,
  columns,
  changeModule,
}: {
  metrics: { key: string; value: string; delta: string }[];
  rows: Order[];
  columns: ErpColumn<Order>[];
  changeModule: (value: string) => void;
}) {
  const { t } = useTranslation("showcase");
  return (
    <>
      <div className="erp-kpis">
        {metrics.map((m) => (
          <Card key={m.key}>
            <CardHeader>
              <CardDescription>{t(m.key)}</CardDescription>
              <CardTitle>{m.value}</CardTitle>
            </CardHeader>
            <CardContent>
              <span>{m.delta}</span>
              <small>{t("month")}</small>
            </CardContent>
          </Card>
        ))}
      </div>
      <div className="erp-overview-grid">
        <Card>
          <CardHeader>
            <CardTitle>{t("erpTrend")}</CardTitle>
            <CardDescription>{t("erpWeek")}</CardDescription>
          </CardHeader>
          <CardContent>
            <ChartContainer
              className="erp-chart"
              aria-label={t("erpTrend")}
              config={{
                sales: { label: t("erpSales"), color: "var(--app-green)" },
                purchases: {
                  label: t("erpPurchases"),
                  color: "var(--muted-foreground)",
                },
              }}
            >
              <LineChart
                accessibilityLayer
                data={[56, 72, 65, 98, 115, 142].map((sales, index) => ({
                  sales: sales * 2,
                  purchases: [32, 50, 45, 68, 76, 92][index] * 2,
                }))}
              >
                <CartesianGrid vertical={false} />
                <YAxis width={38} tickLine={false} axisLine={false} />
                <ChartTooltip content={<ChartTooltipContent />} />
                <ChartLegend content={<ChartLegendContent />} />
                <Line
                  dataKey="sales"
                  stroke="var(--color-sales)"
                  strokeWidth={2}
                  isAnimationActive={false}
                />
                <Line
                  dataKey="purchases"
                  stroke="var(--color-purchases)"
                  strokeWidth={2}
                  isAnimationActive={false}
                />
              </LineChart>
            </ChartContainer>
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>{t("erpTodos")}</CardTitle>
            <CardDescription>{t("pendingReview")}</CardDescription>
          </CardHeader>
          <CardContent>
            {[
              ["erpTaskReceipt", "erpProcurement", 4],
              ["erpTaskPlan", "erpProduction", 3],
              ["erpTaskFinance", "erpFinance", 2],
            ].map(([label, target, count]) => (
              <Button
                key={label}
                variant="ghost"
                className="erp-todo"
                onClick={() => changeModule(String(target))}
              >
                <span>{t(String(label))}</span>
                <Badge variant="secondary">{count}</Badge>
              </Button>
            ))}
            <div className="erp-fulfillment">
              <h3>{t("erpFulfillment")}</h3>
              {["erpPlanned", "erpCompleted", "erpArrived"].map((key, i) => (
                <div key={key}>
                  <span>{t(key)}</span>
                  <Progress aria-label={t(key)} value={[92, 76, 68][i]} />
                  <strong>
                    {[92, 76, 68][i]}
                    {t("progressUnit")}
                  </strong>
                </div>
              ))}
            </div>
          </CardContent>
        </Card>
      </div>
      <div className="erp-section-heading">
        <h2>{t("erpExceptions")}</h2>
        <Badge variant="outline">{t("records", { count: 4 })}</Badge>
      </div>
      <div className="erp-exceptions">
        {[
          ["erpRestock", "erpInventory", "erpHigh"],
          ["erpLateDelivery", "erpProcurement", "erpHigh"],
          ["erpQualityIssue", "erpProcurement", "erpMedium"],
          ["erpInvoiceIssue", "erpFinance", "erpMedium"],
        ].map(([label, target, priority]) => (
          <Button
            key={label}
            variant="outline"
            onClick={() => changeModule(target)}
          >
            <span className="erp-exception-dot" />
            <span>{t(label)}</span>
            <Badge variant="secondary">{t(priority)}</Badge>
          </Button>
        ))}
      </div>
      <div className="erp-section-heading">
        <h2>{t("erpRecentDocs")}</h2>
        <Button variant="ghost" onClick={() => changeModule("erpProcurement")}>
          {t("detail")}
        </Button>
      </div>
      <ErpTable rows={rows.slice(0, 4)} columns={columns} />
    </>
  );
}
