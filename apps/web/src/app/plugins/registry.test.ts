import { describe, expect, it } from "vitest";
import {
  assertTranslationNamespaces,
  permissionModuleLabelKey,
  registerFrontendPlugins,
  type FrontendPlugin,
} from "./registry";

const plugin: FrontendPlugin = {
  id: "com.horizon.test",
  routes: [{ path: "/test" }],
  menus: [],
  translations: {
    en: { test: { title: "Test" } },
    "zh-CN": { test: { title: "测试" } },
  },
};

describe("frontend plugin registry", () => {
  it("binds each protected browser control to exactly one action", () => {
    const control = {
      field: "key",
      prepare: async () => ({ value: "local", render: () => null }),
    };
    const secureControls = { "test.issue": control };
    expect(
      registerFrontendPlugins([
        { ...plugin, secureControls },
      ]).secureControls.get("test.issue"),
    ).toBe(control);
    expect(() =>
      registerFrontendPlugins([
        { ...plugin, secureControls },
        { ...plugin, id: "other", secureControls },
      ]),
    ).toThrow(/Duplicate secure control/);
  });

  it("collects plugin routes and localized resources", () => {
    const registry = registerFrontendPlugins([plugin]);
    expect(registry.routes).toEqual(plugin.routes);
    expect(registry.translations[0]).toEqual(plugin.translations);
  });
  it("rejects duplicate plugin ids and route paths", () => {
    expect(() => registerFrontendPlugins([plugin, plugin])).toThrow(
      /Duplicate frontend plugin/,
    );
    expect(() =>
      registerFrontendPlugins([
        plugin,
        {
          ...plugin,
          id: "com.horizon.other",
          translations: { en: {}, "zh-CN": {} },
        },
      ]),
    ).toThrow(/Duplicate plugin route/);
  });
});

it("rejects plugin translation namespaces owned by the platform", () => {
  const core = { en: { common: {} }, "zh-CN": { common: {} } };
  expect(() =>
    assertTranslationNamespaces(core, [
      { en: { common: {} }, "zh-CN": { common: {} } },
    ]),
  ).toThrow(/conflicts with platform/);
});

it("rejects missing translation keys in a plugin locale", () => {
  expect(() =>
    registerFrontendPlugins([
      {
        ...plugin,
        translations: {
          en: { test: { title: "Test" } },
          "zh-CN": { test: { other: "测试" } },
        },
      },
    ]),
  ).toThrow(/locale key mismatch/);
});

it("requires plugin permission labels in its own translations", () => {
  expect(() =>
    registerFrontendPlugins([
      { ...plugin, permissionActions: { "test:write": "test:missing" } },
    ]),
  ).toThrow(/permission label missing translation/);
  expect(() =>
    registerFrontendPlugins([
      { ...plugin, permissionModules: { "test.plan": "test:missing" } },
    ]),
  ).toThrow(/permission label missing translation/);
});

describe("plugin permission module labels", () => {
  const labelled: FrontendPlugin = {
    ...plugin,
    permissionModules: {
      test: "test:title",
      "test.plan": "test:title",
    },
  };

  it("collects module labels and keeps capability overrides separate", () => {
    const registry = registerFrontendPlugins([
      { ...labelled, permissionActions: { "test.plan.create": "test:title" } },
    ]);
    expect(registry.permissionModules).toEqual({
      test: "test:title",
      "test.plan": "test:title",
    });
    expect(registry.permissionActions).toEqual({
      "test.plan.create": "test:title",
    });
  });

  it("prefers the application-scoped label over a shared module id", () => {
    const modules = {
      plan: "test:executionPlan",
      "projects.plan": "test:projectPlan",
    };
    expect(permissionModuleLabelKey(modules, "projects", "plan")).toBe(
      "test:projectPlan",
    );
    expect(permissionModuleLabelKey(modules, "orchestration", "plan")).toBe(
      "test:executionPlan",
    );
    expect(
      permissionModuleLabelKey(modules, "projects", "task"),
    ).toBeUndefined();
    // Module ids come from the server catalog and never resolve prototype keys.
    expect(
      permissionModuleLabelKey({}, "projects", "constructor"),
    ).toBeUndefined();
  });

  it("rejects a module label declared by two plugins", () => {
    expect(() =>
      registerFrontendPlugins([
        labelled,
        {
          ...plugin,
          id: "com.horizon.other",
          routes: [],
          translations: {
            en: { other: { title: "Other" } },
            "zh-CN": { other: { title: "其他" } },
          },
          permissionModules: { test: "other:title" },
        },
      ]),
    ).toThrow(/Duplicate permission module/);
  });
});
