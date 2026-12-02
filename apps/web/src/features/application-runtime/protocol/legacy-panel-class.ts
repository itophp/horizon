// Published definitions can still contain the old panel class.
export const legacyPanelClass = "admin-panel";

export function withoutLegacyPanelClass(className: string) {
  return className
    .split(/\s+/)
    .filter((name) => name && name !== legacyPanelClass)
    .join(" ");
}
