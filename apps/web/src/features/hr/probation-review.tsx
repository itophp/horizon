import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { ClipboardPenLine, MessageSquareText } from "lucide-react";
import { Card } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Alert } from "@/components/ui/alert";
import { Textarea } from "@/components/ui/textarea";
import { FormField } from "@/components/shared/form-field";
import { EntityAvatar } from "@/components/shared/controls";
import { Loading } from "@/features/identity/shared";
import { ack } from "./contract";
import { type Review, reviewList, versionOf } from "./lifecycle-contract";
import { LifecycleDialog } from "./lifecycle-dialog";
import { type Actions, type RuntimeProps, useHR, useScopeKey } from "./runtime";

type Draft = { target: Review; role: "self" | "manager" };
const reviewFields = z.object({ review: z.string().trim().min(1, "required") });

function ReviewEditor({
  draft,
  api,
  current,
  saved,
  close,
}: {
  draft: Draft;
  api: Actions;
  current: Review;
  saved: () => void;
  close: () => void;
}) {
  const { t } = useTranslation("hr");
  const { target, role } = draft;
  const form = useForm({
    resolver: zodResolver(reviewFields),
    defaultValues: {
      review: target[role === "self" ? "selfReview" : "managerReview"] ?? "",
    },
  });
  const submit = form.handleSubmit(({ review }) =>
    api.run("evaluate", async (signal) => {
      await api.request(
        "evaluate",
        { ...versionOf(target), role, review },
        ack,
        signal,
        true,
      );
      saved();
      await api.emit("reload");
    }),
  );
  return (
    <LifecycleDialog
      title={t("lifecycle." + role)}
      description={t("lifecycle.reviewHelp", {
        name: target.name,
        date: target.probationDue,
      })}
      action={t("lifecycle.saveReview")}
      api={api}
      stale={target.revision !== current.revision}
      dirty={form.formState.isDirty}
      close={close}
      submit={submit}
    >
      {target.goals && (
        <p className="text-sm whitespace-pre-wrap wrap-anywhere">
          {target.goals}
        </p>
      )}
      <FormField
        label={t("lifecycle.review")}
        error={form.formState.errors.review?.message}
      >
        <Textarea
          {...form.register("review")}
          rows={5}
          maxLength={3000}
          required
        />
      </FormField>
    </LifecycleDialog>
  );
}

function Assessments({
  items,
  runtime,
}: {
  items: Review[];
  runtime: RuntimeProps;
}) {
  const api = useHR(runtime);
  const { t } = useTranslation("hr");
  const [draft, setDraft] = useState<Draft>();
  const [saved, setSaved] = useState(false);
  const current = items.find(({ id }) => id === draft?.target.id);
  const enabled = !runtime.readOnly && runtime.events?.includes("evaluate");
  function edit(next?: Draft) {
    api.clear();
    setDraft(next);
    setSaved(false);
  }
  return (
    <div className="grid min-w-0 gap-3">
      {saved && (
        <p role="status" className="text-sm">
          {t("lifecycle.reviewSaved")}
        </p>
      )}
      {!items.length && (
        <p className="rounded-lg border border-dashed p-5 text-sm text-muted-foreground">
          {t("lifecycle.noReviews")}
        </p>
      )}
      {items.map((item) => (
        <Card key={item.id} className="grid min-w-0 gap-4 p-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex min-w-0 items-center gap-3">
              <EntityAvatar name={item.name} seed={item.name.codePointAt(0)} />
              <div className="grid gap-1 wrap-anywhere">
                <h2 className="font-semibold">{item.name}</h2>
                <p className="text-sm text-muted-foreground">
                  {[
                    item.department,
                    item.job,
                    t("lifecycle.dueDate", { date: item.probationDue }),
                  ]
                    .filter(Boolean)
                    .join(" · ")}
                </p>
              </div>
            </div>
            {enabled && (
              <div className="flex flex-wrap gap-2">
                {item.canSelfReview && (
                  <Button
                    type="button"
                    disabled={!!api.busy}
                    onClick={() => edit({ target: item, role: "self" })}
                  >
                    <ClipboardPenLine />
                    {t("lifecycle.self")}
                  </Button>
                )}
                {item.canManagerReview && (
                  <Button
                    type="button"
                    disabled={!!api.busy}
                    onClick={() => edit({ target: item, role: "manager" })}
                  >
                    <MessageSquareText />
                    {t("lifecycle.manager")}
                  </Button>
                )}
              </div>
            )}
          </div>
          <ProbationNotes data={item} />
        </Card>
      ))}
      {enabled &&
        draft &&
        current &&
        (draft.role === "self"
          ? current.canSelfReview
          : current.canManagerReview) && (
          <ReviewEditor
            draft={draft}
            api={api}
            current={current}
            close={() => edit()}
            saved={() => {
              edit();
              setSaved(true);
            }}
          />
        )}
    </div>
  );
}

export function ProbationNotes({
  data,
}: {
  data: Pick<Review, "goals" | "selfReview" | "managerReview">;
}) {
  const { t } = useTranslation("hr");
  return (
    <dl className="grid min-w-0 gap-3 text-sm">
      {(["goals", "selfReview", "managerReview"] as const).map(
        (key) =>
          data[key] && (
            <div key={key} className="grid min-w-0 gap-1">
              <dt className="text-xs font-medium text-muted-foreground">
                {t("lifecycle." + key)}
              </dt>
              <dd className="whitespace-pre-wrap wrap-anywhere">{data[key]}</dd>
            </div>
          ),
      )}
    </dl>
  );
}

export function ProbationReview(props: RuntimeProps) {
  const scope = useScopeKey();
  const { t } = useTranslation("hr");
  if (!props.data) return <Loading />;
  const result = reviewList.safeParse(props.data);
  if (!result.success)
    return <Alert variant="destructive">{t("invalid")}</Alert>;
  return <Assessments key={scope} items={result.data.items} runtime={props} />;
}
