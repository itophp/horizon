import { readFileSync } from "node:fs";
import { expect, it } from "vitest";
import { runtimePageV3Schema } from "@/api/generated/runtime";

const layouts = JSON.parse(
  readFileSync("../../internal/layoutschema/testdata/layouts.json", "utf8"),
) as { name: string; version?: string; valid: boolean; layout: unknown }[];

it.each(layouts)("validates the Go layout contract: $name", (example) => {
  const result = runtimePageV3Schema.safeParse({
    id: "sample",
    schemaVersion: "3.0",
    layoutVersion: example.version,
    route: "/sample",
    titleKey: "sample:title",
    permission: "sample.read",
    root: { type: "layout", layout: example.layout },
  });
  expect(result.success).toBe(example.valid);
});
