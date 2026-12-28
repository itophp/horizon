import { useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { ApiError } from "@/api/client/request";
import type {
  ApplicationRuntimeTableColumnsReadInput,
  ApplicationRuntimeTableColumnsSavePersonalInput,
  ApplicationRuntimeTableColumnsSuggestInput,
} from "@/api/generated/capability-table-columns";
import type { RuntimeAIFormAssistant } from "@/api/generated/runtime";
import { runtimeExecute } from "@/lib/capabilities";
import { AIFormAssistant } from "./ai-form-assistant";

type Column =
  ApplicationRuntimeTableColumnsSavePersonalInput["columns"][number];

const action = "application.runtime.tableColumns.suggest";
const assistant: RuntimeAIFormAssistant = {
  labelKey: "columns.aiFill",
  action,
  inputFields: ["sourceText"],
  targetFields: ["name", "output", "prompt", "labels"],
  prompt: "",
};

function fieldValue(column: Column, field: string) {
  if (field === "labels") return column.labels?.join("\n");
  if (field === "name" || field === "prompt" || field === "output")
    return column[field];
}

export function TableColumnAssistant({
  input,
  column,
  update,
  disabled,
}: {
  input: ApplicationRuntimeTableColumnsReadInput;
  column: Column;
  update: (changes: Partial<Column>) => void;
  disabled: boolean;
}) {
  const { t, i18n } = useTranslation("runtime");
  const [description, setDescription] = useState("");
  // The assistant compares against the latest draft when a request completes.
  const latest = useRef(column);
  useLayoutEffect(() => {
    latest.current = column;
  }, [column]);

  return (
    <AIFormAssistant
      spec={assistant}
      showLabel
      allowAttachments={false}
      hint={t("columns.aiFillHint")}
      draftSource={{
        label: t("columns.aiDescription"),
        value: description,
        maxLength: 2000,
        onChange: setDescription,
      }}
      request={async () => {
        const payload: ApplicationRuntimeTableColumnsSuggestInput = {
          ...input,
          sourceText: description.trim(),
          locale: i18n.resolvedLanguage === "zh-CN" ? "zh-CN" : "en",
        };
        const requestId = crypto.randomUUID();
        const result = await runtimeExecute(
          action,
          "1.0.0",
          payload,
          requestId,
          requestId,
        );
        if (result.status !== "succeeded") throw ApiError.fromResult(result);
        return { data: result.data, invocationId: result.invocationId };
      }}
      current={(field) =>
        field === "sourceText" ? description : fieldValue(column, field)
      }
      currentValue={(field) => fieldValue(latest.current, field)}
      label={(field) => t(`columns.${field}`)}
      canApply={() => !disabled}
      apply={({ field, value }) => {
        if (field === "name") update({ name: value });
        if (field === "prompt") update({ prompt: value });
        if (field === "output" && (value === "text" || value === "label"))
          update({ output: value });
        if (field === "labels") update({ labels: value.split("\n") });
      }}
      disabled={disabled}
    />
  );
}
