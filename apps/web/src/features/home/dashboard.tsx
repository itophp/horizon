import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { AlertTriangle, Check, RefreshCw, Settings2, X } from "lucide-react";
import { ApiError } from "@/api/client/request";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Spinner } from "@/components/ui/spinner";
import {
  ErrorBanner,
  Loading,
  SuccessNotice,
} from "@/components/shared/feedback";
import { useHomeLayout, useSaveHome, type HomeSlot } from "./api";
import { HomeAssistant } from "./home-assistant";
import { LayoutEditor, ProposalChanges } from "./layout-editor";
import { WidgetGrid } from "./widget";
import "./home.css";

type Draft = {
  source: "manual" | "assistant";
  revision: string;
  items: HomeSlot[];
  operationKey: string;
};

function changed(previous: HomeSlot[], next: HomeSlot[]) {
  return (
    previous.length !== next.length ||
    previous.some(
      (slot, i) =>
        slot.key !== next[i].key ||
        slot.version !== next[i].version ||
        slot.size !== next[i].size,
    )
  );
}

export function Dashboard({ canUseAI }: { canUseAI: boolean }) {
  const { t } = useTranslation();
  const [draft, setDraft] = useState<Draft>();
  const query = useHomeLayout(!!draft);
  const save = useSaveHome();
  const layout = query.error ? undefined : query.data;
  // The layout query refreshes while editing. Never rebase an old proposal
  // onto a new catalog or send a new revision with the previous draft.
  const stale =
    draft &&
    (draft.revision !== layout?.revision ||
      (save.error instanceof ApiError && save.error.code === "conflict"));
  const preview = stale ? undefined : draft;
  const proposal = preview?.source === "assistant";
  const dirty = layout && preview && changed(layout.items, preview.items);
  const busy = save.isPending;
  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    if (proposal) heading.current?.focus();
  }, [proposal]);

  function edit(items: HomeSlot[], source: Draft["source"]) {
    if (!layout || busy || (source === "assistant" && draft)) return;
    if (draft && !changed(draft.items, items)) return;
    save.reset();
    setDraft({
      items,
      source,
      revision: layout.revision,
      operationKey: crypto.randomUUID(),
    });
  }

  function cancel() {
    setDraft(undefined);
    save.reset();
  }

  function apply() {
    if (!preview || busy) return;
    const { revision, items, operationKey } = preview;
    save.mutate(
      { revision, items, operationKey },
      { onSuccess: () => setDraft(undefined) },
    );
  }

  return (
    <>
      {canUseAI && (
        <HomeAssistant
          layout={layout}
          disabled={!!draft || busy}
          onPropose={(items) => edit(items, "assistant")}
        />
      )}
      <section
        className="protocol-layout protocol-stack home-dashboard"
        aria-label={t("navigation:dashboard.title")}
      >
        <div className="home-section-bar">
          <h2 ref={heading} tabIndex={-1}>
            {t("navigation:dashboard.title")}
          </h2>
          {layout && !draft && layout.widgets.length > 0 && (
            <Button
              type="button"
              variant="outline"
              onClick={() => edit(layout.items, "manual")}
            >
              <Settings2 aria-hidden />
              {t("navigation:dashboard.edit")}
            </Button>
          )}
          {layout && preview && (
            <div className="home-controls">
              <Button
                type="button"
                variant="ghost"
                disabled={busy}
                onClick={cancel}
              >
                <X aria-hidden />
                {t("navigation:dashboard.cancel")}
              </Button>
              <Button type="button" disabled={busy || !dirty} onClick={apply}>
                {busy ? <Spinner aria-hidden /> : <Check aria-hidden />}
                {t(
                  proposal
                    ? "navigation:dashboard.apply"
                    : "navigation:dashboard.save",
                )}
              </Button>
            </div>
          )}
        </div>
        {query.error && (
          <ErrorBanner
            error={query.error}
            onRetry={() => void query.refetch()}
          />
        )}
        {query.isPending && <Loading />}
        {save.isSuccess && (
          <SuccessNotice
            message={t("navigation:dashboard.saved")}
            onClose={save.reset}
          />
        )}
        {layout && stale && !busy && (
          <Alert variant="destructive" className="home-conflict">
            <AlertTriangle aria-hidden />
            <span>{t("navigation:dashboard.conflict")}</span>
            <Button type="button" variant="outline" onClick={cancel}>
              <RefreshCw aria-hidden />
              {t("navigation:dashboard.discard")}
            </Button>
          </Alert>
        )}
        {layout && preview && (
          <>
            {save.error && <ErrorBanner error={save.error} />}
            {proposal && !dirty ? (
              <p role="status">{t("navigation:dashboard.unchanged")}</p>
            ) : proposal ? (
              <ProposalChanges layout={layout} items={preview.items} />
            ) : (
              <LayoutEditor
                layout={layout}
                items={preview.items}
                busy={busy}
                onChange={(items) => edit(items, "manual")}
              />
            )}
            <h3>{t("navigation:dashboard.preview")}</h3>
          </>
        )}
        {layout && (
          <WidgetGrid layout={layout} items={preview?.items ?? layout.items} />
        )}
      </section>
    </>
  );
}
