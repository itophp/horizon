import { useId } from "react";
import { useFieldArray, useWatch, type UseFormReturn } from "react-hook-form";
import { useTranslation } from "react-i18next";
import { Trash2 } from "lucide-react";
import {
  type Agent,
  type Draft,
  descendants,
  useTeamLabels,
} from "./ai-agent-team-form";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Textarea } from "@/components/ui/textarea";
import { capabilityLabel } from "@/lib/capability";
import { AgentVersionPicker } from "./ai-agent-version-picker";
import { AgentTeamGraph } from "./ai-agent-team-graph";
import { toolRef, useAgentToolCatalog } from "./ai-agent-tool-picker";

export function AgentTeamEditor({
  form,
  agents,
  owner,
  tools,
}: {
  form: UseFormReturn<Draft>;
  agents: Agent[];
  owner?: string;
  tools: string[];
}) {
  const { t, i18n } = useTranslation("governance", {
    keyPrefix: "aiSettings.agents.team",
  });
  const id = useId();
  const { versions, label } = useTeamLabels(agents);
  const { control, setValue, register } = form;
  const { fields, append, remove } = useFieldArray({
    control,
    name: "members",
  });
  const mode = useWatch({ control, name: "mode" });
  const { catalog } = useAgentToolCatalog(mode !== "solo" && tools.length > 0);
  const writes = (catalog.data?.agentToolOptions ?? []).filter(
    (option) => option.write && tools.includes(toolRef(option)),
  );
  const watched = useWatch({ control, name: "members" });
  // Field-array insertions and removals can precede the watch subscription.
  const members = fields.map((field, index) =>
    watched[index]?.ref === field.ref ? watched[index] : field,
  );
  const selected = new Set(
    members.map((member) => versions.get(member.ref)?.id),
  );
  const available = new Set(
    [...versions]
      .filter(
        ([, agent]) =>
          !agent.subAgents?.length &&
          agent.id !== owner &&
          !selected.has(agent.id),
      )
      .map(([ref]) => ref),
  );
  const workflow = mode === "workflow";
  return (
    <fieldset className="grid min-w-0 gap-3">
      <legend className="text-sm font-medium">{t("mode")}</legend>
      <RadioGroup
        aria-label={t("mode")}
        value={mode}
        className="flex flex-wrap gap-4"
        onValueChange={(value) => {
          if (value === "solo" || value === "workflow" || value === "dynamic")
            setValue("mode", value);
        }}
      >
        {(["solo", "dynamic", "workflow"] as const).map((option) => (
          <div key={option} className="flex items-center gap-2">
            <RadioGroupItem id={id + option} value={option} />
            <Label htmlFor={id + option}>{t(option)}</Label>
          </div>
        ))}
      </RadioGroup>
      {mode !== "solo" && (
        <>
          <p className="text-sm text-muted-foreground">
            {t(workflow ? "workflowHint" : "dynamicHint")} {t("scope")}
          </p>
          <AgentVersionPicker
            key={fields.length}
            value=""
            label={t("add")}
            allowed={available}
            onChange={(ref) => {
              if (available.has(ref)) append({ ref, description: "" });
            }}
          />
          {fields.map((field, i) => {
            const member = members[i];
            const child = versions.get(field.ref);
            const blocked = descendants(members, field.ref);
            const referenced = workflow && blocked.size > 1;
            const shared = writes.filter((option) =>
              child?.tools.includes(toolRef(option)),
            );
            const row = id + "-" + i;
            return (
              <section
                key={field.id}
                aria-labelledby={row}
                className="grid min-w-0 gap-3 rounded-lg border p-3"
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <h4
                    id={row}
                    className="min-w-0 break-words text-sm font-medium"
                  >
                    {label(field.ref)}
                  </h4>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-sm"
                    disabled={referenced}
                    aria-label={t("remove", { name: label(field.ref) })}
                    onClick={() => {
                      for (const [n, other] of members.entries()) {
                        if (other.dependsOn?.includes(field.ref))
                          setValue(
                            `members.${n}.dependsOn`,
                            other.dependsOn.filter((ref) => ref !== field.ref),
                          );
                      }
                      remove(i);
                    }}
                  >
                    <Trash2 aria-hidden />
                  </Button>
                </div>
                {referenced && (
                  <p className="text-xs text-muted-foreground">{t("inUse")}</p>
                )}
                <div className="grid gap-2">
                  <Label htmlFor={row + "-task"}>{t("task")}</Label>
                  <Textarea
                    id={row + "-task"}
                    required
                    maxLength={4000}
                    rows={2}
                    {...register(`members.${i}.description`)}
                  />
                </div>
                {workflow && fields.length > 1 && (
                  <fieldset className="flex min-w-0 flex-wrap gap-3">
                    <legend className="text-sm font-medium">
                      {t("depends")}
                    </legend>
                    {members.map(
                      ({ ref }, n) =>
                        ref !== field.ref && (
                          <div
                            key={ref}
                            className="flex min-w-0 items-center gap-2"
                          >
                            <Checkbox
                              id={row + "-dep-" + n}
                              disabled={blocked.has(ref)}
                              checked={member.dependsOn?.includes(ref) ?? false}
                              onCheckedChange={(checked) => {
                                const deps = member.dependsOn ?? [];
                                setValue(
                                  `members.${i}.dependsOn`,
                                  checked
                                    ? [...deps, ref]
                                    : deps.filter((key) => key !== ref),
                                );
                              }}
                            />
                            <Label htmlFor={row + "-dep-" + n}>
                              {label(ref)}
                            </Label>
                          </div>
                        ),
                    )}
                  </fieldset>
                )}
                <div className="flex items-center gap-2">
                  <Checkbox
                    id={row + "-write"}
                    checked={member.allowWrites ?? false}
                    disabled={!shared.length && !member.allowWrites}
                    onCheckedChange={(checked) =>
                      setValue(`members.${i}.allowWrites`, checked)
                    }
                  />
                  <Label htmlFor={row + "-write"}>{t("write")}</Label>
                </div>
                {shared.length > 0 && (
                  <ul className="grid gap-1 text-xs text-muted-foreground">
                    {shared.map((option) => (
                      <li key={toolRef(option)}>
                        {t("sharedWrite", {
                          name: capabilityLabel(
                            i18n,
                            option.name,
                            option.title,
                          ),
                          version: option.version,
                        })}
                      </li>
                    ))}
                  </ul>
                )}
              </section>
            );
          })}
          <p className="text-sm text-muted-foreground">{t("writeHint")}</p>
          {workflow && members.length > 0 && (
            <AgentTeamGraph members={members} label={label} />
          )}
          <div className="grid gap-2">
            <Label htmlFor={id + "-tokens"}>{t("budget")}</Label>
            <Input
              id={id + "-tokens"}
              type="number"
              min={1}
              step={1}
              max={Number.MAX_SAFE_INTEGER}
              {...register("budget")}
            />
            <p className="text-sm text-muted-foreground">{t("budgetHint")}</p>
          </div>
        </>
      )}
    </fieldset>
  );
}

export function AgentTeamDetails({
  agent,
  agents,
}: {
  agent: Agent;
  agents: Agent[];
}) {
  const { t } = useTranslation("governance", {
    keyPrefix: "aiSettings.agents.team",
  });
  const { label } = useTeamLabels(agents);
  if (!agent.collaboration || !agent.subAgents) return null;
  return (
    <section className="grid min-w-0 gap-3 text-sm">
      <h4 className="font-medium">{t(agent.collaboration)}</h4>
      {agent.tokenBudget && (
        <p>{t("budgetValue", { tokens: agent.tokenBudget })}</p>
      )}
      {agent.collaboration === "workflow" && (
        <AgentTeamGraph members={agent.subAgents} label={label} />
      )}
      <ul className="grid divide-y rounded-md border">
        {agent.subAgents.map((member) => (
          <li key={member.ref} className="grid gap-1 p-3">
            <strong className="break-words">{label(member.ref)}</strong>
            <p className="whitespace-pre-wrap break-words">
              {member.description}
            </p>
            <p className="text-muted-foreground">
              {t(member.allowWrites ? "write" : "readOnly")}
            </p>
          </li>
        ))}
      </ul>
    </section>
  );
}
