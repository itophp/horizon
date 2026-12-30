// Code generated from AI configuration capability definitions. DO NOT EDIT.

export type AiConfigAgentBindInput = {
  baseRevision: number;
  ref: string;
  slot: string;
};
export type AiConfigAgentBindOutput = { revision: number };

export type AiConfigAgentPublishInput = {
  allTools?: boolean;
  baseRevision: number;
  collaboration?: "dynamic" | "workflow";
  contextSources?: Array<"workspace" | "entities" | "memory">;
  id?: string;
  instruction: string;
  maxIterations: number;
  modelProfile: string;
  name?: string;
  sceneOnly?: boolean;
  subAgents?: Array<{
    allowWrites?: boolean;
    dependsOn?: Array<string>;
    description: string;
    ref: string;
  }>;
  tokenBudget?: number;
  tools: Array<string>;
};
export type AiConfigAgentPublishOutput = { revision: number };

export type AiConfigReadInput = {
  agentSearch?: { keyword?: string; selected?: string };
  toolSearch?: { keyword?: string; refs?: Array<string> };
};
export type AiConfigReadOutput = {
  agentBindings?: Array<{ ref: string; slot: string }>;
  agentOptions?: Array<{ name: string; ref: string; version: number }>;
  agentScenes?: Array<{
    fixed?: boolean;
    kind: string;
    name: string;
    ref?: string;
    required: boolean;
    slot: string;
  }>;
  agentToolLimit?: number;
  agentToolOptions?: Array<{
    application: string;
    applicationLabelKey: string;
    module: string;
    name: string;
    title: string;
    version: string;
    write: boolean;
  }>;
  agents?: Array<{
    allTools?: boolean;
    collaboration?: "dynamic" | "workflow";
    contextSources?: Array<"workspace" | "entities" | "memory">;
    id: string;
    instruction: string;
    maxIterations: number;
    modelProfile: string;
    name?: string;
    sceneOnly?: boolean;
    subAgents?: Array<{
      allowWrites?: boolean;
      dependsOn?: Array<string>;
      description: string;
      ref: string;
    }>;
    tokenBudget?: number;
    tools: Array<string>;
    version: number;
  }>;
  embeddingModels?: Array<{ id: string; label: string }>;
  entries: Array<{
    configured: boolean;
    key: string;
    overridden: boolean;
    value: string;
  }>;
  revision: number;
};

export type AiConfigSaveInput = {
  baseRevision: number;
  changes: Array<{
    key: string;
    operation: "set" | "reset" | "clear";
    value?: string;
  }>;
};
export type AiConfigSaveOutput = { revision: number };

export type AiJobCancelInput = { jobId: number; revision: number };
export type AiJobCancelOutput = {
  jobId: number;
  revision: number;
  status: string;
};

export type AiJobGetInput = { jobId: number };
export type AiJobGetOutput = {
  agentName: string;
  agentRef: string;
  answer?: string;
  attempts: number;
  createdAt: string;
  errorCode?: string;
  jobId: number;
  question: string;
  revision: number;
  runId: number;
  sessionId: string;
  status: string;
  updatedAt: string;
};

export type AiJobListInput = { beforeId?: number; limit?: number };
export type AiJobListOutput = {
  items: Array<{
    agentName: string;
    agentRef: string;
    attempts: number;
    createdAt: string;
    errorCode?: string;
    jobId: number;
    revision: number;
    runId: number;
    sessionId: string;
    status: string;
    updatedAt: string;
  }>;
  nextBeforeId?: number;
};

export type AiJobRetryInput = { jobId: number; revision: number };
export type AiJobRetryOutput = {
  jobId: number;
  revision: number;
  status: string;
};

export type AiJobStartInput = {
  agentRef: string;
  question: string;
  sessionId: string;
};
export type AiJobStartOutput = {
  jobId: number;
  revision: number;
  status: string;
};

export type AiTaskCancelInput = { revision: number; runId: number };
export type AiTaskCancelOutput = {
  expiresAt?: string;
  revision: number;
  runId: number;
  status: string;
};

export type AiTaskChooseInput = {
  choiceId: number;
  ref: string;
  revision: number;
  runId: number;
};
export type AiTaskChooseOutput = {
  expiresAt?: string;
  revision: number;
  runId: number;
  status: string;
};

export type AiTaskGetInput = { ref?: string; runId?: number };
export type AiTaskGetOutput = {
  canCancel: boolean;
  childRunId?: number;
  createdAt: string;
  errorCode?: string;
  items: Array<{
    approvalId?: number;
    canAct: boolean;
    capability?: string;
    choiceId?: number;
    choices?: Array<{ hint?: string; id: number; label: string }>;
    decision?: string;
    errorCode?: string;
    expiresAt?: string;
    invocationId?: string;
    kind: string;
    proofId?: string;
    ref?: string;
    resourceRef?: string;
    revision?: number;
    status: string;
    workflowRunId?: number;
  }>;
  parentRunId?: number;
  revision: number;
  rootRunId: number;
  runId: number;
  runStatus: string;
  sessionId?: string;
  status: string;
};

export type AiTaskListInput = { beforeId?: number; limit?: number };
export type AiTaskListOutput = {
  items: Array<{
    canCancel: boolean;
    childRunId?: number;
    createdAt: string;
    errorCode?: string;
    items: Array<{
      approvalId?: number;
      canAct: boolean;
      capability?: string;
      choiceId?: number;
      choices?: Array<{ hint?: string; id: number; label: string }>;
      decision?: string;
      errorCode?: string;
      expiresAt?: string;
      invocationId?: string;
      kind: string;
      proofId?: string;
      ref?: string;
      resourceRef?: string;
      revision?: number;
      status: string;
      workflowRunId?: number;
    }>;
    parentRunId?: number;
    revision: number;
    rootRunId: number;
    runId: number;
    runStatus: string;
    sessionId?: string;
    status: string;
  }>;
  nextBeforeId?: number;
};

export type AiTeamCancelInput = { id: number; runId: number };
export type AiTeamCancelOutput = { id: number; runId: number; status: string };

export type AiTeamGetInput = { runId: number };
export type AiTeamGetOutput = {
  completionTokens: number;
  durationMs: number;
  items: Array<{
    agentRef: string;
    canCancel: boolean;
    completionTokens: number;
    createdAt: string;
    dependsOn: Array<string>;
    durationMs: number;
    errorCode?: string;
    evidenceCount?: number;
    id: number;
    limitations?: Array<string>;
    model: string;
    name: string;
    promptTokens: number;
    status: string;
    summary?: string;
    toolCalls: number;
  }>;
  promptTokens: number;
  runId: number;
  status: string;
};

export type AiUsageBreakdownInput = {
  accountId?: number;
  agent?: string;
  agentOnly?: boolean;
  agentVersion?: string;
  departmentId?: number;
  from: string;
  group?: "agent" | "version" | "origin" | "model" | "run";
  limit?: number;
  model?: string;
  offset?: number;
  organizationId?: number;
  origin?: string;
  provider?: string;
  runRef?: string;
  scene?: string;
  scope?: "own" | "workspace";
  status?: "running" | "succeeded" | "failed" | "cancelled" | "incomplete";
  to: string;
  usageStatus?: "reported" | "partial" | "unknown";
  zone: string;
};
export type AiUsageBreakdownOutput = {
  hasMore?: boolean;
  items: Array<{
    agentCount?: number;
    agentName?: string;
    agentNameStatus?:
      | "published"
      | "builtin"
      | "workflow"
      | "direct"
      | "unrecorded"
      | "unverified"
      | "restricted"
      | "error"
      | "multiple";
    averageRunTokens: number;
    bucket: string;
    bucketEnd?: string;
    bucketStart?: string;
    cacheMeasuredRequests?: number;
    cacheRate?: number;
    cachedTokens?: number;
    dimension: string;
    directRequests?: number;
    failedTokens: number;
    failures: number;
    finishedAt?: string;
    firstAt?: string;
    inputMeasured: number;
    inputTokens: number;
    lastAt?: string;
    measured: number;
    measuredRuns: number;
    outcomes?: string;
    outputMeasured: number;
    outputTokens: number;
    p95RunTokens: number;
    previousTotal?: number;
    reported: number;
    requests: number;
    runAgent?: string;
    runModel?: string;
    runOrigin?: string;
    runScene?: string;
    runVersion?: string;
    runs: number;
    totalTokens: number;
    unattributedRequests?: number;
    uncachedTokens?: number;
    version: string;
    versionCount?: number;
  }>;
};

export type AiUsageExportInput = {
  accountId?: number;
  agent?: string;
  agentOnly?: boolean;
  agentVersion?: string;
  departmentId?: number;
  from: string;
  model?: string;
  organizationId?: number;
  origin?: string;
  provider?: string;
  runRef?: string;
  scene?: string;
  scope?: "own" | "workspace";
  status?: "running" | "succeeded" | "failed" | "cancelled" | "incomplete";
  to: string;
  usageStatus?: "reported" | "partial" | "unknown";
  zone: string;
};
export type AiUsageExportOutput = { csv: string; rows: number };

export type AiUsageGetInput = {
  accountId?: number;
  agent?: string;
  agentOnly?: boolean;
  agentVersion?: string;
  departmentId?: number;
  from: string;
  id: string;
  model?: string;
  organizationId?: number;
  origin?: string;
  provider?: string;
  runRef?: string;
  scene?: string;
  scope?: "own" | "workspace";
  status?: "running" | "succeeded" | "failed" | "cancelled" | "incomplete";
  to: string;
  usageStatus?: "reported" | "partial" | "unknown";
  zone: string;
};
export type AiUsageGetOutput = {
  agent: string;
  agentName?: string;
  agentNameStatus?:
    | "published"
    | "builtin"
    | "workflow"
    | "direct"
    | "unrecorded"
    | "unverified"
    | "restricted"
    | "error"
    | "multiple";
  agentSource?:
    | "manual"
    | "default"
    | "binding"
    | "pinned"
    | "builtin"
    | "workflow"
    | "direct";
  cachedTokens?: number;
  durationMs?: number;
  finishedAt?: string;
  httpStatus?: number;
  id: string;
  inputTokens?: number;
  invocationId: string;
  model: string;
  modelConfiguration: string;
  origin: string;
  outputTokens?: number;
  provider: string;
  purpose?: "generation" | "correction" | "continuation" | "retry";
  reasoningTokens?: number;
  runRef: string;
  scene: string;
  sessionRef?: string;
  startedAt: string;
  status: string;
  totalTokens?: number;
  trace?: {
    capabilityCalls?: Array<{
      approvalId?: number;
      capability: string;
      durationMs: number;
      errorCode?: string;
      input: string;
      invocationId?: string;
      output: string;
      status: string;
      toolCallId?: string;
      version: string;
    }>;
    partial: boolean;
    request: Array<{
      content?: string;
      redacted?: boolean;
      role: string;
      toolCallId?: string;
      toolCalls?: Array<{ arguments?: string; id?: string; name: string }>;
    }>;
    response: Array<{
      content?: string;
      redacted?: boolean;
      role: string;
      toolCallId?: string;
      toolCalls?: Array<{ arguments?: string; id?: string; name: string }>;
    }>;
  };
  traceStatus?: "available" | "disabled" | "missing" | "expired" | "error";
  usageStatus: "reported" | "partial" | "unknown";
  version: string;
};

export type AiUsageListInput = {
  accountId?: number;
  agent?: string;
  agentOnly?: boolean;
  agentVersion?: string;
  cursor?: string;
  departmentId?: number;
  from: string;
  limit?: number;
  model?: string;
  organizationId?: number;
  origin?: string;
  provider?: string;
  runRef?: string;
  scene?: string;
  scope?: "own" | "workspace";
  sort?: "time" | "tokens" | "sequence";
  status?: "running" | "succeeded" | "failed" | "cancelled" | "incomplete";
  to: string;
  unverifiedOnly?: boolean;
  usageStatus?: "reported" | "partial" | "unknown";
  zone: string;
};
export type AiUsageListOutput = {
  items: Array<{
    agent: string;
    agentName?: string;
    agentNameStatus?:
      | "published"
      | "builtin"
      | "workflow"
      | "direct"
      | "unrecorded"
      | "unverified"
      | "restricted"
      | "error"
      | "multiple";
    agentSource?:
      | "manual"
      | "default"
      | "binding"
      | "pinned"
      | "builtin"
      | "workflow"
      | "direct";
    cachedTokens?: number;
    durationMs?: number;
    finishedAt?: string;
    httpStatus?: number;
    id: string;
    inputTokens?: number;
    invocationId: string;
    model: string;
    modelConfiguration: string;
    origin: string;
    outputTokens?: number;
    provider: string;
    purpose?: "generation" | "correction" | "continuation" | "retry";
    reasoningTokens?: number;
    runRef: string;
    scene: string;
    sessionRef?: string;
    startedAt: string;
    status: string;
    totalTokens?: number;
    usageStatus: "reported" | "partial" | "unknown";
    version: string;
  }>;
  nextCursor?: string;
};

export type AiUsageOptionsInput = {
  accountId?: number;
  agent?: string;
  agentOnly?: boolean;
  agentVersion?: string;
  departmentId?: number;
  field:
    | "agent"
    | "version"
    | "model"
    | "provider"
    | "scene"
    | "origin"
    | "account"
    | "department"
    | "organization";
  from: string;
  keyword?: string;
  model?: string;
  organizationId?: number;
  origin?: string;
  provider?: string;
  runRef?: string;
  scene?: string;
  scope?: "own" | "workspace";
  selected?: string;
  status?: "running" | "succeeded" | "failed" | "cancelled" | "incomplete";
  to: string;
  usageStatus?: "reported" | "partial" | "unknown";
  zone: string;
};
export type AiUsageOptionsOutput = {
  items: Array<{
    agentNameStatus?:
      | "published"
      | "builtin"
      | "workflow"
      | "direct"
      | "unrecorded"
      | "unverified"
      | "restricted"
      | "error"
      | "multiple";
    label: string;
    value: string;
  }>;
};

export type AiUsageSeriesInput = {
  accountId?: number;
  agent?: string;
  agentOnly?: boolean;
  agentVersion?: string;
  departmentId?: number;
  from: string;
  grain?: "hour" | "day" | "week" | "month";
  model?: string;
  organizationId?: number;
  origin?: string;
  provider?: string;
  runRef?: string;
  scene?: string;
  scope?: "own" | "workspace";
  status?: "running" | "succeeded" | "failed" | "cancelled" | "incomplete";
  to: string;
  usageStatus?: "reported" | "partial" | "unknown";
  zone: string;
};
export type AiUsageSeriesOutput = {
  hasMore?: boolean;
  items: Array<{
    agentCount?: number;
    agentName?: string;
    agentNameStatus?:
      | "published"
      | "builtin"
      | "workflow"
      | "direct"
      | "unrecorded"
      | "unverified"
      | "restricted"
      | "error"
      | "multiple";
    averageRunTokens: number;
    bucket: string;
    bucketEnd?: string;
    bucketStart?: string;
    cacheMeasuredRequests?: number;
    cacheRate?: number;
    cachedTokens?: number;
    dimension: string;
    directRequests?: number;
    failedTokens: number;
    failures: number;
    finishedAt?: string;
    firstAt?: string;
    inputMeasured: number;
    inputTokens: number;
    lastAt?: string;
    measured: number;
    measuredRuns: number;
    outcomes?: string;
    outputMeasured: number;
    outputTokens: number;
    p95RunTokens: number;
    previousTotal?: number;
    reported: number;
    requests: number;
    runAgent?: string;
    runModel?: string;
    runOrigin?: string;
    runScene?: string;
    runVersion?: string;
    runs: number;
    totalTokens: number;
    unattributedRequests?: number;
    uncachedTokens?: number;
    version: string;
    versionCount?: number;
  }>;
};

export type AiUsageSummaryInput = {
  accountId?: number;
  agent?: string;
  agentOnly?: boolean;
  agentVersion?: string;
  departmentId?: number;
  from: string;
  model?: string;
  organizationId?: number;
  origin?: string;
  provider?: string;
  runRef?: string;
  scene?: string;
  scope?: "own" | "workspace";
  status?: "running" | "succeeded" | "failed" | "cancelled" | "incomplete";
  to: string;
  usageStatus?: "reported" | "partial" | "unknown";
  zone: string;
};
export type AiUsageSummaryOutput = {
  current: {
    agentCount?: number;
    agentName?: string;
    agentNameStatus?:
      | "published"
      | "builtin"
      | "workflow"
      | "direct"
      | "unrecorded"
      | "unverified"
      | "restricted"
      | "error"
      | "multiple";
    averageRunTokens: number;
    bucket: string;
    bucketEnd?: string;
    bucketStart?: string;
    cacheMeasuredRequests?: number;
    cacheRate?: number;
    cachedTokens?: number;
    dimension: string;
    directRequests?: number;
    failedTokens: number;
    failures: number;
    finishedAt?: string;
    firstAt?: string;
    inputMeasured: number;
    inputTokens: number;
    lastAt?: string;
    measured: number;
    measuredRuns: number;
    outcomes?: string;
    outputMeasured: number;
    outputTokens: number;
    p95RunTokens: number;
    previousTotal?: number;
    reported: number;
    requests: number;
    runAgent?: string;
    runModel?: string;
    runOrigin?: string;
    runScene?: string;
    runVersion?: string;
    runs: number;
    totalTokens: number;
    unattributedRequests?: number;
    uncachedTokens?: number;
    version: string;
    versionCount?: number;
  };
  legacy?: { inputTokens: number; outputTokens: number; runs: number };
  previous: {
    agentCount?: number;
    agentName?: string;
    agentNameStatus?:
      | "published"
      | "builtin"
      | "workflow"
      | "direct"
      | "unrecorded"
      | "unverified"
      | "restricted"
      | "error"
      | "multiple";
    averageRunTokens: number;
    bucket: string;
    bucketEnd?: string;
    bucketStart?: string;
    cacheMeasuredRequests?: number;
    cacheRate?: number;
    cachedTokens?: number;
    dimension: string;
    directRequests?: number;
    failedTokens: number;
    failures: number;
    finishedAt?: string;
    firstAt?: string;
    inputMeasured: number;
    inputTokens: number;
    lastAt?: string;
    measured: number;
    measuredRuns: number;
    outcomes?: string;
    outputMeasured: number;
    outputTokens: number;
    p95RunTokens: number;
    previousTotal?: number;
    reported: number;
    requests: number;
    runAgent?: string;
    runModel?: string;
    runOrigin?: string;
    runScene?: string;
    runVersion?: string;
    runs: number;
    totalTokens: number;
    unattributedRequests?: number;
    uncachedTokens?: number;
    version: string;
    versionCount?: number;
  };
  workspaceAvailable: boolean;
};
