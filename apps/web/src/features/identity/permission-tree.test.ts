import { beforeAll, describe, expect, it } from "vitest";
import type { PermissionDefinition } from "@/api/generated/models";
import { changeLanguage, i18n } from "@/i18n";
import { resources } from "@/i18n/config";
import fixture from "./permission-catalog.fixture.json";
import {
  FRAMEWORK_APPLICATIONS,
  buildPermissionTree,
  permissionApplicationLabel,
  permissionApplicationPart,
  permissionLabel,
  permissionLabelParts,
  permissionModuleLabel,
  permissionModulePart,
  type PermissionLabelPart,
} from "./permission-tree";

type Language = "en" | "zh-CN";
type Resource = Record<string, unknown>;

const catalog: PermissionDefinition[] = fixture.items;
const LANGUAGES: readonly Language[] = ["en", "zh-CN"];
const entry = (code: string) => {
  const definition = catalog.find((item) => item.code === code);
  if (!definition) throw new Error(`Fixture has no permission ${code}`);
  return definition;
};

/** Resolves a resource key such as `admin:permissions.modules.plan` in one language. */
function resolve(language: Language, part: PermissionLabelPart) {
  const [namespace, ...path] = part.key.replace(":", ".").split(".");
  return path.reduce<unknown>(
    (node, segment) => (node as Resource | undefined)?.[segment],
    resources[language][namespace],
  );
}

function labelParts(definition: PermissionDefinition) {
  const capability = permissionLabelParts(definition);
  return [
    permissionApplicationPart(
      definition.application,
      definition.applicationLabelKey,
    ),
    capability.override,
    capability.meta,
    permissionModulePart(definition.application, definition.module),
    ...capability.segments,
    capability.action,
  ].filter((part): part is PermissionLabelPart => part !== undefined);
}

describe("permission catalog fixture", () => {
  it("holds one entry per permission-protected capability plus the four kernel meta permissions", () => {
    expect(catalog).toHaveLength(fixture.count);
    expect(new Set(catalog.map((item) => item.code)).size).toBe(catalog.length);
    expect(
      catalog
        .filter((item) => item.code.includes(":"))
        .map((item) => item.code)
        .sort(),
    ).toEqual([
      "access:manage",
      "assistant:use",
      "capability:approve",
      "temporary:approve",
    ]);
    for (const item of catalog) {
      expect(item.application, item.code).not.toBe("");
      expect(item.module, item.code).not.toBe("");
      expect(item.action, item.code).not.toBe("");
      // Capability names end with their action; meta permissions keep a colon.
      if (!item.code.includes(":"))
        expect(item.code.endsWith(`.${item.action}`), item.code).toBe(true);
    }
  });

  it("labels framework applications by their own key and business applications by the plugin key", () => {
    for (const item of catalog) {
      const application = permissionApplicationPart(
        item.application,
        item.applicationLabelKey,
      );
      expect(application.fallback, item.code).toBe(item.application);
      if (
        (FRAMEWORK_APPLICATIONS as readonly string[]).includes(item.application)
      )
        expect(application.key, item.code).toBe(
          `admin:permissions.apps.${item.application}`,
        );
      else expect(application.key, item.code).toBe(item.applicationLabelKey);
    }
    expect(
      new Set(catalog.map((item) => item.applicationLabelKey)).size,
    ).toBeGreaterThan(FRAMEWORK_APPLICATIONS.length);
  });
});

describe.each(LANGUAGES)("permission labels resolve in %s", (language) => {
  beforeAll(async () => {
    await changeLanguage(language, false);
  });

  it("has a non-empty resource for the application, module, every segment and the action of every entry", () => {
    for (const item of catalog) {
      for (const part of labelParts(item)) {
        const value = resolve(language, part);
        expect(typeof value, `${item.code} ${part.key}`).toBe("string");
        expect(value, `${item.code} ${part.key}`).not.toBe("");
      }
    }
  });

  it("renders exactly the resource strings through i18next, never a raw id or key", () => {
    for (const item of catalog) {
      const parts = permissionLabelParts(item);
      const whole = parts.override ?? parts.meta;
      const expected = (
        whole
          ? [resolve(language, whole)]
          : [parts.module, ...parts.segments, parts.action]
              .filter((part): part is PermissionLabelPart => !!part)
              .map((part) => resolve(language, part))
      ).join(" · ");
      const label = permissionLabel(item, i18n.t);
      expect(label, item.code).toBe(expected);
      expect(label, item.code).not.toMatch(/admin:permissions|:/);
    }
  });
});

describe("capability labels", () => {
  it("composes module, sub-object segments and action as specified", async () => {
    await changeLanguage("zh-CN", false);
    const label = (code: string) => permissionLabel(entry(code), i18n.t);
    expect(label("project.plan.create")).toBe("计划 · 创建");
    expect(label("memory.entity.data.archive")).toBe("实体 · 数据 · 归档");
    expect(label("settings.draft.publish")).toBe("系统配置 · 草稿 · 发布");
    expect(label("identity.accounts.admin.read")).toBe("账号 · 管理端 · 读取");
    expect(label("application.runtime.application.enable")).toBe("应用 · 启用");
    expect(label("application.runtime.installation.setVersionPolicy")).toBe(
      "安装实例 · 设置版本策略",
    );
    expect(label("project.task.assign.batch")).toBe("任务 · 指派 · 批量");
    expect(label("access:manage")).toBe("访问授权管理");
    await changeLanguage("en", false);
    expect(label("identity.accounts.admin.read")).toBe(
      "Accounts · Admin · Read",
    );
    expect(label("application.runtime.installation.setVersionPolicy")).toBe(
      "Installations · Set Version Policy",
    );
    expect(label("settings.draft.publish")).toBe(
      "System Settings · Draft · Publish",
    );
    expect(label("access:manage")).toBe("Access Administration");
  });

  it("keeps a module id shared by two applications distinct", async () => {
    await changeLanguage("zh-CN", false);
    expect(permissionModuleLabel("projects", "plan", i18n.t)).toBe("计划");
    expect(permissionModuleLabel("orchestration", "plan", i18n.t)).toBe(
      "执行方案",
    );
    expect(permissionModuleLabel("automation", "task", i18n.t)).toBe("任务");
    expect(permissionModuleLabel("projects", "task", i18n.t)).toBe("任务");
  });

  it("falls back to the raw id for an unknown application, module, segment and action", async () => {
    const unknown: PermissionDefinition = {
      code: "custom.widget.flux.rebuild",
      application: "custom-app",
      applicationLabelKey: "custom:missing",
      module: "widget",
      action: "rebuild",
      title: "",
      description: "",
      temporaryEligible: false,
      scopeConfigurable: false,
    };
    // The label key of the server is used as given; an empty one falls back
    // to the framework key of the application id.
    expect(permissionApplicationPart("custom-app", "custom:missing")).toEqual({
      key: "custom:missing",
      fallback: "custom-app",
    });
    expect(permissionApplicationPart("custom-app", "")).toEqual({
      key: "admin:permissions.apps.custom-app",
      fallback: "custom-app",
    });
    await changeLanguage("zh-CN", false);
    expect(
      permissionApplicationLabel("custom-app", "custom:missing", i18n.t),
    ).toBe("custom-app");
    const label = permissionLabel(unknown, i18n.t);
    expect(label).toBe("widget · flux · rebuild");
    expect(label).not.toMatch(/admin:|custom/);
  });
});

describe("permission tree structure", () => {
  beforeAll(async () => {
    await changeLanguage("en", false);
  });

  const tree = buildPermissionTree(catalog, () => false, i18n.t, "en");
  const application = (id: string) => {
    const group = tree.find((item) => item.id === id);
    if (!group) throw new Error(`Tree has no application ${id}`);
    return group;
  };

  it("lists framework applications first and business applications by label", () => {
    // "Personal mail" < "Projects" < "Workflow example test" in English.
    expect(tree.map((item) => item.id)).toEqual([
      ...FRAMEWORK_APPLICATIONS,
      "mail",
      "projects",
      "example-playground",
    ]);
  });

  it("groups every entry once under application → module and orders modules and capabilities by label", () => {
    const collator = new Intl.Collator("en", {
      numeric: true,
      sensitivity: "base",
    });
    const seen: string[] = [];
    for (const group of tree) {
      expect(group.total).toBe(
        group.modules.reduce((sum, module) => sum + module.entries.length, 0),
      );
      expect(group.modules.map((module) => module.label)).toEqual(
        group.modules.map((module) => module.label).sort(collator.compare),
      );
      for (const module of group.modules) {
        const labels = module.entries.map((item) =>
          permissionLabel(item, i18n.t),
        );
        expect(labels).toEqual([...labels].sort(collator.compare));
        for (const item of module.entries) {
          expect(item.application).toBe(group.id);
          expect(item.module).toBe(module.id);
          seen.push(item.code);
        }
      }
    }
    expect(seen).toHaveLength(catalog.length);
    expect(new Set(seen).size).toBe(catalog.length);
  });

  it("places the project and identity capabilities in their modules", () => {
    expect(application("projects").modules.map((module) => module.id)).toEqual([
      "import",
      "member",
      "owner",
      "plan",
      "project",
      "status",
      "task",
    ]);
    const identity = application("identity").modules.map((module) => module.id);
    for (const module of ["access", "account", "approval", "login", "role"])
      expect(identity).toContain(module);
    expect(
      application("identity").modules.find((module) => module.id === "account")
        ?.entries.length,
    ).toBeGreaterThan(1);
  });

  it("counts the selected capabilities of each module and application", () => {
    const selected = buildPermissionTree(
      catalog,
      (item) => item.module === "plan" && item.application === "projects",
      i18n.t,
      "en",
    );
    const projects = selected.find((item) => item.id === "projects");
    expect(projects?.selected).toBe(
      projects?.modules.find((module) => module.id === "plan")?.entries.length,
    );
    expect(
      projects?.modules.find((module) => module.id === "task")?.selected,
    ).toBe(0);
    expect(selected.find((item) => item.id === "identity")?.selected).toBe(0);
    expect(selected.find((item) => item.id === "orchestration")?.selected).toBe(
      0,
    );
  });
});
