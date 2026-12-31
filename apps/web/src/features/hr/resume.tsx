import { useState } from "react";
import { useTranslation } from "react-i18next";
import {
  AlertCircle,
  CheckCheck,
  ScanText,
  FileCheck2,
  ZoomIn,
} from "lucide-react";
import { ApiError } from "@/api/client/request";
import { Alert } from "@/components/ui/alert";
import { Checkbox } from "@/components/ui/checkbox";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";
import { EditorDialog, ErrorBanner } from "@/features/identity/shared";
import {
  extraction,
  type Suggestion,
  type Profile,
  type Dossier,
  type DocumentRef,
  prepared,
  applySuggestions,
  isFilled,
} from "./contract";
import type { Actions } from "./runtime";
import { z } from "zod";

type Props = {
  api: Actions;
  record: Dossier;
  source: DocumentRef;
  profile: Profile;
  update: (value: Profile) => void;
  close: () => void;
};
type Prepared = z.infer<typeof prepared>;

export function PageEvidence({ item }: { item: Suggestion }) {
  const { t } = useTranslation("hr");
  const { page, endPage, evidence } = item;
  return t(endPage ? "ai.pageRangeSource" : "ai.pageSource", {
    page,
    endPage,
    text: evidence,
  });
}

function PagePreview({ page, image }: { page: number; image: string }) {
  const { t } = useTranslation("hr");
  const src = `data:image/jpeg;base64,${image}`;
  const title = t("ai.pagePreview", { page });
  return (
    <Dialog>
      <DialogTrigger
        render={
          <Button
            type="button"
            variant="outline"
            className="relative h-auto w-full p-1"
          />
        }
        aria-label={title}
      >
        <img
          className="h-52 w-full object-contain"
          src={src}
          alt={title}
          loading="lazy"
        />
        <ZoomIn className="absolute end-2 bottom-2 size-6 rounded bg-background/90 p-1" />
      </DialogTrigger>
      <DialogContent className="sm:max-w-3xl">
        <DialogTitle>{title}</DialogTitle>
        <div className="max-h-[75dvh] overflow-auto">
          <img className="w-full" src={src} alt={title} />
        </div>
      </DialogContent>
    </Dialog>
  );
}

export function ResumeError({
  error,
  newHire = false,
}: {
  error: unknown;
  newHire?: boolean;
}) {
  const { t } = useTranslation("hr");
  if (!(error instanceof ApiError) || error.issue)
    return <ErrorBanner error={error} />;
  const message =
    error.code === "ai_attachment_invalid"
      ? t(newHire ? "intake.unreadable" : "ai.unreadable")
      : error.code === "ai_pdf_unavailable"
        ? t("ai.pdfUnavailable")
        : undefined;
  if (!message) return <ErrorBanner error={error} />;
  return (
    <Alert className="admin-error" variant="destructive">
      <AlertCircle size={17} />
      <span>
        {error.reference
          ? t("admin:errors.withReference", {
              message,
              reference: error.reference,
            })
          : message}
      </span>
    </Alert>
  );
}

export function ResumeReview({
  api,
  record,
  source,
  profile,
  update,
  close,
}: Props) {
  const { t } = useTranslation("hr");
  const [preview, setPreview] = useState<Prepared>();
  const [selected, setSelected] = useState<number[]>([]);
  const [items, setItems] = useState<Suggestion[]>();
  const [accepted, setAccepted] = useState<number[]>([]);
  const payload = {
    id: record.id,
    revision: record.revision,
    fileId: source.id,
  };
  const busy = !!api.busy;
  const pdf = preview ? "pages" in preview : /\.pdf$/i.test(source.name);
  const rows = preview && ("pages" in preview ? preview.pages : preview.lines);
  function selectAll(rows: unknown[]) {
    return rows.map((_, i) => i);
  }
  function toggle(list: number[], index: number) {
    return list.includes(index)
      ? list.filter((n) => n !== index)
      : [...list, index].sort((a, b) => a - b);
  }
  function prepare() {
    void api.run("prepare", async (signal) => {
      const data = await api.request("prepare", payload, prepared, signal);
      setPreview(data);
      setSelected(selectAll("pages" in data ? data.pages : data.lines));
    });
  }
  function extract() {
    void api.run("extract", async (signal) => {
      if (!preview) return;
      const result = await api.request(
        "extract",
        { ...payload, lines: selected.map((i) => i + 1) },
        extraction,
        signal,
      );
      const contacts = Object.entries(preview.contacts).map(
        ([key, value]): Suggestion => ({
          group: "personal",
          values: { [key]: value },
          evidence: value,
        }),
      );
      setItems([...contacts, ...result.items]);
      setAccepted([]);
    });
  }
  function apply() {
    if (!items) return;
    update(
      applySuggestions(
        profile,
        items.filter((_, i) => accepted.includes(i)),
      ),
    );
    close();
  }
  return (
    <EditorDialog
      open
      wide
      onOpenChange={(open) => {
        if (!open && !busy) close();
      }}
      title={t("extract")}
      description={t("ai.file", { file: source.name })}
    >
      <div className="grid min-w-0 gap-4 text-sm">
        {!!api.error && <ResumeError error={api.error} />}
        {!rows ? (
          <p>{t("ai.support")}</p>
        ) : !items ? (
          <div className="grid gap-3">
            <p>{t(pdf ? "ai.pageDisclosure" : "ai.disclosure")}</p>
            <label className="flex items-center gap-2 font-medium">
              <Checkbox
                checked={selected.length === rows.length}
                onCheckedChange={(v) => setSelected(v ? selectAll(rows) : [])}
                disabled={busy}
              />
              {t(pdf ? "ai.allPages" : "ai.allLines", {
                count: selected.length,
              })}
            </label>
            <div
              className={
                pdf
                  ? "grid max-h-[48dvh] grid-cols-2 gap-3 overflow-auto p-1 sm:grid-cols-3"
                  : "grid max-h-[42vh] gap-1 overflow-auto rounded-lg border p-2"
              }
            >
              {rows.map((row, i) => (
                <div key={i} className="min-w-0">
                  <label className="flex items-start gap-3 rounded px-2 py-1.5 hover:bg-muted">
                    <Checkbox
                      className="mt-0.5"
                      checked={selected.includes(i)}
                      onCheckedChange={() => setSelected(toggle(selected, i))}
                      disabled={busy}
                    />
                    <span className="whitespace-pre-wrap wrap-anywhere">
                      {pdf ? t("ai.page", { page: i + 1 }) : row}
                    </span>
                  </label>
                  {pdf && <PagePreview page={i + 1} image={row} />}
                </div>
              ))}
            </div>
          </div>
        ) : (
          <>
            <p>{items.length ? t("ai.keepManual") : t("ai.empty")}</p>
            {!!items.length && (
              <label className="flex items-center gap-2 font-medium">
                <Checkbox
                  checked={accepted.length === items.length}
                  onCheckedChange={(v) =>
                    setAccepted(v ? selectAll(items) : [])
                  }
                />
                {t("ai.chooseAll")}
              </label>
            )}
            <div className="grid max-h-[45vh] gap-3 overflow-auto">
              {items.map((item, i) => (
                <label
                  key={i}
                  className="flex min-w-0 items-start gap-3 rounded-lg border p-3 has-[[data-checked]]:border-primary"
                >
                  <Checkbox
                    className="mt-1"
                    checked={accepted.includes(i)}
                    onCheckedChange={() => setAccepted(toggle(accepted, i))}
                  />
                  <span className="grid min-w-0 flex-1 gap-2">
                    <strong>{t("groups." + item.group)}</strong>
                    {Object.entries(item.values).map(([key, value]) => (
                      <span
                        key={key}
                        className="grid gap-1 sm:grid-cols-[9rem_1fr]"
                      >
                        <span className="text-muted-foreground">
                          {t("fields." + key)}
                        </span>
                        <span className="wrap-anywhere">
                          {value}
                          {item.group === "personal" &&
                            isFilled(profile[key]) && (
                              <span className="ms-2 text-muted-foreground">
                                {t("ai.keep")}
                              </span>
                            )}
                        </span>
                      </span>
                    ))}
                    <span className="whitespace-pre-wrap rounded-md bg-muted p-2 text-xs leading-relaxed wrap-anywhere text-muted-foreground">
                      {item.page ? (
                        <PageEvidence item={item} />
                      ) : (
                        t("ai.source", { text: item.evidence })
                      )}
                    </span>
                  </span>
                </label>
              ))}
            </div>
          </>
        )}
        <div className="flex flex-wrap justify-end gap-2">
          <Button
            type="button"
            variant="outline"
            disabled={busy}
            onClick={close}
          >
            {t("back")}
          </Button>
          {!preview ? (
            <Button type="button" disabled={busy} onClick={prepare}>
              <ScanText />
              {t(pdf ? "ai.preparePages" : "prepare")}
            </Button>
          ) : !items ? (
            <Button
              type="button"
              disabled={busy || !selected.length}
              onClick={extract}
            >
              <FileCheck2 />
              {t(busy ? "ai.reading" : pdf ? "ai.sendPages" : "ai.send")}
            </Button>
          ) : (
            <Button type="button" disabled={!accepted.length} onClick={apply}>
              <CheckCheck />
              {t("ai.apply", { count: accepted.length })}
            </Button>
          )}
        </div>
      </div>
    </EditorDialog>
  );
}
