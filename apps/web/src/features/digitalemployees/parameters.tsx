import type { UseFormReturn } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { z } from "zod";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { FormField } from "@/components/shared/form-field";
import { Input } from "@/components/ui/input";
import { useEmployeeText } from "./labels";
import type { Post, Source } from "./workspace-api";

const parameterSchema = z.object({
  type: z.string(),
  description: z.string().optional(),
  enum: z.array(z.string()).optional(),
  minimum: z.number().optional(),
  maximum: z.number().optional(),
  maxLength: z.number().optional(),
  "x-ui-only": z.boolean().optional(),
  "x-confidential": z.boolean().optional(),
});
const sourceSchema = z.object({
  type: z.literal("object"),
  properties: z.record(z.string(), parameterSchema).optional(),
  required: z.array(z.string()).optional(),
});

function parseSpec(input: string) {
  try {
    return sourceSchema.parse(JSON.parse(input));
  } catch {
    return undefined;
  }
}

export function setConstraints(
  form: UseFormReturn<Post>,
  state: Post,
  ref: string,
  changes?: Record<string, unknown>,
) {
  const next = { ...state.constraints };
  if (changes && Object.keys(changes).length) next[ref] = changes;
  else delete next[ref];
  if (Object.keys(next).length)
    form.setValue("constraints", next, { shouldDirty: true });
  else form.unregister("constraints");
}

export function Parameters({
  source,
  state,
  form,
}: {
  source: Source;
  state: Post;
  form: UseFormReturn<Post>;
}) {
  const label = useEmployeeText();
  const { i18n } = useTranslation("digitalEmployees");
  const spec = parseSpec(source.input);
  const reading = source.ref === state.source;
  const fixed = reading ? state.parameters : state.constraints?.[source.ref];
  if (!spec)
    return (
      <p role="alert" className="text-destructive">
        {label("invalidSchema")}
      </p>
    );
  const fields = Object.entries(spec.properties ?? {}).filter(
    ([, field]) => !field["x-ui-only"] && !field["x-confidential"],
  );
  if (!fields.length) return null;
  function change(key: string, value: unknown) {
    const next = { ...fixed };
    if (value === undefined) delete next[key];
    else next[key] = value;
    if (reading) {
      if (Object.keys(next).length)
        form.setValue("parameters", next, { shouldDirty: true });
      else form.unregister("parameters");
      return;
    }
    setConstraints(form, state, source.ref, next);
  }
  return (
    <fieldset className="grid gap-2">
      <legend className="text-sm font-medium">
        {label(reading ? "conditions" : "fixedParameters")}
      </legend>
      {!reading && (
        <p className="text-xs text-muted-foreground">{label("fixedHint")}</p>
      )}
      <div className="grid gap-3 @[560px]:grid-cols-2">
        {fields.map(([key, field]) => {
          const title =
            field.description ||
            (i18n.exists("digitalEmployees:work.parameter." + key)
              ? label("parameter." + key)
              : key);
          if (
            reading &&
            key === "id" &&
            fixed?.[key] === undefined &&
            state.triggers.includes("event") &&
            !state.triggers.includes("manual") &&
            !state.triggers.includes("interval")
          )
            return (
              <p key={key} className="text-sm text-muted-foreground">
                {label("eventObject")}
              </p>
            );
          const required = reading && spec.required?.includes(key);
          const name = required
            ? label("requiredParameter", { name: title })
            : title;
          const current = fixed?.[key];
          const value = current === undefined ? "" : String(current);
          const numeric = field.type === "integer" || field.type === "number";
          const flag = field.type === "boolean";
          if (flag || field.enum?.length) {
            const options = flag ? ["true", "false"] : field.enum!;
            return (
              <FormField key={key} label={name}>
                <ChoiceSelect
                  value={value || null}
                  options={[
                    ...(!required
                      ? [{ value: "", label: label("unset") }]
                      : []),
                    ...options.map((item) => ({
                      value: item,
                      label: flag
                        ? label(item === "true" ? "yes" : "no")
                        : item,
                    })),
                  ]}
                  onChange={(next) =>
                    change(
                      key,
                      next === "" ? undefined : flag ? next === "true" : next,
                    )
                  }
                />
              </FormField>
            );
          }
          if (
            (!numeric && field.type !== "string") ||
            /(?:^id$|Id$|Ids$|_id$|_ids$)/.test(key)
          )
            return (
              <p key={key} className="text-sm text-muted-foreground">
                {label(
                  current !== undefined
                    ? "preservedParameter"
                    : "complexParameter",
                  { name },
                )}
              </p>
            );
          return (
            <FormField key={key} label={name}>
              <Input
                type={numeric ? "number" : "text"}
                value={value}
                min={field.minimum}
                max={field.maximum}
                maxLength={field.maxLength}
                required={required}
                step={
                  numeric ? (field.type === "integer" ? 1 : "any") : undefined
                }
                onChange={(event) => {
                  const value = event.target.value;
                  change(
                    key,
                    value === ""
                      ? undefined
                      : numeric
                        ? event.target.valueAsNumber
                        : value,
                  );
                }}
              />
            </FormField>
          );
        })}
      </div>
    </fieldset>
  );
}
