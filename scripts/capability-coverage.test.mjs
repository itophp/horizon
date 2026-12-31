import { analyze } from "./capability-coverage.mjs";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdtempSync, mkdirSync, writeFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";

test("Web analysis resolves real aliases and finite choices and keeps unknown paths blocking", (t) => {
  const dir = mkdtempSync(join(tmpdir(), "capability-check-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  mkdirSync(join(dir, "src/lib"), { recursive: true });
  mkdirSync(join(dir, "src/api/generated"), { recursive: true });
  const write = (file, s) => writeFileSync(join(dir, file), s);
  write(
    "tsconfig.json",
    JSON.stringify({
      compilerOptions: { strict: true, skipLibCheck: true },
      include: ["src"],
    }),
  );
  write(
    "src/lib/capabilities.ts",
    "export function runtimeExecute(name:string,v:string){}",
  );
  write(
    "src/api/generated/baseline.ts",
    "export function otherWrite(){}; export function capabilityInvoke(key:string,opts:object){}",
  );
  write(
    "src/entry.ts",
    [
      'import {runtimeExecute as execute} from "./lib/capabilities";',
      'import {otherWrite, capabilityInvoke as raw} from "./api/generated/baseline";',
      'import * as sdk from "./api/generated/baseline";',
      "const {capabilityInvoke: sendToGateway} = sdk;",
      'const alias=execute; const version="1.0.0";',
      'function send(action:"create"|"save", unknown:string){',
      "alias(`record.${action}`,version);",
      "alias(unknown,version);",
      "otherWrite();",
      'fetch("/not-a-gateway");',
      'raw("record.get", {"version":"2.0.0"});',
      'raw("record.stale", {"version":unknown});',
      'raw("record.shadow", {[unknown]:"2.0.0"});',
      'sendToGateway("record.detail", {version});',
      '(sdk["capabilityInvoke"] as typeof raw)("record.delete", {version});',
      '(raw!)("record.archive", {version});',
      'raw(unknown as "record.write", {version});',
      'sdk[unknown as keyof typeof sdk]("record.unknown", {version});',
      'const claimed = unknown as "record.fake"; const viaAlias = claimed;',
      'const pin = unknown as "1.0.0";',
      "raw(viaAlias, {version});",
      'raw("record.cast", {version: pin});',
      'raw.call(null, "record.call", {version});',
      'sendToGateway.apply(null, ["record.apply", {version}]);',
      'const viaBind = raw.bind(null, "record.bound"); viaBind({version});',
      'const guarded = unknown && (unknown === "a" ? "record.one" : "record.two");',
      "if (guarded) raw(guarded, {version});",
      'const unsafe = unknown && (unknown as "record.unsafe");',
      "if (unsafe) raw(unsafe, {version});",
      "}",
      "function runtimeExecute(fake:string){}",
      'runtimeExecute("fake.literal");',
    ].join("\n"),
  );
  const results = analyze(dir, {});
  assert.deepEqual(
    results
      .filter((r) => r.name)
      .map((r) => r.name)
      .sort(),
    [
      "record.archive",
      "record.create",
      "record.delete",
      "record.detail",
      "record.get",
      "record.one",
      "record.save",
      "record.two",
    ],
  );
  assert.equal(results.find((r) => r.name === "record.get").version, "2.0.0");
  assert.deepEqual(
    results.filter((r) => r.reason === "unresolved").map((r) => r.path),
    [
      "gateway",
      "transport",
      "http",
      "gateway",
      "gateway",
      "gateway",
      "unresolved_sdk",
      "gateway",
      "gateway",
      "unresolved_sdk",
      "unresolved_sdk",
      "unresolved_sdk",
      "gateway",
    ],
  );
  assert.ok(!JSON.stringify(results).includes("not-a-gateway"));
});

test("a lazy page cannot reuse an unmounted SDK exception", (t) => {
  const dir = mkdtempSync(join(tmpdir(), "capability-page-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  mkdirSync(join(dir, "src/lib"), { recursive: true });
  const write = (file, s) => writeFileSync(join(dir, file), s);
  write(
    "tsconfig.json",
    JSON.stringify({
      compilerOptions: { module: "esnext", moduleResolution: "bundler" },
      include: ["src"],
    }),
  );
  const invocation = 'invoke(\n  "archived.delete"\n)';
  write(
    "src/lib/capabilities.ts",
    "function invoke(name:string){}; export const old=()=>" +
      invocation.replaceAll("\n", "\r\n") +
      '; export const current=()=>invoke("current.read");',
  );
  write(
    "src/page.ts",
    'import {old as remove} from "./lib/capabilities"; export const callback=remove;',
  );
  const shared = 'import {current} from "./lib/capabilities";current();';
  write("src/main.ts", shared);
  const key =
    "lib/capabilities.ts:invoke:archived.delete:" +
    createHash("sha256").update(invocation).digest("hex");
  const reviews = { [key]: { version: "1.0.0", reason: "unused" } };
  const reason = () =>
    analyze(dir, reviews).find((r) => r.name === "archived.delete").reason;
  assert.equal(reason(), "unused");
  write("src/main.ts", shared + 'import("./page");');
  assert.equal(reason(), "unresolved");
});

test("only mounted bilingual namespaces count for the Web plugin", (t) => {
  const dir = mkdtempSync(join(tmpdir(), "plugin-check-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  mkdirSync(join(dir, "src/app/plugins"), { recursive: true });
  const write = (file, s) => writeFileSync(join(dir, file), s);
  write(
    "tsconfig.json",
    JSON.stringify({ compilerOptions: { jsx: "preserve" }, include: ["src"] }),
  );
  write(
    "src/app/plugins/registry.ts",
    "export function registerFrontendPlugins(list: unknown[]){}",
  );
  write(
    "src/app/plugins/builtins.tsx",
    [
      'import {registerFrontendPlugins as install} from "./registry";',
      'const translations = {en: { records: {} }, "zh-CN": { records: {} }};',
      'const ok = {id:"mounted", translations:translations};',
      'const no = {id:"unmounted", translations:translations};',
      'const bad = {id:"missing", translations:{en:{records:{}}, "zh-CN":{}}};',
      "export const frontendExtensions = install([ok,bad]);",
    ].join("\n"),
  );
  const plugins = [];
  analyze(dir, {}, plugins);
  assert.deepEqual(plugins, [{ id: "mounted", namespaces: ["records"] }]);
});
