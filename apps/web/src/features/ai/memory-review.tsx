import { useId, useState } from "react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useTranslation } from "react-i18next";
import { BookOpen, ChevronDown } from "lucide-react";
import type { AIRun } from "@/api/generated/models";
import { ApiError } from "@/api/client/request";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsibleContent,
} from "@/components/ui/collapsible";
import { Textarea } from "@/components/ui/textarea";
import { Checkbox } from "@/components/ui/checkbox";
import { Label } from "@/components/ui/label";
import { Input } from "@/components/ui/input";
import { useSession } from "@/features/identity/auth";
import { errorText } from "@/features/identity/shared";
import { useAiKey } from "./shared";
import {
  memoryGet,
  memorySources,
  memoryList,
  memoryCorrect,
  memoryArchive,
  memoryCreate,
  projectMemoryGet,
  projectMemorySources,
  projectMemoryCorrect,
  projectMemoryArchive,
  groupMemoryGet,
  groupMemorySources,
  groupMemoryCorrect,
  groupMemoryArchive,
  entityMemoryGet,
  entityMemorySources,
  entityMemoryCorrect,
  entityMemoryArchive,
  type MemoryItem,
} from "@/lib/capabilities";

const id = z.number().int().positive();
const selectors = {
  item: z.object({ id }),
  project: z.object({ id, projectId: id }),
  group: z.object({
    id,
    scopeId: id,
    scopeType: z.enum(["department", "organization"]),
  }),
  entity: z.object({
    id,
    scopeId: id,
    scopeType: z.literal("business_entity"),
    resourceType: z.string(),
  }),
};
type Reference = z.infer<(typeof selectors)[keyof typeof selectors]>;
function kind(ref: Reference): "item" | "group" | "entity" | "project" {
  if ("projectId" in ref) return "project";
  if ("resourceType" in ref) return "entity";
  if ("scopeType" in ref) return "group";
  return "item";
}
function getItem(ref: Reference) {
  if ("projectId" in ref) return projectMemoryGet(ref.projectId, ref.id);
  if ("resourceType" in ref) return entityMemoryGet(ref);
  if ("scopeType" in ref) return groupMemoryGet(ref);
  return memoryGet(ref.id);
}
function hits(run: AIRun) {
  const found = new Map<number, Reference>();
  for (const call of run.invocations) {
    if (call.origin !== "agent" || call.status !== "succeeded") continue;
    for (const [scope, selector] of Object.entries(selectors)) {
      if (call.capability !== "memory." + scope + ".get") continue;
      const parsed = selector.parse(call.input);
      found.set(parsed.id, parsed);
    }
  }
  return [...found.values()];
}

// Only extract explicit user statements. The suggestion stays local until reviewed.
export function memorySuggestion(question: string) {
  const match = question.match(
    /(?:^|[。！？!?\n]\s*)(?:请记住|记住|我的偏好是|以后请|今后请|经验总结|纠正一下|please remember(?: that)?|remember that|i prefer|lesson learned|from now on)[，,:：\s]*([^。！？!?\n]+)/iu,
  );
  if (
    !match ||
    /密码|口令|密钥|验证码|令牌|password|secret|token|api[_ -]?key|bearer|https?:\/\/|PRIVATE KEY/iu.test(
      match[1],
    )
  )
    return;
  const summary = match[1].trim();
  if (!summary || summary.length > 4000) return;
  return { title: Array.from(summary).slice(0, 40).join(""), summary };
}

const draftSchema = z.object({
  title: z.string().trim().min(1).max(200),
  summary: z.string().trim().max(4000),
});
type Draft = z.infer<typeof draftSchema>;
type Existing = { ref: Reference; item: MemoryItem };
function ReviewForm({
  initial,
  existing,
  run,
}: {
  initial: Draft;
  existing?: Existing;
  run: AIRun;
}) {
  const { t } = useTranslation("ai");
  const session = useSession();
  const [dismissed, dismiss] = useState(false);
  const styleId = useId();
  const [responsePreference, setResponsePreference] = useState(false);
  const form = useForm<Draft>({
    resolver: zodResolver(draftSchema),
    defaultValues: initial,
  });
  const prefix = "memory." + (existing ? kind(existing.ref) : "item") + ".";
  const canEdit = session.permissions.includes(
    prefix + (existing ? "correct" : "create"),
  );
  const canArchive =
    existing && session.permissions.includes(prefix + "archive");
  const save = useMutation({
    mutationFn: async (value: Draft | null) => {
      if (!existing) {
        if (!value) return;
        await memoryCreate({
          ...value,
          confirmed: true,
          partition: "agent",
          memoryType: responsePreference ? "response_preference" : "preference",
          sourceEventId: "run:" + run.id + ":completed",
        });
        return;
      }
      const { ref, item } = existing;
      const { version } = item;
      const update = { version, confirmed: true };
      if ("projectId" in ref) {
        if (value) await projectMemoryCorrect({ ...ref, ...update, ...value });
        else await projectMemoryArchive(ref.projectId, ref.id, version);
      } else if ("resourceType" in ref) {
        if (value) await entityMemoryCorrect({ ...ref, ...update, ...value });
        else await entityMemoryArchive({ ...ref, version });
      } else if ("scopeType" in ref) {
        if (value) await groupMemoryCorrect({ ...ref, ...update, ...value });
        else await groupMemoryArchive({ ...ref, version });
      } else if (value) await memoryCorrect({ ...ref, ...update, ...value });
      else await memoryArchive(ref.id, version);
    },
  });
  if (dismissed) return null;
  if (save.isSuccess)
    return (
      <p role="status">
        {t(save.variables === null ? "memory.archived" : "memory.saved")}
      </p>
    );
  return (
    <form
      className="grid gap-2 rounded-md border bg-background p-3"
      onSubmit={form.handleSubmit((value) => save.mutate(value))}
    >
      <span className="font-medium">
        {existing ? t(`memory.${kind(existing.ref)}`) : t("memory.suggestion")}
      </span>
      {existing && session.permissions.includes(prefix + "sources") && (
        <Collapsible>
          <CollapsibleTrigger
            render={<Button type="button" size="sm" variant="ghost" />}
          >
            {t("memory.sources")}
          </CollapsibleTrigger>
          <CollapsibleContent>
            <Sources reference={existing.ref} />
          </CollapsibleContent>
        </Collapsible>
      )}
      {canEdit ? (
        <>
          <Input
            aria-label={t("memory.title")}
            maxLength={200}
            {...form.register("title")}
          />
          <Textarea
            aria-label={t("memory.summary")}
            maxLength={4000}
            {...form.register("summary")}
          />
        </>
      ) : (
        <>
          <strong>{initial.title}</strong>
          <p>{initial.summary}</p>
        </>
      )}
      {!existing && (
        <div className="flex items-center gap-2">
          <Checkbox
            id={styleId}
            checked={responsePreference}
            onCheckedChange={setResponsePreference}
          />
          <Label htmlFor={styleId}>{t("memory.globalStyle")}</Label>
        </div>
      )}
      {existing?.item.memoryType === "response_preference" &&
        kind(existing.ref) === "item" && <p>{t("memory.globalStyle")}</p>}
      {form.formState.errors.title && (
        <p role="alert">{t("memory.titleRequired")}</p>
      )}
      <div className="flex flex-wrap gap-2">
        {canEdit && (
          <Button type="submit" size="sm" disabled={save.isPending}>
            {t(
              existing?.item.verificationStatus === "confirmed"
                ? "memory.update"
                : "memory.confirm",
            )}
          </Button>
        )}
        {canArchive && (
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={save.isPending}
            onClick={() => save.mutate(null)}
          >
            {t("memory.archive")}
          </Button>
        )}
        {!existing && (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            disabled={save.isPending}
            onClick={() => dismiss(true)}
          >
            {t("memory.skip")}
          </Button>
        )}
      </div>
      {save.isError && (
        <p role="alert">
          {!existing &&
          save.error instanceof ApiError &&
          save.error.code === "not_found"
            ? t("memory.sourceUnavailable")
            : errorText(save.error, t)}
        </p>
      )}
    </form>
  );
}

function Sources({ reference }: { reference: Reference }) {
  const { t } = useTranslation("ai");
  const session = useSession();
  const query = useQuery({
    queryKey: useAiKey(
      "memory-sources",
      session.authorizationVersion ?? "",
      reference.id,
    ),
    queryFn: async () => {
      if ("projectId" in reference)
        return (await projectMemorySources(reference.projectId, reference.id))
          .data.sources;
      if ("resourceType" in reference)
        return (await entityMemorySources(reference)).data.sources;
      if ("scopeType" in reference)
        return (await groupMemorySources(reference)).data.sources;
      return (await memorySources(reference.id)).data.sources;
    },
    retry: false,
    gcTime: 0,
  });
  if (query.isError) return <p role="alert">{errorText(query.error, t)}</p>;
  if (query.isPending) return <p role="status">{t("memory.loading")}</p>;
  if (!query.data.length) return <p>{t("memory.noSource")}</p>;
  return (
    <ul>
      {query.data.map((source) => (
        <li key={source.eventId} className="break-all">
          {t("memory.sourceEvent", {
            type: source.eventType,
            id: source.eventId,
            time: source.occurredAt,
          })}
        </li>
      ))}
    </ul>
  );
}

function Source({ reference, run }: { reference: Reference; run: AIRun }) {
  const session = useSession();
  const { t } = useTranslation("ai");
  const query = useQuery({
    queryKey: useAiKey(
      "memory",
      session.authorizationVersion ?? "",
      reference.id,
    ),
    queryFn: async () => (await getItem(reference)).data,
    retry: false,
    gcTime: 0,
  });
  if (query.isError) return <p role="alert">{errorText(query.error, t)}</p>;
  if (query.isPending) return <p role="status">{t("memory.loading")}</p>;
  const item = query.data;
  return (
    <ReviewForm
      key={item.version}
      initial={{ title: item.title, summary: item.summary }}
      existing={{ ref: reference, item }}
      run={run}
    />
  );
}

function Pending({ run }: { run: AIRun }) {
  const session = useSession();
  const { t } = useTranslation("ai");
  const query = useQuery({
    queryKey: useAiKey("pending-memory", session.authorizationVersion ?? ""),
    queryFn: async () => {
      const items: MemoryItem[] = [];
      let beforeId: number | undefined;
      for (;;) {
        const { data } = await memoryList({ limit: 100, beforeId });
        items.push(
          ...data.items.filter(
            (x) =>
              x.partition !== "activity" &&
              x.verificationStatus === "unverified",
          ),
        );
        if (data.items.length < 100) return items;
        beforeId = data.items[data.items.length - 1].id;
      }
    },
    gcTime: 0,
    retry: false,
  });
  if (query.isError) return <p role="alert">{errorText(query.error, t)}</p>;
  if (query.isPending) return <p role="status">{t("memory.loading")}</p>;
  return query.data.length ? (
    query.data.map((item) => (
      <ReviewForm
        key={item.id}
        initial={{ title: item.title, summary: item.summary }}
        existing={{ item, ref: { id: item.id } }}
        run={run}
      />
    ))
  ) : (
    <p>{t("memory.empty")}</p>
  );
}

export function MemoryReview({ run }: { run: AIRun }) {
  const { t } = useTranslation("ai");
  const { permissions } = useSession();
  if (run.status !== "completed" || run.origin !== "human-ui") return null;
  const refs = hits(run);
  const suggestion = permissions.includes("memory.item.create")
    ? memorySuggestion(run.question)
    : undefined;
  const canReview =
    permissions.includes("memory.item.list") &&
    permissions.includes("memory.item.correct");
  if (!refs.length && !suggestion && !canReview) return null;
  return (
    <Collapsible className="my-2 text-sm" defaultOpen={!!suggestion}>
      <CollapsibleTrigger
        render={
          <Button variant="ghost" size="sm" className="text-muted-foreground" />
        }
      >
        <BookOpen />
        {refs.length
          ? t("memory.used", { count: refs.length })
          : suggestion
            ? t("memory.suggestion")
            : t("memory.review")}
        <ChevronDown />
      </CollapsibleTrigger>
      <CollapsibleContent className="grid gap-2 pt-1">
        {suggestion && <ReviewForm initial={suggestion} run={run} />}
        {refs.map((ref) => (
          <Source key={ref.id} reference={ref} run={run} />
        ))}
        {canReview && (
          <Collapsible>
            <CollapsibleTrigger render={<Button size="sm" variant="outline" />}>
              {t("memory.pending")}
            </CollapsibleTrigger>
            <CollapsibleContent className="grid gap-2 pt-2">
              <Pending run={run} />
            </CollapsibleContent>
          </Collapsible>
        )}
      </CollapsibleContent>
    </Collapsible>
  );
}
