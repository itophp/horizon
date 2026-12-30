import { useTranslation } from "react-i18next";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";

import { Check, RotateCcw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardHeader, CardTitle, CardContent } from "@/components/ui/card";
import { Textarea } from "@/components/ui/textarea";
import { FormField } from "@/components/shared/form-field";
import { ErrorBanner, Loading } from "@/components/shared/feedback";
import { formatMoment } from "@/lib/capability";
import { Surface, useEmployeeText } from "./aiva";
import { useRecords, useCommand, useAccess } from "./workspace-api";
import { Status } from "./execution";
const reviewSchema = z.object({ note: z.string().trim().max(500) });
export function ReviewPage({ id }: { id: number }) {
  const label = useEmployeeText();
  const { i18n } = useTranslation();
  const { write, can } = useAccess();
  const query = useRecords("draft.get", { id });
  const review = useCommand("draft.review");
  const form = useForm<z.infer<typeof reviewSchema>>({
    resolver: zodResolver(reviewSchema),
    defaultValues: { note: "" },
  });
  if (query.error)
    return (
      <ErrorBanner error={query.error} onRetry={() => void query.refetch()} />
    );
  const draft = query.data;
  if (!draft) return <Loading />;
  const allowed = write("draft.review") && can("task.complete");
  const submit = (decision: "approved" | "returned") =>
    form.handleSubmit(({ note }) =>
      review.mutate({ id, review: decision, ...(note ? { note } : {}) }),
    )();
  return (
    <Surface page="review" scope={can("run.get") ? { runId: id } : undefined}>
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-center gap-2">
            <CardTitle>{label("draft")}</CardTitle>
            <Status state={draft.review} />
          </div>
          <p className="text-xs text-muted-foreground">
            {formatMoment(i18n.language, draft.createdAt)}
          </p>
        </CardHeader>
        <CardContent className="grid gap-3">
          <p className="text-sm leading-relaxed wrap-anywhere whitespace-pre-wrap">
            {draft.content}
          </p>
          <p className="rounded-lg bg-muted p-3 text-sm text-muted-foreground">
            {label("reviewHelp")}
          </p>
          {draft.review === "pending" ? (
            allowed ? (
              <>
                <FormField
                  label={label("note")}
                  error={form.formState.errors.note?.message}
                >
                  <Textarea maxLength={500} {...form.register("note")} />
                </FormField>
                {review.error && <ErrorBanner error={review.error} />}
                <div className="flex flex-wrap justify-end gap-2">
                  <Button
                    type="button"
                    variant="outline"
                    disabled={review.isPending || review.isSuccess}
                    onClick={() => void submit("returned")}
                  >
                    <RotateCcw />
                    {label("return")}
                  </Button>
                  <Button
                    type="button"
                    disabled={review.isPending || review.isSuccess}
                    onClick={() => void submit("approved")}
                  >
                    <Check />
                    {label("approve")}
                  </Button>
                </div>
              </>
            ) : (
              <p>{label("noReviewAccess")}</p>
            )
          ) : (
            draft.note && (
              <div className="grid gap-1">
                <h3 className="font-medium">{label("note")}</h3>
                <p className="wrap-anywhere whitespace-pre-wrap">
                  {draft.note}
                </p>
              </div>
            )
          )}
        </CardContent>
      </Card>
    </Surface>
  );
}
