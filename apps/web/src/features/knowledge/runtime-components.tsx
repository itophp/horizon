import { ApiError } from "@/api/client/request";
import { errorText } from "@/features/identity/shared";
import { Alert } from "@/components/ui/alert";
import { PageControls } from "@/components/shared/page-controls";
import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useTranslation } from "react-i18next";
import { RefreshCw } from "lucide-react";
import type {
  KnowledgeQueryOutput,
  KnowledgeReadOutput,
} from "@/api/generated/capability-knowledge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import type {
  ComponentRegistry,
  ComponentRendererProps,
} from "@/features/application-runtime/protocol/component-registry";
import { useSession } from "@/features/identity/auth";
import { KnowledgeSearchForm } from "./search-form";
import { knowledgeEmbeddingError } from "./errors";

type Search = { keyword: string; cursors: number[]; beforeId?: number };

function KnowledgeSearch({
  props,
  data,
  dataMap,
  emit,
  events,
  readOnly,
}: ComponentRendererProps) {
  const { t } = useTranslation("knowledge");
  const session = useSession();
  const [reindexing, setReindexing] = useState(false);
  const [error, setError] = useState<ApiError>();
  const [rebuilt, setRebuilt] = useState(false);
  const keyword = (data as Search | undefined)?.keyword ?? "";

  async function reindex() {
    setReindexing(true);
    setError(undefined);
    setRebuilt(false);
    try {
      await emit(
        "reindex",
        {},
        {
          onError: (code, cause) => setError(cause ?? new ApiError(code, 400)),
          onOutcome: (status) => setRebuilt(status === "succeeded"),
        },
      );
    } finally {
      setReindexing(false);
    }
  }

  const embeddingError = knowledgeEmbeddingError(error?.code);

  return (
    <>
      {!readOnly && (
        <div className="flex flex-wrap items-start justify-between gap-3">
          {props.providerFilters !== true && (
            <KnowledgeSearchForm
              keyword={keyword}
              onSearch={(value) =>
                void emit("search", { keyword: value, cursors: [] })
              }
            />
          )}
          {events?.includes("reindex") &&
            session.permissions.includes("knowledge.reindex") && (
              <Button
                type="button"
                variant="outline"
                disabled={reindexing}
                onClick={() => void reindex()}
              >
                <RefreshCw
                  aria-hidden="true"
                  className={
                    reindexing ? "motion-safe:animate-spin" : undefined
                  }
                />
                {t(reindexing ? "reindex.busy" : "reindex.label")}
              </Button>
            )}
        </div>
      )}
      {error && (
        <Alert variant="destructive" className="text-sm text-destructive">
          {error.issue || !embeddingError
            ? errorText(error, t)
            : t(embeddingError)}{" "}
          {embeddingError && session.permissions.includes("ai.config.read") && (
            <Link className="underline" to="/ai-settings?tab=general">
              {t("governance:aiSettings.title")}
            </Link>
          )}
        </Alert>
      )}
      {rebuilt && typeof dataMap?._rebuilt === "number" && (
        <p role="status">{t("reindex.done", { count: dataMap._rebuilt })}</p>
      )}
    </>
  );
}

function KnowledgePagination({
  props,
  data,
  dataMap,
  dataRefreshing,
  emit,
  readOnly,
}: ComponentRendererProps) {
  const { t } = useTranslation(["knowledge", "admin"]);
  const [params, setParams] = useSearchParams();
  const result = data as KnowledgeQueryOutput | undefined;
  const search = dataMap?._search as Search | undefined;
  const currentCursor = Number(params.get("beforeId"));
  const history = (params.get("cursorHistory") ?? "")
    .split(",")
    .map(Number)
    .filter((cursor) => Number.isSafeInteger(cursor) && cursor > 0);
  const cursors =
    props.urlCursor === true
      ? currentCursor > 0
        ? [...history, currentCursor]
        : []
      : (search?.cursors ?? []);
  const next = result?.nextBeforeId;
  const canAdvance = next !== undefined && !cursors.includes(next);
  if (readOnly || (!cursors.length && !canAdvance)) return null;

  function move(nextCursors: number[]) {
    if (props.urlCursor === true) {
      setParams((previous) => {
        const next = new URLSearchParams(previous);
        const cursor = nextCursors.at(-1);
        const history = nextCursors.slice(0, -1);
        if (cursor) next.set("beforeId", String(cursor));
        else next.delete("beforeId");
        if (history.length) next.set("cursorHistory", history.join(","));
        else next.delete("cursorHistory");
        return next;
      });
      return;
    }
    void emit("page", {
      keyword: search?.keyword ?? "",
      cursors: nextCursors,
      beforeId: nextCursors.at(-1),
    });
  }

  return (
    <PageControls
      label={t("list.pagination")}
      previous={{
        label: t("admin:actions.previous"),
        disabled: !cursors.length || dataRefreshing,
        onClick: () => move(cursors.slice(0, -1)),
      }}
      next={{
        label: t("admin:actions.next"),
        disabled: !canAdvance || dataRefreshing,
        onClick: () => {
          if (next !== undefined) move([...cursors, next]);
        },
      }}
    />
  );
}

function KnowledgeDocumentText({ dataMap }: ComponentRendererProps) {
  const { t } = useTranslation("knowledge");
  const document = dataMap?.document as KnowledgeReadOutput | undefined;
  if (!document) return null;

  return (
    <Card render={<section />} variant="flush" className="p-5">
      <h2 className="mb-3 text-sm font-semibold">{t("create.content")}</h2>
      <p className="max-w-[80ch] whitespace-pre-wrap text-sm leading-relaxed [overflow-wrap:anywhere]">
        {document.content || t("detail.empty")}
      </p>
    </Card>
  );
}

export function registerKnowledgeComponents(registry: ComponentRegistry) {
  registry
    .register("knowledge-search", "1.0", KnowledgeSearch)
    .register("knowledge-pagination", "1.0", KnowledgePagination)
    .register("knowledge-document-text", "1.0", KnowledgeDocumentText);
}
