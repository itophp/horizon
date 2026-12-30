import { z } from "zod";

const record = z.object({
  id: z.string().min(1),
  name: z.string().trim().min(1),
  version: z.string().min(1),
});
const ids = z.array(z.string());
const edge = z.object({
  id: z.string().min(1),
  to: z.string().min(1),
  condition: z.string(),
});
const feature = record.extend({
  status: z.enum(["add", "change", "dependency", "retained"]),
});
const flow = record.extend({ featureIds: ids });
const application = record.extend({ group: z.string() });
const story = record.extend({
  description: z.string(),
  source: z.string(),
  acceptance: z.string(),
});
const step = record.extend({
  flowId: z.string(),
  role: z.string(),
  appId: z.string(),
  storyIds: ids,
  pageIds: ids,
  fieldIds: ids,
  edges: z.array(edge),
});
const architecture = record.extend({
  kind: z.string(),
  rule: z.string(),
  source: z.string(),
});
const page = architecture.extend({
  appId: z.string(),
  parentId: z.string(),
  role: z.string(),
  fieldIds: ids,
  jumps: z.array(edge),
});
const field = architecture.extend({
  objectId: z.string(),
  refObjectId: z.string(),
});

export const documentSchema = z.object({
  schemaVersion: z.literal(1),
  features: z.array(feature),
  flows: z.array(flow),
  apps: z.array(application),
  stories: z.array(story),
  steps: z.array(step),
  pages: z.array(page),
  fields: z.array(field),
  objects: z.array(record),
});
export const requirement = record.extend({
  storyIds: ids,
  description: z.string(),
  acceptance: z.string(),
});
// Plan snapshots keep their closed v1 shape. Only the independent library
// carries the analysis links and may load drafts predating these columns.
export const developmentStatus = z.enum([
  "pending",
  "developing",
  "ready_for_test",
  "testing",
  "completed",
  "released",
]);
export type DevelopmentStatus = z.infer<typeof developmentStatus>;
const libraryFlow = flow.extend({
  developmentStatus: developmentStatus.optional(),
  appId: z.string().optional(),
  storyIds: ids.optional(),
  pageIds: ids.optional(),
  objectIds: ids.optional(),
});
const libraryStep = step.extend({
  description: z.string().optional(),
  objectIds: ids.optional(),
});
const libraryStory = story.extend({
  developmentStatus: developmentStatus.optional(),
  role: z.string().optional(),
  appId: z.string().min(1).optional(),
});
const libraryObject = record.extend({ description: z.string().optional() });
export const librarySchema = documentSchema.extend({
  features: z.array(requirement),
  flows: z.array(libraryFlow),
  steps: z.array(libraryStep),
  stories: z.array(libraryStory),
  objects: z.array(libraryObject),
});
export type Feature = z.infer<typeof record> &
  Partial<z.infer<typeof feature> & z.infer<typeof requirement>>;
export type RequirementDocument = Omit<
  z.infer<typeof librarySchema>,
  "features"
> & { features: Feature[] };
export type Flow = z.infer<typeof libraryFlow>;
export type App = z.infer<typeof application>;
export type Story = z.infer<typeof libraryStory>;
export type Step = z.infer<typeof libraryStep>;
export type Page = z.infer<typeof page>;
export type Field = z.infer<typeof field>;
export type BusinessObject = z.infer<typeof libraryObject>;
export type Edge = z.infer<typeof edge>;
export type Collection = Exclude<keyof RequirementDocument, "schemaVersion">;
export type Architecture = "pages" | "fields";
interface LinkedProps {
  doc: RequirementDocument;
  steps: Step[];
  selectedId: string;
  onSelect: (id: string) => void;
  onEdit: (id: string, section?: "edges" | "links") => void;
}
export interface GridProps extends LinkedProps {
  readOnly: boolean;
  onChange: (next: RequirementDocument) => void;
  onInsert: () => void;
  onStory: (id: string) => void;
  onRef: (kind: Architecture, id: string) => void;
  onFilter: () => void;
  onUndo: () => void;
  onRedo: () => void;
  canUndo: boolean;
  canRedo: boolean;
}
export interface GraphProps extends LinkedProps {
  highlightIds: string[];
  onApp: (id: string) => void;
  onFlow: (id: string) => void;
  full: boolean;
  onFull: () => void;
}
export function emptyDocument(): RequirementDocument {
  return {
    schemaVersion: 1,
    features: [],
    flows: [],
    apps: [],
    stories: [],
    steps: [],
    pages: [],
    fields: [],
    objects: [],
  };
}
