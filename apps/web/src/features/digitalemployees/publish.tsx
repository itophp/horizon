import { useState, useId } from "react";
import { useTranslation } from "react-i18next";
import { capabilityLabel } from "@/lib/capability";
import {
  toolRef,
  useAgentToolCatalog,
} from "@/features/application-runtime/protocol/ai-agent-tool-picker";
import { Label } from "@/components/ui/label";
import {
  Combobox,
  ComboboxChips,
  ComboboxChip,
  ComboboxChipsInput,
  ComboboxContent,
  ComboboxList,
  ComboboxItem,
  ComboboxEmpty,
  useComboboxAnchor,
} from "@/components/ui/combobox";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useForm, useWatch } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";

import { Check, Send, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { FormField } from "@/components/shared/form-field";
import { EditorDialog } from "@/components/shared/editor-dialog";
import { ErrorBanner } from "@/components/shared/feedback";
import { useEmployeeText } from "./labels";
import { execute, type Agent } from "./workspace-api";
import { runtimeRead } from "@/lib/capabilities";
import { useAiKey } from "@/features/ai/shared";
import { useWorkspaceActive } from "@/features/application-runtime/workspace";
import type {
  AiConfigAgentPublishInput,
  AiConfigAgentPublishOutput,
  AiConfigReadOutput,
} from "@/api/generated/capability-ai-config";

const publishSchema = z.object({
  name: z.string().trim().min(1, "required").max(100),
  instruction: z.string().trim().min(1, "required").max(4000),
  tools: z.array(z.string()),
});
type PublishFields = z.infer<typeof publishSchema>;
const readAI = () =>
  runtimeRead("ai.config.read", {}) as Promise<AiConfigReadOutput>;

export function PublishLead({
  published,
}: {
  published: (agent?: Agent) => void;
}) {
  const label = useEmployeeText();
  const client = useQueryClient();
  const active = useWorkspaceActive();
  const key = useAiKey();
  const [confirm, setConfirm] = useState<PublishFields>();
  const form = useForm<PublishFields>({
    resolver: zodResolver(publishSchema),
    defaultValues: { name: "", instruction: "", tools: [] },
  });
  const anchor = useComboboxAnchor();
  const fieldId = useId();
  const { i18n } = useTranslation("digitalEmployees");
  const { catalog } = useAgentToolCatalog(active);
  const selected = useWatch({ control: form.control, name: "tools" });
  const limit = catalog.data?.agentToolLimit;
  const choices = (catalog.data?.agentToolOptions ?? [])
    .filter((option) => !option.name.startsWith("digitalEmployee."))
    .map((option) => ({
      value: toolRef(option),
      label: label("version", {
        name: label("team.action", {
          name: capabilityLabel(i18n, option.name, option.title),
          access: label(option.write ? "writeAction" : "readAction"),
        }),
        version: option.version,
      }),
    }));
  const picked = choices.filter((item) => selected.includes(item.value));
  const unresolved = selected.length !== picked.length;
  const publish = useMutation({
    retry: false,
    mutationFn: async (input: PublishFields) => {
      const before = await readAI();
      const payload: AiConfigAgentPublishInput = {
        baseRevision: before.revision,
        ...input,
        modelProfile: "",
        maxIterations: 5,
        sceneOnly: false,
        allTools: false,
        contextSources: [],
      };
      const result = await execute<AiConfigAgentPublishOutput>(
        "ai.config.agent.publish",
        payload,
        crypto.randomUUID(),
      );
      void client.invalidateQueries({ queryKey: key });
      // Publication returns only the new catalog revision. Link the new version
      // only when we can identify one new, matching Agent in that revision.
      return {
        revision: result.revision,
        ids: new Set(before.agents?.map((agent) => agent.id)),
        input,
      };
    },
  });
  const resolve = useMutation({
    retry: false,
    mutationFn: async ({
      revision,
      ids,
      input,
    }: NonNullable<typeof publish.data>) => {
      const after = await readAI();
      const added = after.agents?.filter(
        (item) =>
          !ids.has(item.id) &&
          item.version === 1 &&
          item.name === input.name &&
          item.instruction === input.instruction &&
          !item.allTools &&
          (item.tools?.length ?? 0) === input.tools.length &&
          input.tools.every((ref) => item.tools?.includes(ref)),
      );
      if (after.revision === revision && added?.length === 1)
        return { name: input.name, ref: added[0].id + "@1" };
    },
    onSuccess: (agent) => {
      if (agent) published(agent);
    },
  });
  const busy = publish.isPending || resolve.isPending;
  return (
    <Card size="sm" className="px-3">
      <form
        className="grid gap-3"
        onSubmit={form.handleSubmit((values) => setConfirm(values))}
      >
        <FormField
          label={label("team.newName")}
          error={form.formState.errors.name?.message}
        >
          <Input maxLength={100} {...form.register("name")} />
        </FormField>
        <FormField
          label={label("instruction")}
          error={form.formState.errors.instruction?.message}
        >
          <Textarea maxLength={4000} {...form.register("instruction")} />
        </FormField>
        <div className="grid gap-2">
          <Label htmlFor={fieldId}>{label("team.tools")}</Label>
          <p className="text-sm text-muted-foreground">
            {label("team.toolsHint")}
          </p>
          {catalog.error && (
            <ErrorBanner
              error={catalog.error}
              onRetry={() => void catalog.refetch()}
            />
          )}
          <Combobox
            multiple
            items={choices}
            value={picked}
            disabled={catalog.isPending || catalog.isError}
            itemToStringLabel={(item) => item.label}
            itemToStringValue={(item) => item.value}
            isItemEqualToValue={(a, b) => a.value === b.value}
            onValueChange={(items) =>
              form.setValue(
                "tools",
                items.map((item) => item.value),
              )
            }
          >
            <ComboboxChips ref={anchor}>
              {picked.map((item) => (
                <ComboboxChip key={item.value} aria-label={item.label}>
                  {item.label}
                </ComboboxChip>
              ))}
              <ComboboxChipsInput
                id={fieldId}
                placeholder={label("sourceSearch")}
              />
            </ComboboxChips>
            <ComboboxContent anchor={anchor}>
              <ComboboxEmpty>{label("nothingFound")}</ComboboxEmpty>
              <ComboboxList>
                {(item: (typeof choices)[number]) => (
                  <ComboboxItem
                    key={item.value}
                    value={item}
                    disabled={
                      !selected.includes(item.value) &&
                      (limit === undefined || selected.length >= limit)
                    }
                  >
                    {item.label}
                  </ComboboxItem>
                )}
              </ComboboxList>
            </ComboboxContent>
          </Combobox>
          {unresolved && <p role="alert">{label("missingSource")}</p>}
        </div>
        <Button
          type="submit"
          variant="outline"
          className="justify-self-start"
          disabled={busy || publish.isSuccess || unresolved}
        >
          <Send />
          {label("team.publish")}
        </Button>
      </form>
      <EditorDialog
        open={Boolean(confirm) && active}
        onOpenChange={(open) => {
          if (!open && !busy) setConfirm(undefined);
        }}
        title={label("team.confirm", { name: confirm?.name ?? "" })}
        description={label("team.confirmHint")}
      >
        <p className="max-h-48 overflow-auto text-sm whitespace-pre-wrap">
          {confirm?.instruction}
        </p>
        {confirm && (
          <p className="text-sm">
            {confirm.tools.length
              ? picked.map((item) => item.label).join(", ")
              : label("team.noTools")}
          </p>
        )}
        {publish.error && <ErrorBanner error={publish.error} />}
        {resolve.error && <ErrorBanner error={resolve.error} />}
        {publish.isSuccess && !busy && (
          <p role="status">{label("team.published")}</p>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={() =>
              publish.isSuccess ? published() : setConfirm(undefined)
            }
          >
            <X />
            {label(publish.isSuccess ? "team.select" : "cancel")}
          </Button>
          {!publish.isSuccess && (
            <Button
              type="button"
              disabled={busy}
              onClick={() =>
                confirm &&
                !unresolved &&
                publish.mutate(confirm, {
                  onSuccess: (data) => resolve.mutate(data),
                })
              }
            >
              <Check />
              {label("team.confirmButton")}
            </Button>
          )}
        </div>
      </EditorDialog>
    </Card>
  );
}
