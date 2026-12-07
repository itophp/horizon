import { Button } from "@/components/ui/button";
import {
  Table,
  TableHeader,
  TableRow,
  TableHead,
  TableBody,
  TableCell,
} from "@/components/ui/table";
import { useId } from "react";
import { useTranslation } from "react-i18next";
import type {
  PermissionDefinition,
  PermissionGrant,
} from "@/api/generated/models";
import { Checkbox } from "@/components/ui/checkbox";
import {
  permissionLabel,
  type PermissionApplicationGroup,
  type PermissionModuleGroup,
} from "./permission-tree";

export type Effect = PermissionGrant["effect"] | "inherit";

export interface GrantChange {
  definition: PermissionDefinition;
  effect: Effect;
}

export interface PermissionEditor {
  /** Account overrides decide between inherit, allow and deny; roles only grant. */
  account: boolean;
  disabled: boolean;
  effectOf: (definition: PermissionDefinition) => Effect;
  setGrants: (changes: GrantChange[]) => void;
  labelOf?: (definition: PermissionDefinition) => string;
  canChange?: (changes: GrantChange[]) => boolean;
}

const EFFECTS: readonly Effect[] = ["inherit", "allow", "deny"];

// Kernel permissions with consequences worth a visible warning. Meta
// permissions carry no server description, so the table shows these hints.
const SENSITIVE_HINTS = new Map([
  ["access:manage", "admin:permissions.grantAdminHint"],
  ["temporary:approve", "admin:temporary.approvalHint"],
]);

export function PermissionTable({
  applications,
  editor,
  hintId,
  applicationSelection = false,
}: {
  applications: PermissionApplicationGroup[];
  editor: PermissionEditor;
  hintId?: string;
  applicationSelection?: boolean;
}) {
  const { t } = useTranslation();
  const tableId = useId();
  const grantColumnId = editor.account ? `${tableId}-grant` : undefined;

  return (
    <Table
      className="permission-hierarchy"
      aria-label={t("admin:permissions.matrix")}
      aria-describedby={hintId}
    >
      <TableHeader>
        <TableRow>
          <TableHead scope="col">
            {t("admin:permissions.application")}
          </TableHead>
          <TableHead scope="col">{t("admin:permissions.module")}</TableHead>
          <TableHead scope="col">{t("admin:permissions.capability")}</TableHead>
          {grantColumnId && (
            <TableHead
              scope="col"
              id={grantColumnId}
              className="permission-grant-cell"
            >
              {t("admin:permissions.authorization")}
            </TableHead>
          )}
        </TableRow>
      </TableHeader>
      {applications.map((application, applicationIndex) => (
        <TableBody key={application.id}>
          {application.modules.map((module, index) => (
            <ModuleRows
              key={module.id}
              application={application}
              applicationHeaderId={`${tableId}-application-${applicationIndex}`}
              firstModule={index === 0}
              applicationSelection={applicationSelection}
              module={module}
              editor={editor}
              grantColumnId={grantColumnId}
            />
          ))}
        </TableBody>
      ))}
    </Table>
  );
}

function SelectionCount({
  selected,
  total,
}: {
  selected: number;
  total: number;
}) {
  const { t } = useTranslation();
  return (
    <span
      className="permission-selection-count"
      data-selected={selected > 0 || undefined}
    >
      {t("admin:permissions.selectedCount", { selected, total })}
    </span>
  );
}

function GroupCheckbox({
  entries,
  label,
  selected,
  editor,
}: {
  entries: PermissionDefinition[];
  label: string;
  selected: number;
  editor: PermissionEditor;
}) {
  const { t } = useTranslation();
  const allAllowed = entries.every(
    (definition) => editor.effectOf(definition) === "allow",
  );
  const changes: GrantChange[] = entries.map((definition) => ({
    definition,
    effect: allAllowed ? "inherit" : "allow",
  }));
  return (
    <Checkbox
      checked={allAllowed}
      indeterminate={!allAllowed && selected > 0}
      disabled={editor.disabled || editor.canChange?.(changes) === false}
      aria-label={t(
        allAllowed
          ? "admin:permissions.clearSelection"
          : "admin:permissions.selectAll",
        { module: label },
      )}
      onCheckedChange={() => editor.setGrants(changes)}
    />
  );
}

function ModuleRows({
  application,
  applicationHeaderId,
  firstModule,
  applicationSelection,
  module,
  editor,
  grantColumnId,
}: {
  application: PermissionApplicationGroup;
  applicationHeaderId: string;
  firstModule: boolean;
  applicationSelection: boolean;
  module: PermissionModuleGroup;
  editor: PermissionEditor;
  grantColumnId?: string;
}) {
  const moduleId = useId();

  return module.entries.map((definition, index) => (
    <TableRow
      key={definition.code}
      className={index === 0 ? "permission-module-start" : undefined}
    >
      {index === 0 && firstModule && (
        <TableHead
          id={applicationHeaderId}
          scope="rowgroup"
          rowSpan={application.total}
          className="permission-application-cell"
        >
          <div className="permission-group-label">
            <span>{application.label}</span>
            {applicationSelection && (
              <GroupCheckbox
                entries={application.modules.flatMap((group) => group.entries)}
                label={application.label}
                selected={application.selected}
                editor={editor}
              />
            )}
            <SelectionCount
              selected={application.selected}
              total={application.total}
            />
          </div>
        </TableHead>
      )}
      {index === 0 && (
        <TableHead
          id={moduleId}
          scope="row"
          rowSpan={module.entries.length}
          className="permission-module-cell"
        >
          <div className="permission-group-label">
            <span>{module.label}</span>
            <GroupCheckbox
              entries={module.entries}
              label={module.label}
              selected={module.selected}
              editor={editor}
            />
            <SelectionCount
              selected={module.selected}
              total={module.entries.length}
            />
          </div>
        </TableHead>
      )}
      <CapabilityCells
        definition={definition}
        editor={editor}
        groupHeaders={`${applicationHeaderId} ${moduleId}`}
        grantColumnId={grantColumnId}
      />
    </TableRow>
  ));
}

function CapabilityCells({
  definition,
  editor,
  groupHeaders,
  grantColumnId,
}: {
  definition: PermissionDefinition;
  editor: PermissionEditor;
  groupHeaders: string;
  grantColumnId?: string;
}) {
  const { t } = useTranslation();
  const capabilityId = useId();
  const label = editor.labelOf?.(definition) ?? permissionLabel(definition, t);
  const effect = editor.effectOf(definition);
  const change = (next: Effect) =>
    editor.setGrants([{ definition, effect: next }]);
  const hint = SENSITIVE_HINTS.get(definition.code);

  return (
    <>
      <TableHead
        id={capabilityId}
        scope="row"
        headers={groupHeaders}
        className="permission-capability-cell"
      >
        <div className="permission-capability-entry">
          {!grantColumnId && (
            <Checkbox
              disabled={
                editor.disabled ||
                editor.canChange?.([
                  {
                    definition,
                    effect: effect === "allow" ? "inherit" : "allow",
                  },
                ]) === false
              }
              checked={effect === "allow"}
              aria-label={label}
              onCheckedChange={(checked) =>
                change(checked ? "allow" : "inherit")
              }
            />
          )}
          <div className="permission-capability-text">
            <span>{label}</span>
            {definition.description && (
              <span className="permission-capability-description">
                {definition.description}
              </span>
            )}
            {hint && (
              <span className="permission-capability-hint">{t(hint)}</span>
            )}
          </div>
        </div>
      </TableHead>
      {grantColumnId && (
        <TableCell
          headers={`${groupHeaders} ${capabilityId} ${grantColumnId}`}
          className="permission-grant-cell"
        >
          <div className="grant-switch" role="group" aria-label={label}>
            {EFFECTS.map((value) => (
              <Button
                variant="ghost"
                key={value}
                type="button"
                disabled={editor.disabled}
                className={effect === value ? `selected ${value}` : undefined}
                aria-pressed={effect === value}
                onClick={() => change(value)}
              >
                {value === "inherit"
                  ? t("admin:permissions.inherit")
                  : value === "allow"
                    ? t("admin:permissions.allow")
                    : t("admin:permissions.deny")}
              </Button>
            ))}
          </div>
        </TableCell>
      )}
    </>
  );
}
