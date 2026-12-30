import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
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
import { useEmployeeText } from "./aiva";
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
});
type PublishFields = z.infer<typeof publishSchema>;
const readAI = () =>
  runtimeRead("ai.config.read", {}) as Promise<AiConfigReadOutput>;

export function PublishLead({
  instruction,
  published,
}: {
  instruction: string;
  published: (agent?: Agent) => void;
}) {
  const label = useEmployeeText();
  const client = useQueryClient();
  const active = useWorkspaceActive();
  const key = useAiKey();
  const [confirm, setConfirm] = useState<PublishFields>();
  const form = useForm<PublishFields>({
    resolver: zodResolver(publishSchema),
    defaultValues: { name: "", instruction },
  });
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
        tools: [],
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
          item.instruction === input.instruction,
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
        <Button
          type="submit"
          variant="outline"
          className="justify-self-start"
          disabled={busy || publish.isSuccess}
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
