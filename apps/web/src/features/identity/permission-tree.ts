import type { TFunction } from "i18next";
import { frontendExtensions } from "@/app/plugins/builtins";
import { permissionModuleLabelKey, pluginLabel } from "@/app/plugins/registry";
import type { PermissionDefinition } from "@/api/generated/models";

/**
 * Framework applications of the permission tree in display order. Business
 * applications installed in the deployment follow, alphabetically by label.
 */
export const FRAMEWORK_APPLICATIONS = [
  "identity",
  "system",
  "ai",
  "applications",
  "orchestration",
  "agent",
  "automation",
  "memory",
] as const;

/** Separator between the object segments and the action of a capability label. */
const LABEL_SEPARATOR = " · ";

// The server merges these plural object segments into the module of their
// object (moduleAliases in foundation/system/identity/catalog.go).
const moduleAlias = (segment: string | undefined) => {
  switch (segment) {
    case "accounts":
      return "account";
    case "roles":
      return "role";
    case "departments":
      return "department";
    case "organizations":
      return "organization";
    default:
      return segment;
  }
};

/**
 * One translatable part of a label: its resource key and the raw id that is
 * shown when no resource defines the key. Keys are never rendered.
 */
export interface PermissionLabelPart {
  key: string;
  fallback: string;
}

export interface PermissionLabelParts {
  /** A plugin label for the whole capability code. */
  override?: PermissionLabelPart;
  /** Kernel meta permissions are translated by their own code. */
  meta?: PermissionLabelPart;
  module?: PermissionLabelPart;
  /** Object segments between the module and the action. */
  segments: PermissionLabelPart[];
  action?: PermissionLabelPart;
}

function text(t: TFunction, part: PermissionLabelPart | undefined) {
  return part ? t(part.key, { defaultValue: part.fallback }) : "";
}

export function permissionApplicationPart(
  application: string,
  applicationLabelKey: string,
): PermissionLabelPart {
  return {
    // An entry without a label key falls back to the framework key of its id.
    key:
      pluginLabel(frontendExtensions.permissionModules, application) ||
      applicationLabelKey ||
      `admin:permissions.apps.${application}`,
    fallback: application,
  };
}

export function permissionModulePart(
  application: string,
  module: string,
): PermissionLabelPart {
  return {
    key:
      permissionModuleLabelKey(
        frontendExtensions.permissionModules,
        application,
        module,
      ) ?? `admin:permissions.modules.${module}`,
    fallback: module,
  };
}

export function permissionApplicationLabel(
  application: string,
  applicationLabelKey: string,
  t: TFunction,
) {
  return text(t, permissionApplicationPart(application, applicationLabelKey));
}

export function permissionModuleLabel(
  application: string,
  module: string,
  t: TFunction,
) {
  return text(t, permissionModulePart(application, module));
}

/**
 * Resolves the translation keys of one permission point. Capability names
 * follow `<domain>.<object>[.<segment>…].<action>`: the domain is dropped, the
 * server already folded the object into the module, and what remains between
 * the module and the action names the sub-object (`memory.entity.data.archive`
 * = entity · data · archive).
 */
export function permissionLabelParts(
  definition: PermissionDefinition,
): PermissionLabelParts {
  const override = pluginLabel(
    frontendExtensions.permissionActions,
    definition.code,
  );
  if (override)
    return {
      override: { key: override, fallback: definition.code },
      segments: [],
    };
  // Kernel meta permissions keep their original code (`access:manage`).
  if (definition.code.includes(":"))
    return {
      meta: {
        key: `admin:permissions.meta.${definition.code.replace(":", "_")}`,
        fallback: definition.code,
      },
      segments: [],
    };
  const segments = definition.code.split(".");
  const rest = definition.code.startsWith("application.runtime.")
    ? segments.slice(2)
    : segments.slice(1);
  // A single-module domain (settings, dictionaries…) collapsed its domain
  // into one module, so every remaining segment still belongs to the label.
  const middle =
    moduleAlias(rest[0]) === definition.module
      ? rest.slice(1, -1)
      : rest.slice(0, -1);
  const action = definition.action || rest[rest.length - 1] || definition.code;
  return {
    module: permissionModulePart(definition.application, definition.module),
    segments: middle.map((segment) => ({
      key: `admin:permissions.segments.${segment}`,
      fallback: segment,
    })),
    action: {
      key: `admin:permissions.actions.${action}`,
      fallback: action,
    },
  };
}

/** Human label of one permission point, e.g. “实体 · 数据 · 归档”. */
export function permissionLabel(
  definition: PermissionDefinition,
  t: TFunction,
) {
  const parts = permissionLabelParts(definition);
  if (parts.override) return text(t, parts.override);
  if (parts.meta) return text(t, parts.meta);
  return [
    text(t, parts.module),
    ...parts.segments.map((part) => text(t, part)),
    text(t, parts.action),
  ]
    .filter(Boolean)
    .join(LABEL_SEPARATOR);
}

export interface PermissionModuleGroup {
  id: string;
  label: string;
  entries: PermissionDefinition[];
  /** Entries the subject currently holds a grant for. */
  selected: number;
}

export interface PermissionApplicationGroup {
  id: string;
  label: string;
  modules: PermissionModuleGroup[];
  total: number;
  selected: number;
}

/**
 * Groups the catalog into application → module → capability. Framework
 * applications come first; modules and capabilities are ordered by the label
 * people read, not by the server's code order.
 */
export function buildPermissionTree(
  catalog: readonly PermissionDefinition[],
  isSelected: (definition: PermissionDefinition) => boolean,
  t: TFunction,
  language: string,
  labelOf = (definition: PermissionDefinition) =>
    permissionLabel(definition, t),
): PermissionApplicationGroup[] {
  const collator = new Intl.Collator(language, {
    numeric: true,
    sensitivity: "base",
  });
  const byLabel = (
    a: { id: string; label: string },
    b: { id: string; label: string },
  ) =>
    collator.compare(a.label, b.label) ||
    (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);
  // The server orders capabilities by code; people read them by label.
  const byCode = (a: PermissionDefinition, b: PermissionDefinition) =>
    a.code < b.code ? -1 : a.code > b.code ? 1 : 0;
  const byCapabilityLabel = (
    a: PermissionDefinition,
    b: PermissionDefinition,
  ) => collator.compare(labelOf(a), labelOf(b)) || byCode(a, b);
  const applications = new Map<
    string,
    {
      id: string;
      label: string;
      modules: Map<string, PermissionModuleGroup>;
    }
  >();
  for (const definition of catalog) {
    let application = applications.get(definition.application);
    if (!application) {
      application = {
        id: definition.application,
        label: permissionApplicationLabel(
          definition.application,
          definition.applicationLabelKey,
          t,
        ),
        modules: new Map(),
      };
      applications.set(definition.application, application);
    }
    let module = application.modules.get(definition.module);
    if (!module) {
      module = {
        id: definition.module,
        label: permissionModuleLabel(
          definition.application,
          definition.module,
          t,
        ),
        entries: [],
        selected: 0,
      };
      application.modules.set(definition.module, module);
    }
    module.entries.push(definition);
    if (isSelected(definition)) module.selected += 1;
  }
  for (const application of applications.values())
    for (const module of application.modules.values())
      module.entries.sort(byCapabilityLabel);
  const frameworkRank = (id: string) => {
    const index = (FRAMEWORK_APPLICATIONS as readonly string[]).indexOf(id);
    return index < 0 ? FRAMEWORK_APPLICATIONS.length : index;
  };
  return [...applications.values()]
    .map((application) => {
      const modules = [...application.modules.values()].sort(byLabel);
      return {
        id: application.id,
        label: application.label,
        modules,
        total: modules.reduce((sum, module) => sum + module.entries.length, 0),
        selected: modules.reduce((sum, module) => sum + module.selected, 0),
      };
    })
    .sort((a, b) => frameworkRank(a.id) - frameworkRank(b.id) || byLabel(a, b));
}
