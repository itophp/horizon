import { useState } from "react";
import { useTranslation } from "react-i18next";
import { FlaskConical, Play } from "lucide-react";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Reference } from "./references";
import { ApplicationFields, rowsOf, type Values } from "./application-fields";
import { ActionError, useActions, type RuntimeProps } from "./runtime-actions";
import { ConditionSummary } from "./conditions";
import type { Design } from "./design";
const result = z.object({
  computedValues: z.record(z.string(), z.unknown()).optional(),
  branchId: z.string(),
  indices: z.array(z.number()),
  requiredKeys: z.array(z.string()),
  missing: z.array(z.string()),
});

// A designer can remove an input or turn it into a formula while testing.
// Keep the current input fields only, including each row's stable identity.
function sampleValues(fields: Design["fields"], samples: Values): Values {
  const values: Values = {};
  for (const field of fields) {
    if (
      field.type === "formula" ||
      field.type === "tips" ||
      !Object.hasOwn(samples, field.key)
    )
      continue;
    const value = samples[field.key];
    values[field.key] =
      field.type === "table"
        ? rowsOf(value).map((row) => ({
            rowId: row.rowId,
            ...sampleValues(field.children, row),
          }))
        : value;
  }
  return values;
}

export function Simulation({
  design,
  runtime,
  disabled,
}: {
  design: Design;
  runtime: RuntimeProps;
  disabled: boolean;
}) {
  const { t } = useTranslation("approval");
  const [open, setOpen] = useState(false);
  const [applicantId, setApplicant] = useState(0);
  const [departmentId, setDepartment] = useState(0);
  const [samples, setValues] = useState<Values>({});
  const values = sampleValues(design.fields, samples);
  const [answer, setAnswer] = useState<{
    key: string;
    data: z.infer<typeof result>;
  }>();
  const { run, request, busy, error } = useActions(runtime);
  const payload = { design, departmentId, applicantId, values };
  const key = JSON.stringify(payload);
  const data = answer?.key === key ? answer.data : undefined;
  const index = design.branches.findIndex((b) => b.id === data?.branchId);
  const branch = design.branches[index];
  return (
    <div className="space-y-4 border-t pt-4">
      <Button
        type="button"
        variant="outline"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <FlaskConical />
        {t("rule.simulate")}
      </Button>
      {open && (
        <fieldset disabled={disabled || !!busy} className="min-w-0 space-y-4">
          <p className="text-sm text-muted-foreground">
            {t("rule.sampleNote")}
          </p>
          <div className="flex flex-wrap items-center gap-3">
            <span>{t("applicant")}</span>
            <Reference
              label={t("applicant")}
              source="accounts"
              id={applicantId}
              onChange={setApplicant}
              disabled={disabled}
            />
            <span>{t("department")}</span>
            <Reference
              label={t("department")}
              source="departments"
              id={departmentId}
              onChange={setDepartment}
              disabled={disabled}
            />
          </div>
          <ApplicationFields
            simulation
            fields={design.fields.map((f) =>
              data?.requiredKeys.includes(f.key) ? { ...f, required: true } : f,
            )}
            values={values}
            computedValues={data?.computedValues}
            names={{}}
            change={setValues}
          />
          <Button
            type="button"
            disabled={!applicantId || !departmentId || !!busy}
            onClick={() =>
              void run("simulate", async (signal) => {
                setAnswer(undefined);
                const data = await request("simulate", payload, result, signal);
                setAnswer({ key, data });
              })
            }
          >
            <Play />
            {t("rule.calculate")}
          </Button>
          <ActionError error={error} />
          {data && branch && (
            <section
              role="status"
              className="space-y-2 rounded-xl bg-muted/40 p-4"
            >
              <h4 className="font-semibold">
                {branch.name || t("path", { index: index + 1 })}
              </h4>
              {branch.condition && (
                <ConditionSummary
                  rule={branch.condition}
                  fields={design.fields}
                />
              )}
              {branch.nodes.map((n, i) => (
                <div
                  key={n.nodeId ?? i}
                  className="flex flex-wrap justify-between gap-2 text-sm"
                >
                  <div className="min-w-0 flex-1">
                    {n.name || t("step", { index: i + 1 })}{" "}
                    {t(`selectors.${n.selector}`)}
                    {n.condition && (
                      <ConditionSummary
                        rule={n.condition}
                        fields={design.fields}
                      />
                    )}
                  </div>
                  <span
                    className={
                      data.indices.includes(i)
                        ? "font-medium text-primary"
                        : "text-muted-foreground"
                    }
                  >
                    {t(
                      data.indices.includes(i)
                        ? n.condition
                          ? "rule.matched"
                          : "rule.always"
                        : "rule.skipped",
                    )}
                  </span>
                </div>
              ))}
              {data.missing.length > 0 && (
                <p className="text-sm text-destructive">
                  {t("rule.missing", {
                    fields: design.fields
                      .filter((f) => data.missing.includes(f.key))
                      .map((f) => f.label)
                      .join(", "),
                  })}
                </p>
              )}
            </section>
          )}
        </fieldset>
      )}
    </div>
  );
}
