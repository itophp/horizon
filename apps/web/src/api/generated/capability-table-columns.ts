// Code generated from Runtime table column capability definitions. DO NOT EDIT.

export type ApplicationRuntimeTableColumnsGenerateInput = {
  applicationId: string;
  columnId: string;
  componentId: string;
  locale?: "en" | "zh-CN";
  metadataVersion: string;
  pageId: string;
  panelId?: string;
  parentId?: number;
  providerInput?: Record<string, unknown>;
  recordId?: number;
  recordIds?: Array<number>;
  revision: number;
};
export type ApplicationRuntimeTableColumnsGenerateOutput =
  | {
      agentRef?: string;
      coverage?: { analyzed: number; total: number };
      tools?: Array<string>;
      value: string;
    }
  | {
      results: Array<{
        agentRef: string;
        coverage?: { analyzed: number; total: number };
        reason?: string;
        recordId: number;
        status: "succeeded" | "insufficient";
        tools?: Array<string>;
        value?: string;
      }>;
    };

export type ApplicationRuntimeTableColumnsReadInput = {
  applicationId: string;
  componentId: string;
  metadataVersion: string;
  pageId: string;
  panelId?: string;
};
export type ApplicationRuntimeTableColumnsReadOutput = {
  agents?: Array<{ name: string; ref: string }>;
  canGenerate: boolean;
  canManageGlobal: boolean;
  canSuggest: boolean;
  global: {
    columns: Array<{
      agentRef?: string;
      formula?: string;
      id: string;
      kind: "formula" | "ai";
      labels?: Array<string>;
      name: string;
      output: "number" | "boolean" | "text" | "label";
      program?: Array<{ arity?: number; op: string; value?: string }>;
      prompt?: string;
      unavailable: boolean;
    }>;
    hidden: Array<string>;
    revision: number;
  };
  personal: {
    columns: Array<{
      agentRef?: string;
      formula?: string;
      id: string;
      kind: "formula" | "ai";
      labels?: Array<string>;
      name: string;
      output: "number" | "boolean" | "text" | "label";
      program?: Array<{ arity?: number; op: string; value?: string }>;
      prompt?: string;
      unavailable: boolean;
    }>;
    hidden: Array<string>;
    revision: number;
  };
  policy?: Record<string, unknown>;
};

export type ApplicationRuntimeTableColumnsSaveGlobalInput = {
  applicationId: string;
  columns: Array<{
    agentRef?: string;
    formula?: string;
    id: string;
    kind: "formula" | "ai";
    labels?: Array<string>;
    name: string;
    output: "number" | "boolean" | "text" | "label";
    prompt?: string;
  }>;
  componentId: string;
  hidden: Array<string>;
  metadataVersion: string;
  pageId: string;
  panelId?: string;
  revision: number;
};
export type ApplicationRuntimeTableColumnsSaveGlobalOutput = {
  revision: number;
};

export type ApplicationRuntimeTableColumnsSavePersonalInput = {
  applicationId: string;
  columns: Array<{
    agentRef?: string;
    formula?: string;
    id: string;
    kind: "formula" | "ai";
    labels?: Array<string>;
    name: string;
    output: "number" | "boolean" | "text" | "label";
    prompt?: string;
  }>;
  componentId: string;
  hidden: Array<string>;
  metadataVersion: string;
  pageId: string;
  panelId?: string;
  revision: number;
};
export type ApplicationRuntimeTableColumnsSavePersonalOutput = {
  revision: number;
};

export type ApplicationRuntimeTableColumnsSuggestInput = {
  applicationId: string;
  componentId: string;
  locale?: "en" | "zh-CN";
  metadataVersion: string;
  pageId: string;
  panelId?: string;
  sourceText: string;
};
export type ApplicationRuntimeTableColumnsSuggestOutput = {
  suggestions: Array<{
    field: "name" | "output" | "prompt" | "labels";
    value: string;
  }>;
};
