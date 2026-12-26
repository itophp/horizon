import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Flag, ThumbsUp } from "lucide-react";
import { ChoiceSelect } from "@/components/shared/choice-select";
import { Button } from "@/components/ui/button";
import { recordAIFeedback } from "./ai-feedback";

type Rating = "helpful" | "issue";
const reasons = ["incorrect", "insufficient", "other"] as const;

export function AIResultFeedback({
  invocationId,
  recordId,
  compact = false,
}: {
  invocationId: string;
  recordId?: number;
  compact?: boolean;
}) {
  const { t } = useTranslation("runtime");
  const [rating, setRating] = useState<Rating>();
  const [reason, setReason] = useState<(typeof reasons)[number] | "">("");
  const [failed, setFailed] = useState(false);
  const [pending, setPending] = useState(false);
  const saving = useRef(false);

  async function submit(next: Rating, selected?: (typeof reasons)[number]) {
    if (saving.current) return;
    saving.current = true;
    setPending(true);
    setFailed(false);
    try {
      await recordAIFeedback({
        invocationId,
        ...(recordId ? { recordId } : {}),
        signal: "rating",
        rating: next,
        ...(selected ? { reason: selected } : {}),
      });
      setRating(next);
      setReason(selected ?? "");
    } catch {
      setFailed(true);
    } finally {
      saving.current = false;
      setPending(false);
    }
  }

  return (
    <div className="flex flex-wrap items-center gap-2">
      {!compact && (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          aria-pressed={rating === "helpful"}
          disabled={pending}
          onClick={() => void submit("helpful")}
        >
          <ThumbsUp aria-hidden />
          {t("ai.feedback.helpful")}
        </Button>
      )}
      <Button
        type="button"
        size="sm"
        variant="ghost"
        aria-pressed={rating === "issue"}
        disabled={pending}
        onClick={() => void submit("issue")}
      >
        <Flag aria-hidden />
        {t(compact ? "ai.feedback.flag" : "ai.feedback.issue")}
      </Button>
      {rating === "issue" && (
        <ChoiceSelect
          aria-label={t("ai.feedback.reason")}
          size="sm"
          value={reason || "none"}
          disabled={pending}
          options={[
            { value: "none", label: t("ai.feedback.reason") },
            ...reasons.map((value) => ({
              value,
              label: t(`ai.feedback.${value}`),
            })),
          ]}
          onChange={(picked) =>
            void submit(
              "issue",
              reasons.find((value) => value === picked),
            )
          }
        />
      )}
      {failed && (
        <span role="status" className="text-sm text-muted-foreground">
          {t("ai.feedback.failed")}
        </span>
      )}
    </div>
  );
}
