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
  recordId: number;
  revision: number;
};
export type ApplicationRuntimeTableColumnsGenerateOutput = { value: string };

export type ApplicationRuntimeTableColumnsReadInput = {
  applicationId: string;
  componentId: string;
  metadataVersion: string;
  pageId: string;
  panelId?: string;
};
export type ApplicationRuntimeTableColumnsReadOutput = {
  canGenerate: boolean;
  canManageGlobal: boolean;
  global: {
    columns: Array<{
      fields?: Array<string>;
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
      fields?: Array<string>;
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
    fields?: Array<string>;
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
    fields?: Array<string>;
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
