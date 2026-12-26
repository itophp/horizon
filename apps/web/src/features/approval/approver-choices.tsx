import { useTranslation } from "react-i18next";
import { z } from "zod";
import { DirectoryReference } from "@/features/application-runtime/protocol/directory-reference";
import type { Evaluation } from "./step-display";

export const choicesSchema = z.array(
  z.object({
    nodeId: z.string(),
    accountIds: z.array(z.number()),
  }),
);
export type Choices = z.infer<typeof choicesSchema>;

export function PeoplePicker({
  selected,
  label,
  addLabel,
  source,
  disabled,
  onChange,
}: {
  selected: number[];
  label: string;
  addLabel: string;
  source: ReturnType<Evaluation["source"]>;
  disabled: boolean;
  onChange: (ids: number[]) => void;
}) {
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      {[...selected, 0].map((id, index) => (
        <DirectoryReference
          key={`${index}-${id}`}
          id={id}
          label={id || !selected.length ? label : addLabel}
          disabled={disabled}
          source={source}
          onChange={(next) => {
            const ids = [...selected];
            if (next) ids[index] = next;
            else ids.splice(index, 1);
            onChange(ids);
          }}
        />
      ))}
    </div>
  );
}

export function ApproverChoices({
  evaluation,
  node,
  choices,
  onChange,
  disabled,
}: {
  evaluation: Evaluation;
  node: Evaluation["nodes"][number];
  choices: Choices;
  onChange: (choices: Choices) => void;
  disabled: boolean;
}) {
  const { t } = useTranslation("approval");
  const { nodeId, name, step } = node;
  const title = name.trim() || t("templateStep", { index: step });
  const selected =
    choices.find((choice) => choice.nodeId === nodeId)?.accountIds ?? [];
  const source = evaluation.source({ nodeId });
  function update(accountIds: number[]) {
    const remaining = choices.filter((choice) => choice.nodeId !== nodeId);
    onChange(
      accountIds.length ? [...remaining, { nodeId, accountIds }] : remaining,
    );
  }
  return (
    <fieldset className="min-w-0">
      <legend className="sr-only">{title}</legend>
      {node.mode === "single" ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <DirectoryReference
            id={selected[0] ?? 0}
            label={t("route.chooseOne", { name: title })}
            source={source}
            disabled={disabled}
            onChange={(id) => update(id ? [id] : [])}
          />
        </div>
      ) : (
        <PeoplePicker
          selected={selected}
          label={t("chooseForStep", { name: title })}
          addLabel={t("addChoice", { name: title })}
          source={source}
          disabled={disabled}
          onChange={update}
        />
      )}
    </fieldset>
  );
}
