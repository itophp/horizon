import { ChoiceSelect } from "@/components/shared/choice-select";
import { Info } from "lucide-react";
import { useId, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import type { TFunction } from "i18next";
import type {
  PermissionDefinition,
  PermissionGrant,
  PermissionGrantScope,
} from "@/api/generated/models";
import { buildPermissionTree, permissionLabel } from "./permission-tree";
import { PermissionQuickSelection } from "./permission-quick-selection";
import {
  PermissionTable,
  type GrantChange,
  type PermissionEditor,
} from "./permission-table";

export { permissionLabel };

function scopeOptions(t: TFunction) {
  return [
    { value: "ALL", label: t("admin:permissions.all") },
    { value: "OWN", label: t("admin:permissions.own") },
  ];
}

export function PermissionMatrix({
  grants,
  onChange,
  catalog = [],
  account = false,
  disabled = false,
  request = false,
}: {
  grants: PermissionGrant[];
  onChange: (value: PermissionGrant[]) => void;
  catalog?: PermissionDefinition[];
  account?: boolean;
  disabled?: boolean;
  request?: boolean;
}) {
  const { t, i18n } = useTranslation();
  const hintId = useId();
  const definitions = useMemo(
    () =>
      request
        ? catalog.filter((definition) => definition.temporaryEligible)
        : catalog,
    [catalog, request],
  );
  const grantsByCode = useMemo(
    () => new Map(grants.map((grant) => [grant.permission, grant])),
    [grants],
  );
  const effectOf = (definition: PermissionDefinition) =>
    grantsByCode.get(definition.code)?.effect ?? "inherit";
  const applications = useMemo(() => {
    // Account overrides count every explicit decision; roles only ever grant.
    const isSelected = (definition: PermissionDefinition) => {
      const effect = grantsByCode.get(definition.code)?.effect ?? "inherit";
      return account ? effect !== "inherit" : effect === "allow";
    };
    return buildPermissionTree(
      definitions,
      isSelected,
      t,
      i18n.resolvedLanguage ?? i18n.language,
    );
  }, [
    definitions,
    grantsByCode,
    account,
    t,
    i18n.resolvedLanguage,
    i18n.language,
  ]);
  const selected = applications.reduce(
    (sum, application) => sum + application.selected,
    0,
  );
  const [scope, setScope] = useState<PermissionGrantScope>(
    grants.find(
      (g) => catalog.find((d) => d.code === g.permission)?.scopeConfigurable,
    )?.scope ?? "OWN",
  );
  function changeScope(next: PermissionGrantScope) {
    setScope(next);
    onChange(
      grants.map((g) =>
        catalog.find((d) => d.code === g.permission)?.scopeConfigurable
          ? { ...g, scope: next }
          : g,
      ),
    );
  }
  function setGrants(changes: GrantChange[]) {
    const touched = new Set(changes.map((change) => change.definition.code));
    const next = grants.filter((g) => !touched.has(g.permission));
    for (const { definition, effect } of changes) {
      if (effect === "inherit") continue;
      const existing = grantsByCode.get(definition.code);
      const grantScope = existing?.effect === effect ? existing.scope : scope;
      next.push({
        permission: definition.code,
        effect,
        // The server fixes the scope of everything that is not configurable.
        scope: definition.scopeConfigurable ? grantScope : "ALL",
      });
    }
    onChange(next);
  }
  const editor: PermissionEditor = { account, disabled, effectOf, setGrants };
  return (
    <div className="permission-editor">
      <div className="scope-editor">
        <div>
          <span className="field-label">
            {t("admin:permissions.dataScope")}
          </span>
          <p>{t("admin:permissions.scopeHint")}</p>
        </div>
        <ChoiceSelect
          aria-label={t("admin:permissions.dataScope")}
          value={scope}
          disabled={disabled}
          onChange={(nextValue) =>
            changeScope(nextValue as PermissionGrantScope)
          }
          options={scopeOptions(t)}
        />
      </div>
      <div className="permission-matrix">
        <div className="permission-matrix-toolbar">
          <p className="permission-matrix-hint" id={hintId}>
            {t(
              request
                ? "admin:permissions.requestHint"
                : account
                  ? "admin:permissions.overrideTableHint"
                  : "admin:permissions.tableHint",
            )}
          </p>
          {!disabled && applications.length > 0 && (
            <PermissionQuickSelection
              definitions={definitions}
              editor={editor}
            />
          )}
        </div>
        {applications.length === 0 ? (
          <p className="permission-matrix-status">
            {t("admin:permissions.catalogEmpty")}
          </p>
        ) : (
          <>
            {selected === 0 && (
              <p className="permission-matrix-status">
                {t("admin:permissions.noSelection")}
              </p>
            )}
            <PermissionTable
              applications={applications}
              editor={editor}
              hintId={hintId}
              applicationSelection
            />
          </>
        )}
      </div>
      {account && (
        <div className="permission-legend">
          <Info size={15} />
          {t("admin:permissions.legend")}
        </div>
      )}
    </div>
  );
}
