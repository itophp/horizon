import { useTranslation } from "react-i18next";
import { Plus, Trash2 } from "lucide-react";
import { FormField } from "@/components/shared/form-field";
import { Input } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Textarea } from "@/components/ui/textarea";
import { DirectoryReference } from "@/features/application-runtime/protocol/directory-reference";
import {
  type Dossier,
  type Group,
  type Profile,
  type Row,
  rowsOf,
  textOf,
} from "./contract";
import type { Actions } from "./runtime";
import { CatalogPicker } from "./catalog-picker";

const dateKeys = new Set([
  "birthDate",
  "idExpiry",
  "plannedDate",
  "issued",
  "expires",
]);
const multiline = new Set([
  "note",
  "materialNotes",
  "responsibility",
  "description",
]);
const lockedKeys = new Set(["mobile", "name", "employeeNo"]);
const inputKind: Record<string, string> = {
  mobile: "tel",
  phone: "tel",
  email: "email",
};
type Props = {
  group: Group;
  profile: Profile;
  record?: Dossier;
  disabled: boolean;
  api?: Actions;
  update: (next: Profile) => void;
};

export function RegistrationGroup({
  group,
  profile,
  record,
  disabled,
  api,
  update,
}: Props) {
  const { t } = useTranslation("hr");
  const rows = rowsOf(profile[group.key]);
  const confirmed = record?.stage === "confirmed";
  function set(key: string, value: Row[string], index?: number) {
    if (index === undefined) {
      const next = { ...profile };
      if (value === "" || value === 0) delete next[key];
      else next[key] = value;
      update(next);
    } else {
      update({
        ...profile,
        [group.key]: rows.map((row, i) =>
          i === index ? { ...row, [key]: value } : row,
        ),
      });
    }
  }
  function field(key: string, index?: number) {
    const value = index === undefined ? profile[key] : rows[index]?.[key];
    const locked =
      disabled ||
      (confirmed &&
        (group.key === "appointment" ||
          (!group.multiple && lockedKeys.has(key))));
    let label = t("fields." + key);
    if (group.key === "appointment" && key === "note")
      label = t("approvalNote");
    if (group.key === "appointment" && key === "employer")
      label = t("legalEmployer");
    if (record && !group.multiple && !confirmed) {
      if (record.registration.approvalFields.includes(key))
        label = t("forApproval", { label });
      else if (record.registration.arrivalFields.includes(key))
        label = t("forArrival", { label });
    }
    if (
      api &&
      group.key === "appointment" &&
      (key === "job" || key === "grade")
    ) {
      const idKey = key + "Id";
      return (
        <CatalogPicker
          key={key}
          api={api}
          kind={key}
          label={label}
          disabled={locked}
          value={{ id: Number(profile[idKey] ?? 0), name: textOf(value) }}
          onChange={({ id, name }) => {
            const next = { ...profile };
            if (id) next[idKey] = id;
            else delete next[idKey];
            if (name) next[key] = name;
            else delete next[key];
            update(next);
          }}
        />
      );
    }
    if (key === "departmentId" || key === "supervisorId") {
      const item =
        key === "departmentId" ? record?.department : record?.supervisor;
      return (
        <div key={key} className="grid content-start gap-1.5">
          <span className="text-sm font-medium">{label}</span>
          {locked || !api?.can("options", "hr.directory.options") ? (
            <p className="text-sm">{item || t("emptyField")}</p>
          ) : (
            <DirectoryReference
              label={label}
              id={Number(value ?? 0)}
              source={api.directory(
                key === "departmentId" ? "departments" : "accounts",
              )}
              disabled={false}
              onChange={(v) => set(key, v)}
            />
          )}
        </div>
      );
    }
    if (key === "highest" || key === "identityChecked")
      return (
        <label
          key={key}
          className="flex items-center gap-2 self-end py-2 text-sm"
        >
          <Checkbox
            disabled={locked}
            checked={value === true}
            onCheckedChange={(v) => set(key, v, index)}
          />
          {label}
        </label>
      );
    if (multiline.has(key))
      return (
        <div key={key} className="col-span-full">
          <FormField label={label}>
            <Textarea
              rows={3}
              maxLength={3000}
              disabled={locked}
              value={textOf(value)}
              onChange={(e) => set(key, e.target.value, index)}
            />
          </FormField>
        </div>
      );
    return (
      <FormField key={key} label={label}>
        <Input
          autoComplete="off"
          type={
            dateKeys.has(key) &&
            (!value || /^\d{4}-\d{2}-\d{2}$/.test(textOf(value)))
              ? "date"
              : (inputKind[key] ?? "text")
          }
          maxLength={255}
          disabled={locked}
          value={textOf(value)}
          placeholder={
            key === "start" || key === "end"
              ? t(key === "start" ? "startHint" : "endHint")
              : undefined
          }
          onChange={(e) => set(key, e.target.value, index)}
        />
      </FormField>
    );
  }
  const grid = "grid gap-4 sm:grid-cols-2 xl:grid-cols-3";
  const label = t("groups." + group.key);
  return (
    <section className="grid min-w-0 gap-3">
      <div className="flex items-center justify-between gap-3">
        <h3 className="font-medium">{label}</h3>
        {group.multiple && !disabled && (
          <Button
            variant="outline"
            size="sm"
            type="button"
            onClick={() => update({ ...profile, [group.key]: [...rows, {}] })}
          >
            <Plus />
            {t("addRow", { label })}
          </Button>
        )}
      </div>
      {group.key === "appointment" && (
        <p className="text-sm text-muted-foreground">{t("assignmentHelp")}</p>
      )}
      {group.key === "arrival" && (
        <p className="text-sm text-muted-foreground">{t("employeeNoHelp")}</p>
      )}
      {!group.multiple ? (
        <div className={grid}>{group.fields.map((k) => field(k))}</div>
      ) : rows.length === 0 ? (
        <p className="rounded-lg border border-dashed p-4 text-sm text-muted-foreground">
          {t("noRows", { label })}
        </p>
      ) : (
        rows.map((_, i) => (
          <div key={i} className="grid gap-4 rounded-xl border p-4">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-sm font-medium">
                {t("row", { label, index: i + 1 })}
              </h4>
              {!disabled && (
                <Button
                  variant="ghost"
                  size="sm"
                  type="button"
                  onClick={() =>
                    update({
                      ...profile,
                      [group.key]: rows.filter((_, n) => i !== n),
                    })
                  }
                >
                  <Trash2 />
                  {t("removeRow")}
                </Button>
              )}
            </div>
            <div className={grid}>{group.fields.map((k) => field(k, i))}</div>
          </div>
        ))
      )}
    </section>
  );
}
