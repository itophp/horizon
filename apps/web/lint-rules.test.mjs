import { test } from "node:test";
import assert from "node:assert/strict";
import { fileURLToPath, URL } from "node:url";
import { ESLint } from "eslint";

const eslint = new ESLint({
  cwd: fileURLToPath(new URL(".", import.meta.url)),
  overrideConfigFile: fileURLToPath(
    new URL("./eslint.config.js", import.meta.url),
  ),
});
const projectRuleIDs = new Set([
  "project/i18n-text",
  "project/shadcn-controls",
  "no-restricted-syntax",
]);

async function messages(source, filePath = "src/features/rule-fixture.tsx") {
  assert.equal(await eslint.isPathIgnored(filePath), false, filePath);
  const [result] = await eslint.lintText(source, { filePath });
  assert.equal(result.fatalErrorCount, 0, JSON.stringify(result.messages));
  return result.messages.filter(({ ruleId }) => projectRuleIDs.has(ruleId));
}

async function rejects(source, ruleId, filePath) {
  const found = await messages(source, filePath);
  assert.ok(
    found.some(
      (message) => message.ruleId === ruleId && message.severity === 2,
    ),
    `${filePath ?? "feature"} should reject ${source} via ${ruleId}`,
  );
}

test("localized visible copy and technical attributes remain valid", async () => {
  assert.deepEqual(
    await messages(
      "export const View = ({t}) => <><Button type='submit'>{t('actions.save')}</Button><Input id='name' placeholder={t('echo.placeholder')}/></>;",
    ),
    [],
  );
});
test("requires shadcn controls in feature code and allows technical inputs", async () => {
  for (const control of [
    "<button />",
    "<input type='checkbox' />",
    "<details />",
    "<table />",
    "<hr />",
  ]) {
    await rejects(`const view = ${control};`, "project/shadcn-controls");
  }
  assert.deepEqual(
    await messages(
      "const view = <form><input type='file'/><input type={'hidden'}/><Input /><Table /></form>;",
    ),
    [],
  );
});
test("rejects literal visible copy and accessibility/placeholder copy", async () => {
  for (const source of [
    "export const View = () => <button>Save</button>;",
    "export const View = () => <input placeholder='Name'/>;",
    "export const View = () => <button aria-label={'Save'}/>;",
    "export const View = () => <p>{'Welcome'}</p>;",
  ])
    await rejects(source, "project/i18n-text");
});
test("rejects requests that bypass the SDK boundary", async () => {
  for (const [directory, call] of [
    ["app", "fetch('/api/records')"],
    ["features", "window.fetch('/api/records')"],
    ["components", "globalThis.fetch('/api/records')"],
  ]) {
    await rejects(
      `export async function load() { return ${call}; }`,
      "no-restricted-syntax",
      `src/${directory}/rule-fixture.ts`,
    );
  }
});

test("allows UI primitives, unit fixtures, and shared SDK client requests", async () => {
  assert.deepEqual(
    await messages(
      "export const Control = () => <button />;",
      "src/components/ui/rule-fixture.tsx",
    ),
    [],
  );
  assert.deepEqual(
    await messages(
      "export const View = () => <button>Fixture</button>;",
      "src/features/rule-fixture.test.tsx",
    ),
    [],
  );
  assert.deepEqual(
    await messages(
      "export const load = () => fetch('/api/records');",
      "src/api/client/rule-fixture.ts",
    ),
    [],
  );
});
