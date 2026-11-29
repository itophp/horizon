import { expect, it } from "vitest";
import { projectFrontendPlugin } from "./plugin";
import { permissionModuleLabelKey } from "@/app/plugins/registry";
import { resources } from "@/i18n/config";

function resolve(language: "en" | "zh-CN", key: string) {
  const [namespace, ...path] = key.split(":");
  return path
    .join(".")
    .split(".")
    .reduce<unknown>(
      (node, part) => (node as Record<string, unknown> | undefined)?.[part],
      resources[language][namespace],
    );
}

it("contributes only translations and permission labels, not page routes", () => {
  expect(projectFrontendPlugin.routes).toEqual([]);
  expect(projectFrontendPlugin.menus).toEqual([]);
  expect(resources.en.projects.heading).toBeTruthy();
  expect(resources["zh-CN"].projects.heading).toBeTruthy();
  expect(projectFrontendPlugin.permissionModules?.projects).toBe(
    "projects:heading",
  );
});

it("labels every project module in both languages without leaving the plugin namespace", () => {
  const modules = projectFrontendPlugin.permissionModules ?? {};
  for (const module of ["project", "plan", "task", "member", "import"]) {
    const key = permissionModuleLabelKey(modules, "projects", module);
    expect(key, module).toMatch(/^projects:/);
    for (const language of ["en", "zh-CN"] as const) {
      const label = resolve(language, key ?? "");
      expect(typeof label, `${language} ${module}`).toBe("string");
      expect(label, `${language} ${module}`).not.toBe("");
    }
  }
  // A module id shared with another application is not labelled by this plugin.
  expect(permissionModuleLabelKey(modules, "orchestration", "plan")).toBe(
    undefined,
  );
});
