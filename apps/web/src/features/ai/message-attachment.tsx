import { useEffect, useState } from "react";
import { Download, ExternalLink } from "lucide-react";
import { useTranslation } from "react-i18next";
import {
  AIAttachmentPreview,
  isAIAttachmentImage,
} from "@/components/shared/ai-composer";
import { Button, buttonVariants } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  DialogTrigger,
} from "@/components/ui/dialog";

export function MessageAttachment({ file }: { file: File }) {
  const { t } = useTranslation("ai");
  const isImage = isAIAttachmentImage(file);
  const isPDF = !isImage && /\.pdf$/i.test(file.name);
  const [url, setURL] = useState<string>();

  useEffect(() => {
    if (url) return () => URL.revokeObjectURL(url);
  }, [url]);

  return (
    <Dialog
      onOpenChange={(open) => {
        setURL(
          open && typeof URL.createObjectURL === "function"
            ? URL.createObjectURL(
                isPDF ? file.slice(0, file.size, "application/pdf") : file,
              )
            : undefined,
        );
      }}
    >
      <DialogTrigger
        render={
          <Button
            type="button"
            variant="outline"
            className="h-auto w-fit max-w-[min(100%,12rem)] justify-start px-2 py-1 has-[img]:flex-col has-[img]:items-start"
          />
        }
        aria-label={t("attachments.view", { name: file.name })}
      >
        <AIAttachmentPreview
          file={file}
          imageClassName="max-h-24 max-w-[min(100%,9rem)] rounded object-contain"
          alt={file.name}
        />
        <span className="max-w-full min-w-0 truncate text-xs" title={file.name}>
          {file.name}
        </span>
      </DialogTrigger>
      <DialogContent className={isImage ? "sm:max-w-3xl" : undefined}>
        <DialogHeader className="pr-8">
          <DialogTitle className="wrap-break-word">{file.name}</DialogTitle>
          {!isImage && (
            <DialogDescription>
              {t(isPDF ? "attachments.pdfHint" : "attachments.officeHint")}
            </DialogDescription>
          )}
        </DialogHeader>
        {isImage && url && (
          <img
            src={url}
            alt={file.name}
            className="mx-auto max-h-[65dvh] max-w-full rounded object-contain"
          />
        )}
        <DialogFooter>
          {url && (
            <a
              className={buttonVariants({
                variant: isPDF ? "outline" : "default",
              })}
              href={url}
              download={file.name}
            >
              <Download data-icon="inline-start" />
              {t("attachments.download")}
            </a>
          )}
          {isPDF && url && (
            <a
              className={buttonVariants()}
              href={url}
              target="_blank"
              rel="noopener noreferrer"
            >
              <ExternalLink data-icon="inline-start" />
              {t("attachments.openPDF")}
            </a>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
