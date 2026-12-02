import { FieldError } from "@/components/ui/field";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState, type MouseEvent } from "react";
import { useTranslation } from "react-i18next";
import Markdown, { type Components } from "react-markdown";
import remarkGfm from "remark-gfm";
import {
  documentArtifactLinkId,
  downloadDocumentArtifact,
  readDocumentArtifact,
} from "@/features/governance/document-artifact";
import { useGovKey } from "@/features/governance/shared";
import { errorText } from "@/features/identity/shared";

function ArtifactDownloadLink({ id }: { id: number }) {
  const { t } = useTranslation();
  const query = useQuery({
    queryKey: useGovKey("documentArtifact", id),
    queryFn: ({ signal }) => readDocumentArtifact(id, signal, true),
    retry: false,
  });
  const activeDownload = useRef<AbortController>(null);
  const [pending, setPending] = useState(false);
  const [filename, setFilename] = useState<string>();
  const [error, setError] = useState<unknown>();

  useEffect(() => () => activeDownload.current?.abort(), []);

  async function download(event: MouseEvent<HTMLAnchorElement>) {
    if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey)
      return;
    event.preventDefault();
    if (activeDownload.current) return;
    const controller = new AbortController();
    activeDownload.current = controller;
    setPending(true);
    setError(undefined);
    try {
      const actualFilename = await downloadDocumentArtifact(
        id,
        controller.signal,
      );
      if (actualFilename) setFilename(actualFilename);
    } catch (requestError) {
      if (!controller.signal.aborted) setError(requestError);
    } finally {
      activeDownload.current = null;
      if (!controller.signal.aborted) setPending(false);
    }
  }

  const name = filename ?? query.data?.filename;
  const label = name
    ? t("ai:attachments.downloadNamed", { filename: name })
    : t("ai:attachments.download");

  return (
    <>
      <a
        href={`/documents/download/${id}`}
        onClick={download}
        aria-busy={pending}
      >
        {label}
      </a>
      {error != null && (
        <FieldError render={<span />} className="ml-2 text-sm text-destructive">
          {errorText(error, t)}
        </FieldError>
      )}
    </>
  );
}

const components: Components = {
  a({ href, children, ...props }) {
    delete props.node;
    const id = documentArtifactLinkId(href);
    return id === undefined ? (
      <a href={href} {...props}>
        {children}
      </a>
    ) : (
      <ArtifactDownloadLink key={id} id={id} />
    );
  },
};

export function AssistantMarkdown({ content }: { content: string }) {
  return (
    <Markdown remarkPlugins={[remarkGfm]} components={components}>
      {content}
    </Markdown>
  );
}
