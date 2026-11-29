import { useState } from "react";
import { Link } from "react-router";
import { useTranslation } from "react-i18next";
import { ChevronLeft, ChevronRight, RefreshCw } from "lucide-react";
import type {
  KnowledgeQueryOutput,
  KnowledgeReadOutput,
} from "@/api/generated/capability-knowledge";
import { Button } from "@/components/ui/button";
import type {
  ComponentRegistry,
  ComponentRendererProps,
} from "@/features/application-runtime/protocol/component-registry";
import { useSession } from "@/features/identity/auth";
import { KnowledgeSearchForm } from "./search-form";
import { knowledgeEmbeddingError } from "./errors";

type Search = { keyword: string; cursors: number[]; beforeId?: number };

function KnowledgeSearch({
  data,
  dataMap,
  emit,
  events,
  readOnly,
}: ComponentRendererProps) {
  const { t } = useTranslation("knowledge");
  const session = useSession();
  const [reindexing, setReindexing] = useState(false);
  const [error, setError] = useState<string>();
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
          onError: setError,
          onOutcome: (status) => setRebuilt(status === "succeeded"),
        },
      );
    } finally {
      setReindexing(false);
    }
  }

  const embeddingError = knowledgeEmbeddingError(error);

  return (
    <>
      {!readOnly && (
        <div className="flex flex-wrap items-start justify-between gap-3">
          <KnowledgeSearchForm
            keyword={keyword}
            onSearch={(value) =>
              void emit("search", { keyword: value, cursors: [] })
            }
          />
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
        <p className="text-sm text-destructive" role="alert">
          {t(embeddingError ?? "errors.failed")}{" "}
          {embeddingError && session.permissions.includes("ai.config.read") && (
            <Link className="underline" to="/ai-settings?tab=general">
              {t("governance:aiSettings.title")}
            </Link>
          )}
        </p>
      )}
      {rebuilt && typeof dataMap?._rebuilt === "number" && (
        <p role="status">{t("reindex.done", { count: dataMap._rebuilt })}</p>
      )}
    </>
  );
}

function KnowledgePagination({
  data,
  dataMap,
  dataRefreshing,
  emit,
  readOnly,
}: ComponentRendererProps) {
  const { t } = useTranslation(["knowledge", "admin"]);
  const result = data as KnowledgeQueryOutput | undefined;
  const search = dataMap?._search as Search | undefined;
  const cursors = search?.cursors ?? [];
  const next = result?.nextBeforeId;
  const canAdvance = next !== undefined && !cursors.includes(next);
  if (readOnly || (!cursors.length && !canAdvance)) return null;

  function move(nextCursors: number[]) {
    void emit("page", {
      keyword: search?.keyword ?? "",
      cursors: nextCursors,
      beforeId: nextCursors.at(-1),
    });
  }

  return (
    <nav className="flex justify-end gap-2" aria-label={t("list.pagination")}>
      <Button
        type="button"
        variant="outline"
        disabled={!cursors.length || dataRefreshing}
        onClick={() => move(cursors.slice(0, -1))}
      >
        <ChevronLeft aria-hidden="true" />
        {t("admin:actions.previous")}
      </Button>
      <Button
        type="button"
        variant="outline"
        disabled={!canAdvance || dataRefreshing}
        onClick={() => next !== undefined && move([...cursors, next])}
      >
        {t("admin:actions.next")}
        <ChevronRight aria-hidden="true" />
      </Button>
    </nav>
  );
}

function KnowledgeDocumentText({ dataMap }: ComponentRendererProps) {
  const { t } = useTranslation("knowledge");
  const document = dataMap?.document as KnowledgeReadOutput | undefined;
  if (!document) return null;

  return (
    <section className="admin-panel p-5">
      <h2 className="mb-3 text-sm font-semibold">{t("create.content")}</h2>
      <p className="max-w-[80ch] whitespace-pre-wrap text-sm leading-relaxed [overflow-wrap:anywhere]">
        {document.content || t("detail.empty")}
      </p>
    </section>
  );
}

export function registerKnowledgeComponents(registry: ComponentRegistry) {
  registry
    .register("knowledge-search", "1.0", KnowledgeSearch)
    .register("knowledge-pagination", "1.0", KnowledgePagination)
    .register("knowledge-document-text", "1.0", KnowledgeDocumentText);
}
