// Keep provider collection and the renderer in agreement on which data can
// stay mounted during a list transition.
export function ownsList(kind: string) {
  return kind === "table-panel" || kind === "mail-message-list";
}

export function keepsListVisible(kind: string) {
  return (
    ownsList(kind) ||
    kind === "search-picker-panel" ||
    kind === "knowledge-pagination" ||
    kind === "ai-usage-requests" ||
    kind === "ai-usage-runs" ||
    kind === "ai-usage-rankings"
  );
}

// These embedded editors own local state outside the query cache. Table
// dialogs register when opened, so a page that only shows rows stays evictable.
export const editorKinds = new Set([
  "record-form-panel",
  "action-form",
  "change-list-form",
  "mail-compose-form",
  "mail-mailbox-form",
  "file-review-form",
  "batch-import",
  "inline-input",
  "identity-security-panel",
  "identity-governance-panel",
  "ai-agent-settings",
  "ai-agent-bindings",
  "ai-model-settings",
  "settings-panel",
  "menu-order-panel",
  "dictionary-panel",
  "remote-mcp-panel",
  "webmcp-panel",
]);
