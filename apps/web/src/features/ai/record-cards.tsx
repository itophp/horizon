import { useQuery } from "@tanstack/react-query";
import { ArrowUpRight, ClipboardList, FolderKanban } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { aiRunDetail } from "@/api/generated/baseline";
import type { AIRun } from "@/api/generated/models";
import { Badge } from "@/components/ui/badge";
import { buttonVariants } from "@/components/ui/button";
import {
  Card,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { useSession } from "@/features/identity/auth";
import { projectGet, projectTaskGet } from "@/lib/capabilities";
import { MemoryReview } from "./memory-review";
import { useAiKey } from "./shared";

type RecordCapability = "project.get" | "project.task.get";

function isRecordCapability(
  capability: string,
): capability is RecordCapability {
  return capability === "project.get" || capability === "project.task.get";
}

function isRecordId(id: unknown): id is number {
  return typeof id === "number" && Number.isSafeInteger(id) && id > 0;
}

async function readRecord(
  capability: RecordCapability,
  id: number,
  signal: AbortSignal,
) {
  if (capability === "project.get") {
    const { data } = await projectGet(id, signal);
    if (data?.id !== id || typeof data.name !== "string" || !data.name.trim())
      return null;
    return { title: data.name, status: data.status, route: `/projects/${id}` };
  }
  const { data } = await projectTaskGet(id, signal);
  if (
    data?.id !== id ||
    !isRecordId(data.projectId) ||
    typeof data.title !== "string" ||
    !data.title.trim()
  )
    return null;
  return {
    title: data.title,
    status: data.status,
    route: `/projects/${data.projectId}/tasks/${id}`,
  };
}

function RecordCard({
  capability,
  id,
}: {
  capability: RecordCapability;
  id: number;
}) {
  const { t, i18n } = useTranslation(["ai", "entity"]);
  const session = useSession();
  const query = useQuery({
    queryKey: useAiKey(
      "record-card",
      session.authorizationVersion ?? "",
      capability,
      id,
    ),
    queryFn: ({ signal }) => readRecord(capability, id, signal),
    retry: false,
  });
  if (!query.isSuccess || query.isFetching || !query.data) return null;

  const entity = capability === "project.get" ? "project" : "project_task";
  const Icon = entity === "project" ? FolderKanban : ClipboardList;
  const statusKey = `entity:${entity}.states.${query.data.status}`;
  return (
    <Card size="sm" className="w-full max-w-sm">
      <CardHeader>
        <CardDescription className="flex items-center gap-2 text-xs">
          <Icon aria-hidden="true" className="size-4" />
          {t(`entity:${entity}.label`)}
        </CardDescription>
        <CardTitle className="wrap-break-word">{query.data.title}</CardTitle>
        {i18n.exists(statusKey) && (
          <Badge variant="outline" className="mt-1">
            {t(statusKey)}
          </Badge>
        )}
      </CardHeader>
      <CardFooter>
        <Link
          className={buttonVariants({ variant: "outline", size: "sm" })}
          to={query.data.route}
        >
          {t("ai:recordCard.open")}
          <ArrowUpRight data-icon="inline-end" />
        </Link>
      </CardFooter>
    </Card>
  );
}

export function AIRecordCards({ run }: { run: AIRun }) {
  if (run.status !== "completed" && run.status !== "awaiting_approval")
    return null;
  const records = new Map<
    string,
    { capability: RecordCapability; id: number }
  >();
  for (const invocation of run.invocations) {
    const { capability, input, origin, status, version } = invocation;
    if (
      origin !== "agent" ||
      status !== "succeeded" ||
      version !== "1.0.0" ||
      !isRecordCapability(capability)
    )
      continue;
    const id = (input as { id?: unknown } | null | undefined)?.id;
    if (isRecordId(id)) records.set(`${capability}:${id}`, { capability, id });
  }
  return (
    <>
      <MemoryReview run={run} />
      {[...records].map(([key, reference]) => (
        <RecordCard key={key} {...reference} />
      ))}
    </>
  );
}

export function AssistantRecordCards({
  run,
  runId,
  tools,
}: {
  run?: AIRun;
  runId?: number;
  tools?: string[];
}) {
  const session = useSession();
  const query = useQuery({
    queryKey: useAiKey(
      "record-card-run",
      session.authorizationVersion ?? "",
      runId ?? 0,
    ),
    queryFn: async ({ signal }) => {
      if (!runId) return null;
      const response = await aiRunDetail(runId, { signal });
      return response.status === 200 && response.data.id === runId
        ? response.data
        : null;
    },
    enabled:
      !run &&
      Boolean(
        runId &&
        tools?.some(
          (name) => isRecordCapability(name) || name.startsWith("memory."),
        ),
      ),
    retry: false,
  });
  const resolved = run ?? query.data;
  return resolved ? <AIRecordCards run={resolved} /> : null;
}
