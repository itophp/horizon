import { useState } from "react";
import { useTranslation } from "react-i18next";
import { CalendarRange, Eye, Pencil, Plus, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Checkbox } from "@/components/ui/checkbox";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import { RuleRow, RuleDialog } from "./controls";
import { PeoplePicker, useMembers } from "./directory";
import {
  blankShift,
  type CheckinRule,
  type RuleSectionProps,
  type Shift,
  type WorkGroup,
} from "./model";
import { slotLabel, toGroup, validateSchedule } from "./time-model";
import { WorkDialog } from "./time-work";
import { ScheduleGrid } from "./schedule-grid";

type Cycle = CheckinRule["cycles"][number];
function CycleDraft({
  initial,
  shifts,
  onClose,
  onApply,
  readOnly,
}: {
  initial: Cycle;
  shifts: Shift[];
  onClose: () => void;
  onApply: (cycle: Cycle) => void;
  readOnly: boolean;
}) {
  const { t } = useTranslation("attendanceTime");
  const [name, setName] = useState(initial.name);
  const [items, setItems] = useState(initial.shifts);
  const [error, setError] = useState("");
  return (
    <RuleDialog
      open
      title={t("shift.cycle")}
      onClose={onClose}
      readOnly={readOnly}
      error={error}
      onSave={() => {
        if (!name.trim() || !items.length) {
          setError(t("error.cycle"));
          return;
        }
        onApply({ name: name.trim(), shifts: items });
      }}
    >
      <RuleRow label={t("shift.cycleName")} required>
        <Input
          aria-label={t("shift.cycleName")}
          value={name}
          disabled={readOnly}
          onChange={(e) => setName(e.target.value)}
        />
      </RuleRow>
      <RuleRow label={t("shift.order")} required>
        <div className="ct-stack">
          {items.map((item, i) => (
            <div key={i} className="cr-inline">
              {t("shift.day", { index: i + 1 })}
              <NativeSelect
                disabled={readOnly}
                aria-label={t("shift.day", { index: i + 1 })}
                value={item}
                onChange={(e) =>
                  setItems(
                    items.map((n, j) => (i === j ? Number(e.target.value) : n)),
                  )
                }
              >
                {shifts.map((entry) => (
                  <NativeSelectOption
                    key={entry.schedule_id}
                    value={entry.schedule_id}
                  >
                    {entry.schedule_name}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
              {!readOnly && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t("shift.removeDay", { index: i + 1 })}
                  onClick={() => setItems(items.filter((_, j) => i !== j))}
                >
                  <Trash2 />
                </Button>
              )}
            </div>
          ))}
          {!readOnly && (
            <Button
              type="button"
              variant="outline"
              className="cr-btn"
              onClick={() => setItems([...items, 0])}
            >
              <Plus />
              {t("shift.addDay")}
            </Button>
          )}
        </div>
      </RuleRow>
    </RuleDialog>
  );
}

const preferences = ["self_select", "auto_match", "allow_swap"] as const;
function ScheduleDialog({
  value,
  onChange,
  readOnly,
  onClose,
}: RuleSectionProps & { onClose: () => void }) {
  const { t } = useTranslation("attendanceTime");
  const [draft, setDraft] = useState(value);
  const [error, setError] = useState("");
  const [shift, setShift] = useState<Shift>();
  const [cycle, setCycle] = useState<number>();
  const { items, loading, error: loadIssue } = useMembers(value.range);
  const shifts = draft.schedulelist;
  const ids = new Set(items.map((item) => item.id));
  const outside =
    !loading &&
    !loadIssue &&
    draft.roster.some((row) => !ids.has(row.employeeId));
  function change(patch: Partial<CheckinRule>) {
    setDraft({ ...draft, ...patch });
    setError("");
  }
  function apply() {
    const issue = validateSchedule(draft, t);
    if (issue) {
      setError(issue);
      return;
    }
    const {
      schedulelist,
      schedule_managers,
      roster,
      cycles,
      allow_swap,
      auto_match,
      self_select,
    } = draft;
    onChange({
      schedulelist,
      schedule_managers,
      roster,
      cycles,
      allow_swap,
      auto_match,
      self_select,
    });
    onClose();
  }
  function applyShift(group: WorkGroup, name: string) {
    if (!shift || !name || [...name].length > 40) return t("error.shiftName");
    const id = shift.schedule_id;
    if (shifts.some((s) => s.schedule_id !== id && s.schedule_name === name))
      return t("error.shiftDuplicate");
    const { checkintime, workdays, biweekly, ...settings } = group;
    void workdays;
    void biweekly;
    const next = {
      ...settings,
      schedule_id: id,
      schedule_name: name,
      time_section: checkintime,
    };
    change({
      schedulelist: shifts.some((s) => s.schedule_id === id)
        ? shifts.map((s) => (s.schedule_id === id ? next : s))
        : [...shifts, next],
    });
    setShift(undefined);
    return "";
  }
  function remove(id: number) {
    if (
      draft.roster.some((row) => row.schedule_id === id) ||
      draft.cycles.some((c) => c.shifts.includes(id))
    ) {
      setError(t("error.referenced"));
      return;
    }
    change({ schedulelist: shifts.filter((s) => s.schedule_id !== id) });
  }
  return (
    <RuleDialog
      open
      width={1320}
      title={t("shift.configure")}
      readOnly={readOnly}
      onSave={apply}
      onClose={onClose}
      error={error || loadIssue || (outside ? t("error.outside") : "")}
      disabled={loading || !!loadIssue || outside}
    >
      <RuleRow label={t("shift.method")}>{t("shift.manual")}</RuleRow>
      <RuleRow label={t("shift.list")} required>
        <div className="ct-stack">
          {shifts.map((entry) => (
            <div className="cr-inline" key={entry.schedule_id}>
              <strong>{entry.schedule_name}</strong>
              {entry.time_section
                .map((s) => slotLabel(s, t))
                .join(t("separator"))}
              {entry.schedule_id !== 0 && (
                <>
                  <Button
                    type="button"
                    variant="link"
                    className="cr-link"
                    onClick={() => setShift(entry)}
                  >
                    {readOnly ? <Eye /> : <Pencil />}
                    {t(readOnly ? "view" : "edit")}
                  </Button>
                  {!readOnly && (
                    <Button
                      type="button"
                      size="icon-sm"
                      variant="ghost"
                      aria-label={t("shift.remove", {
                        name: entry.schedule_name,
                      })}
                      onClick={() => remove(entry.schedule_id)}
                    >
                      <Trash2 />
                    </Button>
                  )}
                </>
              )}
            </div>
          ))}
          {!readOnly && shifts.length < 50 && (
            <Button
              type="button"
              className="cr-link"
              variant="link"
              onClick={() => {
                const next = blankShift(
                  Math.max(...shifts.map((s) => s.schedule_id)) + 1,
                  "",
                );
                next.time_section[0].earliest_work_sec =
                  next.time_section[0].work_sec - 14400;
                setShift(next);
              }}
            >
              <Plus />
              {t("shift.add")}
            </Button>
          )}
        </div>
      </RuleRow>
      <RuleRow label={t("shift.cycle")}>
        {draft.cycles.map((c, i) => (
          <div key={i} className="cr-inline">
            {c.name}
            {c.shifts
              .map(
                (id) => shifts.find((s) => s.schedule_id === id)?.schedule_name,
              )
              .join(t("separator"))}
            <Button
              type="button"
              className="cr-link"
              variant="link"
              onClick={() => setCycle(i)}
            >
              {t(readOnly ? "view" : "edit")}
            </Button>
            {!readOnly && (
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={t("shift.removeCycle", { name: c.name })}
                onClick={() =>
                  change({ cycles: draft.cycles.filter((_, j) => j !== i) })
                }
              >
                <Trash2 />
              </Button>
            )}
          </div>
        ))}
        {!readOnly && (
          <Button
            type="button"
            variant="link"
            className="cr-link"
            onClick={() => setCycle(draft.cycles.length)}
          >
            <Plus />
            {t("add")}
          </Button>
        )}
      </RuleRow>
      <RuleRow label={t("shift.manage")} hint={t("shift.invite")}>
        <PeoplePicker
          title={t("shift.manage")}
          readOnly={readOnly}
          ids={draft.schedule_managers}
          onChange={(schedule_managers) => change({ schedule_managers })}
        />
      </RuleRow>
      <RuleRow label={t("shift.more")}>
        <div className="ct-stack">
          {preferences.map((k) => (
            <label key={k} className="ct-check">
              <Checkbox
                disabled={readOnly}
                checked={draft[k]}
                onCheckedChange={(v) => change({ [k]: v })}
              />
              {t("shift." + k)}
            </label>
          ))}
        </div>
      </RuleRow>
      {loading
        ? t("loading")
        : !loadIssue && (
            <ScheduleGrid
              value={draft}
              members={items}
              readOnly={readOnly}
              onChange={(roster) => change({ roster })}
            />
          )}
      {shift && (
        <WorkDialog
          initial={toGroup(shift)}
          name={shift.schedule_name}
          readOnly={readOnly}
          onClose={() => setShift(undefined)}
          onApply={applyShift}
        />
      )}
      {cycle !== undefined && (
        <CycleDraft
          shifts={shifts}
          initial={draft.cycles[cycle] ?? { name: "", shifts: [0] }}
          readOnly={readOnly}
          onClose={() => setCycle(undefined)}
          onApply={(item) => {
            const cycles = [...draft.cycles];
            cycles[cycle] = item;
            change({ cycles });
            setCycle(undefined);
          }}
        />
      )}
    </RuleDialog>
  );
}

export function Schedule(props: RuleSectionProps) {
  const { value, readOnly } = props;
  const { t } = useTranslation("attendanceTime");
  const [open, setOpen] = useState(false);
  return (
    <RuleRow label={t("shift.settings")} required>
      <div className="ct-stack">
        <Button
          type="button"
          variant="outline"
          className="cr-btn"
          onClick={() => setOpen(true)}
        >
          <CalendarRange />
          {t(readOnly ? "shift.view" : "shift.configure")}
        </Button>
        <div className="cr-summary ct-summary">
          <span>{t("shift.method")}</span>
          <span>{t("shift.manual")}</span>
          <span>{t("shift.list")}</span>
          <span>
            {value.schedulelist
              .filter((s) => s.schedule_id !== 0)
              .map((s) =>
                t("shift.label", {
                  name: s.schedule_name,
                  hours: s.time_section
                    .map((slot) => slotLabel(slot, t))
                    .join(t("separator")),
                }),
              )
              .join(t("separator"))}
          </span>
          <span>{t("shift.more")}</span>
          <span>
            {preferences
              .filter((k) => value[k])
              .map((k) => t("shift." + k))
              .join(t("separator")) || t("none")}
          </span>
        </div>
      </div>
      {open && <ScheduleDialog {...props} onClose={() => setOpen(false)} />}
    </RuleRow>
  );
}
