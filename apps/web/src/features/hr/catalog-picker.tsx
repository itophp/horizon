import { useId, useState } from "react";
import { ListFilter, PencilLine } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { DirectoryReference } from "@/features/application-runtime/protocol/directory-reference";
import type { Actions } from "./runtime";

type Choice = { id: number; name: string };

export function CatalogPicker({
  api,
  kind,
  label,
  value,
  onChange,
  disabled,
}: {
  api: Actions;
  kind: "job" | "grade";
  label: string;
  value: Choice;
  onChange: (next: Choice) => void;
  disabled: boolean;
}) {
  const { t } = useTranslation("hr");
  const inputId = useId();
  const [manual, setManual] = useState<boolean>();
  const source = api.directory(kind);
  const allowed = !disabled && source.allowed;
  const text = !allowed || (!value.id && (manual ?? !!value.name));
  const toggle = t(text ? "catalogPicker.select" : "catalogPicker.manual", {
    field: t("fields." + kind),
  });
  return (
    <div className="grid min-w-0 content-start gap-1.5">
      {text ? (
        <label htmlFor={inputId} className="text-sm font-medium">
          {label}
        </label>
      ) : (
        <span className="text-sm font-medium">{label}</span>
      )}
      <div className="flex items-start gap-1">
        {text ? (
          <Input
            id={inputId}
            value={value.name}
            disabled={disabled}
            autoComplete="off"
            maxLength={255}
            onChange={(e) => onChange({ id: 0, name: e.target.value })}
          />
        ) : (
          <DirectoryReference
            label={label}
            disabled={false}
            id={value.id}
            source={source}
            onChange={(id, item) => onChange({ id, name: item?.label ?? "" })}
          />
        )}
        {allowed && (
          <Button
            type="button"
            size="icon"
            variant="outline"
            aria-label={toggle}
            title={toggle}
            onClick={() => {
              setManual(!text);
              if (!text && value.id) onChange({ ...value, id: 0 });
            }}
          >
            {text ? <ListFilter /> : <PencilLine />}
          </Button>
        )}
      </div>
      {!text && value.name && (
        <p className="text-xs break-words text-muted-foreground">
          {t(value.id ? "catalogPicker.snapshot" : "catalogPicker.retained", {
            name: value.name,
          })}
        </p>
      )}
    </div>
  );
}
