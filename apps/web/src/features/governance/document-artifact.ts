import { ApiError } from "@/api/client/request";
import type { DocumentArtifactDownloadOutput } from "@/api/generated/capability-documents";
import { runtimeRead } from "@/lib/capabilities";
import { downloadContent } from "./shared";

export function documentArtifactId(value?: string) {
  if (!value || !/^[1-9]\d*$/.test(value)) return undefined;
  const id = Number(value);
  return Number.isSafeInteger(id) ? id : undefined;
}

const loopback = new Set(["localhost", "127.0.0.1", "[::1]"]);

export function documentArtifactLinkId(href?: string) {
  if (!href) return undefined;
  const current = window.location;
  let url: URL;
  try {
    url = new URL(href, current.origin);
  } catch {
    return undefined;
  }
  if (
    !["http:", "https:"].includes(url.protocol) ||
    url.username ||
    url.password ||
    url.search ||
    url.hash
  ) {
    return undefined;
  }
  const localDevLink =
    loopback.has(current.hostname) && loopback.has(url.hostname);
  if (url.origin !== current.origin && !localDevLink) return undefined;
  return documentArtifactId(
    /^\/documents\/download\/(\d+)$/.exec(url.pathname)?.[1],
  );
}

export async function readDocumentArtifact(
  id: number,
  signal: AbortSignal,
  metadataOnly = false,
) {
  return (await runtimeRead(
    "document.artifact.download",
    metadataOnly ? { id, metadataOnly: true } : { id },
    signal,
  )) as DocumentArtifactDownloadOutput;
}

export async function downloadDocumentArtifact(
  id: number,
  signal: AbortSignal,
) {
  const output = await readDocumentArtifact(id, signal);
  if (signal.aborted) return;
  if (!output.content) throw new ApiError("unavailable", 503);
  const bytes = Uint8Array.from(atob(output.content), (value) =>
    value.charCodeAt(0),
  );
  downloadContent(output.filename, bytes, output.mime);
  return output.filename;
}
