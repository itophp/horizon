import assert from "node:assert/strict";
import { test } from "node:test";
import { selectSpecs } from "./e2e-changed.mjs";

test("selects the spec that owns the changed feature", () => {
  const { specs } = selectSpecs([
    "apps/web/src/features/identity/layout.tsx",
    "applications/identity/plugin.go",
  ]);
  assert.deepEqual(specs, ["identity"]);
});

test("falls back to the cheap cross-layer file for shared frontend code", () => {
  const { specs } = selectSpecs(["apps/web/src/i18n/config.ts"]);
  assert.deepEqual(specs, ["foundation"]);
});

test("exercises the inbox when its definition or standalone filter layout changes", () => {
  for (const file of [
    "applications/mail/runtime_v3.go",
    "apps/web/src/features/application-runtime/protocol/mail-message-list.tsx",
    "apps/web/src/features/application-runtime/protocol/layout-renderer.tsx",
    "apps/web/src/features/application-runtime/protocol/list-filters.tsx",
    "apps/web/src/components/shared/list-query/list-query-bar.tsx",
  ]) {
    assert.ok(selectSpecs([file]).specs.includes("mail"), file);
  }
});

test("runs an edited spec even when nothing else changed", () => {
  const { specs } = selectSpecs(["apps/web/e2e/webmcp.spec.ts"]);
  assert.deepEqual(specs, ["webmcp"]);
});

test("selects the real example for stack renderer and layout declaration changes", () => {
  for (const path of [
    "applications/example/playground.go",
    "apps/web/src/features/application-runtime/protocol/layout-renderer.tsx",
    "apps/web/src/features/application-runtime/protocol/layout-presence.ts",
    "apps/web/src/features/application-runtime/protocol/protocol-page.tsx",
    "apps/web/src/features/application-runtime/protocol/protocol.css",
    "foundation/kernel/applicationruntime/layout_contract.go",
    "internal/layoutschema/page.go",
  ])
    assert.ok(selectSpecs([path]).specs.includes("runtime-layout"), path);
});

test("selects the usage report independently of the AI workbench", () => {
  for (const path of [
    "applications/aiusage/runtime.go",
    "apps/web/src/features/ai/usage/runtime-sections.tsx",
    "apps/web/src/features/application-runtime/protocol/runtime-tabs.tsx",
    "apps/web/e2e/ai-usage.spec.ts",
  ]) {
    assert.deepEqual(selectSpecs([path]).specs, ["ai-usage"]);
  }
  assert.deepEqual(selectSpecs(["apps/web/src/features/ai/page.tsx"]).specs, [
    "ai",
  ]);
});

test("keeps documentation and rule batches out of the browser", () => {
  const { specs, unmapped } = selectSpecs([
    "docs/testing.md",
    "AGENTS.md",
    "apps/web/e2e/AGENTS.md",
    ".agents/skills/baseline-quality-gates/SKILL.md",
  ]);
  assert.deepEqual(specs, []);
  assert.deepEqual(unmapped, []);
});

test("reports backend paths that have no browser route instead of guessing", () => {
  const { specs, unmapped } = selectSpecs(["deployment/database/init.sql"]);
  assert.deepEqual(specs, []);
  assert.deepEqual(unmapped, ["deployment/database/init.sql"]);
});

test("routes backend modules to the feature they back", () => {
  assert.deepEqual(
    selectSpecs(["foundation/kernel/workflow/engine.go"]).specs,
    ["ai"],
  );
  assert.deepEqual(
    selectSpecs(["foundation/system/orchestration/module.go"]).specs,
    ["capabilities"],
  );
  assert.deepEqual(
    selectSpecs(["foundation/runtime/app/capabilities.go"]).specs,
    ["foundation"],
  );
  assert.deepEqual(
    selectSpecs(["foundation/system/notifications/service.go"]).specs,
    ["notifications"],
  );
  assert.deepEqual(
    selectSpecs(["foundation/integrations/mcp/registry.go"]).specs,
    ["mcp"],
  );
  assert.deepEqual(selectSpecs(["foundation/db/query/mcp.sql"]).specs, ["mcp"]);
  assert.deepEqual(
    selectSpecs(["foundation/system/identity/catalog.go"]).specs,
    ["identity"],
  );
});

test("keeps harness and dependency edits out of the browser run", () => {
  const { specs, unmapped } = selectSpecs([
    "cmd/horizon-cli/project.go",
    "package.json",
    "apps/web/playwright.config.ts",
    "apps/web/vite.config.ts",
    "go.mod",
    "_tmp_24989_06f42f13d4a08dea5389387a78935a0e",
  ]);
  assert.deepEqual(specs, []);
  assert.deepEqual(unmapped, []);
});
