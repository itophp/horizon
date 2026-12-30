import type { ComponentType, ReactNode } from "react";
import type { RouteObject } from "react-router";

// Browser-issued values stay local until the original requester submits the
// protected control. A plugin only receives its own capability's receipt.
export interface SecureControl {
  field: string;
  prepare: () => Promise<{
    value: string;
    render: (receipt: unknown) => ReactNode;
  }>;
}

export interface FrontendPlugin {
  id: string;
  routes: RouteObject[];
  menus: {
    to: string;
    labelKey: string;
    icon: ComponentType;
    permissions: string[];
  }[];
  translations: Record<"en" | "zh-CN", Record<string, object>>;
  /**
   * Label keys of permission modules, keyed by module id. A module id can occur
   * in several applications with different meanings (`plan` is a project plan
   * and an execution plan), so `<applicationId>.<moduleId>` scopes a label to
   * one application and wins over the bare module id.
   */
  permissionModules?: Record<string, string>;
  permissionActions?: Record<string, string>;
  secureControls?: Record<string, SecureControl>;
}

export function scopedPermissionModule(application: string, module: string) {
  return `${application}.${module}`;
}

// Labels are keyed by names that come from the server, so never resolve
// prototype members such as "constructor".
export function pluginLabel(
  labels: Record<string, string> | undefined,
  name: string,
) {
  return labels && Object.hasOwn(labels, name) ? labels[name] : undefined;
}

// Application-scoped module labels win over module ids shared across applications.
export function permissionModuleLabelKey(
  modules: Record<string, string> | undefined,
  application: string,
  module: string,
) {
  return (
    pluginLabel(modules, scopedPermissionModule(application, module)) ??
    pluginLabel(modules, module)
  );
}

function translationLeaves(value: object, prefix = ""): string[] {
  return Object.entries(value)
    .flatMap(([key, item]) => {
      const path = prefix ? `${prefix}.${key}` : key;
      return item !== null && typeof item === "object" && !Array.isArray(item)
        ? translationLeaves(item, path)
        : [path];
    })
    .sort();
}

export function registerFrontendPlugins(plugins: FrontendPlugin[]) {
  const ids = new Set<string>();
  const paths = new Set<string>();
  const menuPaths = new Set<string>();
  const namespaces = new Set<string>();
  const permissionModules: Record<string, string> = {};
  const permissionActions: Record<string, string> = {};
  const secureControls = new Map<string, SecureControl>();
  for (const plugin of plugins) {
    if (ids.has(plugin.id))
      throw new Error(`Duplicate frontend plugin: ${plugin.id}`);
    ids.add(plugin.id);
    for (const [action, control] of Object.entries(
      plugin.secureControls ?? {},
    )) {
      if (secureControls.has(action))
        throw new Error(`Duplicate secure control: ${action}`);
      secureControls.set(action, control);
    }
    const english = Object.keys(plugin.translations.en).sort();
    const chinese = Object.keys(plugin.translations["zh-CN"]).sort();
    if (JSON.stringify(english) !== JSON.stringify(chinese))
      throw new Error(`Plugin locale namespace mismatch: ${plugin.id}`);
    for (const namespace of english) {
      if (
        JSON.stringify(translationLeaves(plugin.translations.en[namespace])) !==
        JSON.stringify(
          translationLeaves(plugin.translations["zh-CN"][namespace]),
        )
      ) {
        throw new Error(
          `Plugin locale key mismatch: ${plugin.id}/${namespace}`,
        );
      }
      if (namespaces.has(namespace))
        throw new Error(`Duplicate plugin namespace: ${namespace}`);
      namespaces.add(namespace);
    }
    for (const key of [
      ...Object.values(plugin.permissionModules ?? {}),
      ...Object.values(plugin.permissionActions ?? {}),
    ]) {
      const separator = key.indexOf(":");
      const namespace = key.slice(0, separator);
      const path = key.slice(separator + 1);
      const resource = plugin.translations.en[namespace];
      if (
        separator <= 0 ||
        !resource ||
        !translationLeaves(resource).includes(path)
      ) {
        throw new Error(
          `Plugin permission label missing translation: ${plugin.id}/${key}`,
        );
      }
    }
    for (const [name, key] of Object.entries(plugin.permissionModules ?? {})) {
      if (Object.hasOwn(permissionModules, name))
        throw new Error(`Duplicate permission module: ${name}`);
      permissionModules[name] = key;
    }
    for (const [name, key] of Object.entries(plugin.permissionActions ?? {})) {
      if (Object.hasOwn(permissionActions, name))
        throw new Error(`Duplicate permission action: ${name}`);
      permissionActions[name] = key;
    }
    for (const menu of plugin.menus) {
      if (menuPaths.has(menu.to))
        throw new Error(`Duplicate plugin menu: ${menu.to}`);
      menuPaths.add(menu.to);
    }
    for (const route of plugin.routes) {
      if (route.path && paths.has(route.path))
        throw new Error(`Duplicate plugin route: ${route.path}`);
      if (route.path) paths.add(route.path);
    }
  }
  return {
    routes: plugins.flatMap((plugin) => plugin.routes),
    menus: plugins.flatMap((plugin) => plugin.menus),
    translations: plugins.map((plugin) => plugin.translations),
    permissionModules,
    permissionActions,
    secureControls,
  };
}

// A plugin must never silently replace a platform translation namespace.
export function assertTranslationNamespaces(
  core: Record<"en" | "zh-CN", Record<string, object>>,
  translations: FrontendPlugin["translations"][],
) {
  for (const language of ["en", "zh-CN"] as const) {
    for (const contribution of translations) {
      for (const namespace of Object.keys(contribution[language])) {
        if (Object.hasOwn(core[language], namespace)) {
          throw new Error(
            `Plugin namespace conflicts with platform: ${language}/${namespace}`,
          );
        }
      }
    }
  }
}

// Menu visibility is a presentation filter; Gateway remains authoritative.
export function canShowMenu(
  required: readonly string[],
  granted: readonly string[],
) {
  return (
    required.length === 0 ||
    required.some((permission) => granted.includes(permission))
  );
}
