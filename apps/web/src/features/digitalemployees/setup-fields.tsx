import type { UseFormReturn } from "react-hook-form";
import { FormField } from "@/components/shared/form-field";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Checkbox } from "@/components/ui/checkbox";
import { AgentLabel, useEmployeeText } from "./aiva";
import { triggers, type Trigger, type Agent, type Post } from "./workspace-api";
export function SetupFields({
  form,
  step,
  state,
  agents,
}: {
  form: UseFormReturn<Post>;
  step: number;
  state: Post;
  agents: Agent[];
}) {
  const label = useEmployeeText();
  const {
    register,
    setValue,
    formState: { errors },
  } = form;
  function toggle(key: Trigger, checked: boolean) {
    setValue(
      "triggers",
      checked
        ? [...state.triggers, key]
        : state.triggers.filter((item) => item !== key),
      { shouldValidate: true },
    );
    if (!checked && (key === "interval" || key === "review"))
      form.unregister(key === "interval" ? "intervalMinutes" : "reviewMinutes");
  }
  function field(
    key: "name" | "role" | "goal" | "scope" | "criteria" | "limits",
  ) {
    const single = key === "name" || key === "role";
    return (
      <FormField label={label(key)} error={errors[key]?.message}>
        {single ? (
          <Input
            {...register(key)}
            maxLength={100}
            placeholder={label("hint." + key)}
          />
        ) : (
          <Textarea
            {...register(key)}
            maxLength={500}
            rows={3}
            placeholder={label("hint." + key)}
          />
        )}
      </FormField>
    );
  }

  return (
    <>
      {step === 0 && (
        <>
          <div className="grid gap-3 @[560px]:grid-cols-2">
            {field("name")}
            {field("role")}
          </div>
          {field("goal")}
          {field("scope")}
        </>
      )}

      {step === 2 && (
        <>
          <FormField label={label("source")}>
            <ChoiceSelect
              value={state.source}
              onChange={(source) =>
                setValue("source", source as Post["source"])
              }
              options={["mail", "order"].map((key) => ({
                value: key,
                label: label("sourceTypes." + key),
              }))}
            />
          </FormField>
          {triggers.map((key) => {
            const minutes =
              key === "interval"
                ? "intervalMinutes"
                : key === "review"
                  ? "reviewMinutes"
                  : undefined;
            return (
              <div key={key} className="grid gap-2 rounded-md border p-3">
                <Label>
                  <Checkbox
                    checked={state.triggers.includes(key)}
                    onCheckedChange={(checked) => toggle(key, checked)}
                  />
                  {label("triggers." + key)}
                </Label>
                <p className="text-xs text-muted-foreground">
                  {label("sensing." + key)}
                </p>
                {minutes && state.triggers.includes(key) && (
                  <FormField
                    label={label(minutes)}
                    error={errors[minutes] ? "required" : undefined}
                  >
                    <Input
                      type="number"
                      min={1}
                      step={1}
                      {...register(minutes, { valueAsNumber: true })}
                    />
                  </FormField>
                )}
              </div>
            );
          })}
          {errors.triggers && (
            <p role="alert" className="text-sm text-destructive">
              {label("triggerRequired")}
            </p>
          )}
        </>
      )}
      {step === 3 && (
        <>
          {field("criteria")}
          {field("limits")}
          <p className="rounded-md bg-muted p-3 text-sm">{label("boundary")}</p>
        </>
      )}
      {step === 4 && (
        <>
          {(
            ["name", "role", "goal", "scope", "criteria", "limits"] as const
          ).map((key) => (
            <div key={key} className="grid grid-cols-[8rem_1fr] gap-2">
              <span className="text-muted-foreground">{label(key)}</span>
              <p className="wrap-anywhere whitespace-pre-wrap">{state[key]}</p>
            </div>
          ))}
          <p>{label("sourceTypes." + state.source)}</p>
          <div className="flex flex-wrap gap-3">
            {state.triggers.map((key) => (
              <span key={key}>
                {label("triggers." + key)}{" "}
                {key === "interval" || key === "review"
                  ? label("minutes", {
                      value:
                        (key === "interval"
                          ? state.intervalMinutes
                          : state.reviewMinutes) ?? 0,
                    })
                  : null}
              </span>
            ))}
          </div>
          <p className="text-muted-foreground">
            {label("collaboration." + state.mode)}
          </p>
          {state.agents.map((ref, index) => (
            <p key={ref}>
              <span className="me-2 text-muted-foreground">
                {label("team.sequence", { number: index + 1 })}
              </span>
              <AgentLabel agent={agents.find((item) => item.ref === ref)} />
            </p>
          ))}
        </>
      )}
    </>
  );
}
