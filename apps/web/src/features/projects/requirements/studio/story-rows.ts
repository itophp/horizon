import type { RequirementDocument, Story } from "../model";
import { nextCode, updateRow } from "../state";
import { parseRows } from "./clipboard";

export const storyColumns = [
  "name",
  "role",
  "description",
  "source",
  "acceptance",
] as const;

export type StoryInput = Pick<Story, "name"> &
  Partial<Pick<Story, (typeof storyColumns)[number]>> & {
    appId?: string | null;
    developmentStatus?: Story["developmentStatus"] | "";
    moduleName?: string;
  };

// Six-column sheets include the module after the role. Shorter imports
// retain the original story-only column order.
const withModule = [
  "name",
  "role",
  "moduleName",
  "description",
  "source",
  "acceptance",
] as const;
export function resolveStoryModule(doc: RequirementDocument, name: string) {
  const existing = doc.apps.find((a) => a.name === name);
  if (existing) return { doc, appId: existing.id };
  const appId = nextCode(doc, "apps");
  return {
    doc: updateRow(doc, "apps", { id: appId, name, group: "", version: "1.0" }),
    appId,
  };
}

export function parseStoryRows(text: string): StoryInput[] | null {
  const rows = parseRows(text);
  if (!rows.length || rows.some((r) => !r[0] || r.length > withModule.length))
    return null;
  return rows.map((row) => {
    const story: StoryInput = { name: row[0] };
    const fields = row.length === withModule.length ? withModule : storyColumns;
    row.forEach((value, index) => {
      story[fields[index]] = value;
    });
    return story;
  });
}

export function appendStories(
  doc: RequirementDocument,
  rows: StoryInput[],
  selectedModule?: string,
): RequirementDocument {
  if (!rows.length) return doc;
  let next = { ...doc, stories: doc.stories.slice() };
  for (const row of rows) {
    const moduleName = row.moduleName?.trim();
    // Only an explicit module column takes precedence over the current folder.
    let appId =
      row.appId ?? (row.moduleName === undefined ? selectedModule : undefined);
    if (moduleName)
      ({ doc: next, appId } = resolveStoryModule(next, moduleName));
    const id = nextCode(next, "stories");
    next.stories.push({
      id,
      version: "r1",
      ...(row.developmentStatus
        ? { developmentStatus: row.developmentStatus }
        : {}),
      ...(appId ? { appId } : {}),
      name: row.name.trim(),
      role: row.role?.trim() ?? "",
      description: row.description ?? "",
      source: row.source ?? "",
      acceptance: row.acceptance ?? "",
    });
  }
  return next;
}
