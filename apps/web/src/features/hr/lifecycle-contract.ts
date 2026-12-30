import { z } from "zod";
import { ack } from "./contract";
import { settlementStage, wecomStatus } from "./departure-contract";

export const kinds = ["regularization", "transfer", "departure"] as const;
export const assignmentFields = [
  "job",
  "grade",
  "workplace",
  "employment",
  "category",
  "employer",
] as const;
export type Kind = (typeof kinds)[number];

const assignment = z
  .object({
    departmentId: z.number(),
    supervisorId: z.number(),
    department: z.string(),
    supervisor: z.string(),
    jobId: z.number(),
    gradeId: z.number(),
    job: z.string(),
    grade: z.string(),
    workplace: z.string(),
    employment: z.string(),
    category: z.string(),
    employer: z.string(),
  })
  .partial();

export const approvalFields = [
  "employee",
  "department",
  "job",
  "supervisor",
  "effectiveDate",
  "changeSummary",
] as const;
const approval = z.object({
  applicantId: z.number().optional(),
  previewId: z.string().optional(),
  externalNo: z.string().optional(),
  instanceId: z.string().optional(),
  syncStatus: z.string().optional(),
  businessStatus: z.string().optional(),
  reason: z.string().optional(),
  nodes: z
    .array(
      z.object({
        nodeId: z.enum(["supervisor", "hrManager"]),
        name: z.string().optional(),
        names: z.array(z.string()),
      }),
    )
    .optional(),
  values: z.record(z.string(), z.string()).optional(),
});

export const taskKeys = [
  "handover",
  "duties",
  "assets",
  "organization",
  "account",
  "wecom",
  "certificate",
] as const;
const task = z
  .object({
    ownerId: z.number(),
    ownerName: z.string(),
    successorId: z.number(),
    successorName: z.string(),
    dueDate: z.string(),
    result: z.string(),
    actor: z.string(),
    at: z.string(),
  })
  .partial();

const change = ack.extend({
  kind: z.enum(kinds),
  stale: z.boolean().optional(),
  recoverable: z.boolean().optional(),
  status: z.enum([
    "draft",
    "preview",
    "submitted",
    "cancelled",
    "applied",
    "approval",
    "returned",
    "failed",
    "unknown",
    "unverified",
    "ready",
  ]),
  effectiveDate: z.string(),
  before: assignment,
  after: assignment,
  details: z.object({
    reason: z.string().optional(),
    type: z.string().optional(),
    lastWorkingDay: z.string().optional(),
  }),
  settlementStage: settlementStage.optional(),
  wecom: wecomStatus.optional(),
  tasks: z.partialRecord(z.enum(taskKeys), task),
  approval,
});
export type Change = z.infer<typeof change>;

const assessment = z
  .object({
    goals: z.string(),
    selfReview: z.string(),
    managerReview: z.string(),
  })
  .partial();

export const employee = ack.extend({
  focusedChangeId: z.string().optional(),
  name: z.string(),
  employeeNo: z.string().optional(),
  status: z.enum(["active", "probation", "regular", "departed"]),
  actualDate: z.string(),
  provision: z.string().optional(),
  assignment,
  department: z.string(),
  supervisor: z.string(),
  onboardingId: z.string(),
  probationDue: z.string(),
  probation: assessment,
  today: z.string(),
  changes: z.array(change),
});
export type Employee = z.infer<typeof employee>;

// This projection is intentionally independent of HR's private employee dossier.
export const reviewList = z.object({
  items: z.array(
    ack.extend({
      ...assessment.shape,
      name: z.string(),
      department: z.string(),
      job: z.string(),
      probationDue: z.string(),
      canSelfReview: z.boolean(),
      canManagerReview: z.boolean(),
    }),
  ),
});
export type Review = z.infer<typeof reviewList>["items"][number];
export const templateReceipt = z.object({
  templateCode: z.string(),
  revision: z.number(),
});

export type Decision =
  | { event: "plan"; status: "probation" | "regular" }
  | { event: "request"; kind: Kind }
  | { event: "task"; change: Change; key: (typeof taskKeys)[number] }
  | { event: "preview" | "submit" | "apply" | "cancelChange"; change: Change }
  | { event: "template"; kind: Kind };

export function versionOf({ id, revision }: z.infer<typeof ack>) {
  return { id, revision };
}
