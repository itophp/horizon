import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { RotateCw } from "lucide-react";
import { aiRunAttachment } from "@/api/generated/baseline";
import { ApiError } from "@/api/client/request";
import { aiAttachmentImageType } from "@/components/shared/ai-composer";
import { Button } from "@/components/ui/button";
import { useSession } from "@/features/identity/auth";
import { MessageAttachment } from "./message-attachment";
import { useAiKey } from "./shared";

export function RestoredMessageAttachment({ runId }: { runId: number }) {
  const { t } = useTranslation("ai");
  const { authorizationVersion } = useSession();
  const [visible, setVisible] = useState(
    () => typeof IntersectionObserver === "undefined",
  );
  const element = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (visible || !element.current) return;
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry.isIntersecting) setVisible(true);
      },
      { rootMargin: "160px" },
    );
    observer.observe(element.current);
    return () => observer.disconnect();
  }, [visible]);

  const attachment = useQuery({
    queryKey: useAiKey("run-attachment", authorizationVersion ?? "", runId),
    enabled: visible,
    retry: false,
    staleTime: 60_000,
    queryFn: async ({ signal }) => {
      const response = await aiRunAttachment(runId, { signal });
      if (response.status !== 200)
        throw new ApiError("unavailable", response.status);
      const { name, content } = response.data;
      const bytes = Uint8Array.from(atob(content), (char) =>
        char.charCodeAt(0),
      );
      return new File([bytes], name, { type: aiAttachmentImageType(name) });
    },
  });

  return (
    <div ref={element}>
      {attachment.isError ? (
        <Button
          size="sm"
          variant="outline"
          type="button"
          onClick={() => void attachment.refetch()}
        >
          <RotateCw data-icon="inline-start" />
          {t("attachments.retry")}
        </Button>
      ) : attachment.data ? (
        <MessageAttachment file={attachment.data} />
      ) : (
        <p className="text-xs text-muted-foreground" role="status">
          {t("attachments.loading")}
        </p>
      )}
    </div>
  );
}
