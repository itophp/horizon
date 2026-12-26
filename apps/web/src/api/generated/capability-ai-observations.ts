// Code generated from Runtime AI observation capability definitions. DO NOT EDIT.

export type ApplicationRuntimeAiAnalyzeInput = {
  componentId: string;
  locale?: "zh-CN" | "en";
  recordId?: number;
  recordIds?: Array<number>;
  runtime?: {
    applicationId: string;
    applicationVersion: string;
    catalogRevision: number;
    definitionDigest: string;
    installationRevision: number;
    metadataVersion: string;
    pageId: string;
  };
  sceneId: string;
};
export type ApplicationRuntimeAiAnalyzeOutput =
  | {
      agentRef?: string;
      coverage?: { analyzed: number; total: number };
      evidence?: Array<string>;
      label?: "high" | "medium" | "low" | "insufficient";
      status: "succeeded";
      summary: string;
      tools?: Array<string>;
    }
  | {
      results: Array<{
        agentRef: string;
        coverage?: { analyzed: number; total: number };
        evidence?: Array<string>;
        label?: "high" | "medium" | "low" | "insufficient";
        reason?: string;
        recordId: number;
        status: "succeeded" | "insufficient";
        summary?: string;
        tools?: Array<string>;
      }>;
    };

export type ApplicationRuntimeAiFeedbackRecordInput = {
  fields?: Array<{
    field: string;
    outcome: "manual" | "automatic" | "unchanged" | "edited" | "removed";
  }>;
  invocationId: string;
  rating?: "helpful" | "issue";
  reason?: "incorrect" | "insufficient" | "other";
  recordId?: number;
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
