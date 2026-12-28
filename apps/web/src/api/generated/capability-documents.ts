// Code generated from Document capability definitions. DO NOT EDIT.

export type DocumentArtifactDownloadInput = {
  contentPage?: { bytes: number; cursor?: { digest: string; offset: number } };
  id: number;
  metadataOnly?: boolean;
};
export type DocumentArtifactDownloadOutput = {
  content?: string;
  filename: string;
  mime: "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet";
  nextContentPage?: {
    bytes: number;
    cursor: { digest: string; offset: number };
  };
};

export type DocumentExcelGenerateInput = {
  filename: string;
  sheets: Array<{
    name: string;
    rows: Array<Array<{ boolean?: boolean; number?: number; text?: string }>>;
  }>;
};
export type DocumentExcelGenerateOutput = {
  downloadUrl: string;
  filename: string;
  id: number;
  size: number;
};
