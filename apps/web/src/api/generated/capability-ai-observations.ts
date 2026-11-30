// Code generated from Runtime AI observation capability definitions. DO NOT EDIT.

export type ApplicationRuntimeAiFeedbackRecordInput = {
  fields?: Array<{
    field: string;
    outcome: "manual" | "automatic" | "unchanged" | "edited" | "removed";
  }>;
  invocationId: string;
  rating?: "helpful" | "issue";
  reason?: "incorrect" | "insufficient" | "other";
  signal: "displayed" | "applied" | "submitted" | "rating" | "regenerated";
  submissionId?: string;
};
export type ApplicationRuntimeAiFeedbackRecordOutput = { invocationId: string };

export type ApplicationRuntimeAiObservationsListInput = {
  applicationId?: string;
  componentId?: string;
  componentKind?: "form" | "detail" | "column";
  configurationVersion?: string;
  pageId?: string;
  sceneId?: string;
};
export type ApplicationRuntimeAiObservationsListOutput = {
  items: Array<{
    applicationId: string;
    automatic: number;
    capability: string;
    completionTokens?: number;
    componentId: string;
    componentKind: "form" | "detail" | "column";
    configurationVersion: string;
    createdAt: string;
    displayed: boolean;
    durationMs: number;
    edited: number;
    errorCode: string;
    invocationId: string;
    manual: number;
    model: string;
    modelConfiguration: string;
    modelDurationMs: number;
    outcome: "generated" | "insufficient" | "failed";
    pageId: string;
    phase: "input" | "model" | "output" | "complete";
    promptTokens?: number;
    rating?: "helpful" | "issue";
    reason?: "incorrect" | "insufficient" | "other";
    regenerated: boolean;
    removed: number;
    sceneId: string;
    status: string;
    traceId: string;
    unchanged: number;
  }>;
};
