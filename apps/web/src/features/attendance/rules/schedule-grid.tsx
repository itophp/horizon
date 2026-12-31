import { useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  Check,
  ChevronLeft,
  ChevronRight,
  Copy,
  Download,
  Upload,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  NativeSelect,
  NativeSelectOption,
} from "@/components/ui/native-select";
import {
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
} from "@/components/ui/table";
import { downloadContent } from "@/features/governance/shared";
import { RuleDialog } from "./controls";
import type { CheckinRule, RosterEntry } from "./model";
import { calendarDays, localDate, shiftMonth } from "./time-dates";
import {
  cellKey,
  importRoster,
  mergeRoster,
  previousEntries,
  rosterCSV,
  type Member,
  type ImportIssue,
} from "./schedule-rows";

type Props = {
  value: CheckinRule;
  members: Member[];
  readOnly: boolean;
  onChange: (rows: RosterEntry[]) => void;
};

export function ScheduleGrid({ value, members, readOnly, onChange }: Props) {
  const { t } = useTranslation("attendanceTime");
  const [month, setMonth] = useState(() =>
    localDate(value.timezone).slice(0, 7),
  );
  const [search, setSearch] = useState("");
  const [page, setPage] = useState(1);
  const [size, setSize] = useState(10);
  const [busy, setBusy] = useState(false);
  const [issue, setIssue] = useState<ImportIssue>();
  const [preview, setPreview] = useState<RosterEntry[]>();
  const file = useRef<HTMLInputElement>(null);
  const dates = calendarDays(month);
  const filtered = members.filter((person) =>
    person.name.toLowerCase().includes(search.trim().toLowerCase()),
  );
  const last = Math.max(1, Math.ceil(filtered.length / size));
  const active = Math.min(page, last);
  const visible = filtered.slice((active - 1) * size, active * size);
  const assignments = new Map(
    value.roster.map((row) => [cellKey(row), row.schedule_id]),
  );
  const totals = new Map<string, number>();
  for (const item of value.roster) {
    if (item.date.slice(0, 7) !== month) continue;
    const key = item.date + "/" + item.schedule_id;
    totals.set(key, (totals.get(key) ?? 0) + 1);
  }
  function choose(next: string) {
    if (!/^\d{4}-(0[1-9]|1[012])$/.test(next)) return;
    setMonth(next);
    setIssue(undefined);
  }
  async function read(source: File) {
    setIssue(undefined);
    setBusy(true);
    try {
      const result = importRoster(
        await source.text(),
        month,
        members,
        value.schedulelist,
      );
      if ("issue" in result) setIssue(result.issue);
      else setPreview(result.entries);
    } catch {
      setIssue({ key: "read", line: 1 });
    } finally {
      setBusy(false);
    }
  }
  const headers = (
    <TableHeader>
      <TableRow>
        <TableHead>{t("roster.member")}</TableHead>
        {dates.map((date, i) => (
          <TableHead key={date}>
            {i + 1}
            <div className="text-muted-foreground">
              {t("week.short" + new Date(date).getUTCDay())}
            </div>
          </TableHead>
        ))}
      </TableRow>
    </TableHeader>
  );
  return (
    <>
      <div className="cr-inline ct-grid-head">
        <Button
          type="button"
          variant="outline"
          size="icon-sm"
          disabled={busy}
          aria-label={t("roster.prevMonth")}
          onClick={() => choose(shiftMonth(month, -1))}
        >
          <ChevronLeft />
        </Button>
        <Input
          type="month"
          className="w-auto"
          aria-label={t("roster.month")}
          disabled={busy}
          value={month}
          onChange={(e) => choose(e.target.value)}
        />
        <Button
          type="button"
          variant="outline"
          size="icon-sm"
          disabled={busy}
          aria-label={t("roster.nextMonth")}
          onClick={() => choose(shiftMonth(month, 1))}
        >
          <ChevronRight />
        </Button>
        <Input
          type="search"
          className="w-44"
          aria-label={t("roster.search")}
          placeholder={t("roster.search")}
          value={search}
          onChange={(e) => {
            setSearch(e.target.value);
            setPage(1);
          }}
        />
        {!readOnly && (
          <>
            <Button
              className="cr-btn"
              type="button"
              variant="outline"
              disabled={!members.length || busy}
              onClick={() =>
                downloadContent(
                  "schedule-" + month + ".csv",
                  rosterCSV(month, members, value.schedulelist, value.roster),
                  "text/csv;charset=utf-8",
                )
              }
            >
              <Download />
              {t("roster.export")}
            </Button>
            <Button
              className="cr-btn"
              type="button"
              variant="outline"
              disabled={!members.length || busy}
              onClick={() => file.current?.click()}
            >
              <Upload />
              {t("roster.import")}
            </Button>
            <input
              hidden
              ref={file}
              type="file"
              accept=".csv,text/csv"
              aria-label={t("roster.import")}
              onChange={(e) => {
                const source = e.target.files?.[0];
                e.target.value = "";
                if (source) void read(source);
              }}
            />
            <Button
              type="button"
              className="cr-btn"
              variant="outline"
              disabled={!members.length || busy}
              onClick={() => {
                const entries = previousEntries(value.roster, month, members);
                if (entries.length) {
                  setIssue(undefined);
                  setPreview(entries);
                } else setIssue({ key: "previous", line: 1 });
              }}
            >
              <Copy />
              {t("roster.copy")}
            </Button>
          </>
        )}
      </div>
      {!readOnly && (
        <div className="text-muted-foreground text-xs">
          {t("roster.csvHint")}
        </div>
      )}
      {issue && (
        <div role="alert" className="text-destructive">
          {t("issue." + issue.key, { ...issue })}
        </div>
      )}
      <Table className="ct-grid">
        {headers}
        <TableBody>
          {visible.map((person) => (
            <TableRow key={person.id}>
              <TableCell>{person.name}</TableCell>
              {dates.map((date) => {
                const key = cellKey({ date, employeeId: person.id });
                const id = assignments.get(key);
                return (
                  <TableCell key={key}>
                    <NativeSelect
                      size="sm"
                      aria-label={t("roster.cell", { name: person.name, date })}
                      disabled={readOnly || busy}
                      value={id ?? ""}
                      onChange={(e) => {
                        const next = e.target.value;
                        onChange(
                          mergeRoster(
                            value.roster,
                            next === ""
                              ? []
                              : [
                                  {
                                    employeeId: person.id,
                                    date,
                                    schedule_id: Number(next),
                                  },
                                ],
                            key,
                          ),
                        );
                      }}
                    >
                      <NativeSelectOption value="">
                        {t("roster.unassigned")}
                      </NativeSelectOption>
                      {value.schedulelist.map((shift) => (
                        <NativeSelectOption
                          key={shift.schedule_id}
                          value={shift.schedule_id}
                        >
                          {shift.schedule_name}
                        </NativeSelectOption>
                      ))}
                    </NativeSelect>
                  </TableCell>
                );
              })}
            </TableRow>
          ))}
          {!visible.length && (
            <TableRow>
              <TableCell colSpan={dates.length + 1}>
                {members.length ? t("roster.none") : t("roster.addMembers")}
              </TableCell>
            </TableRow>
          )}
          {value.schedulelist.map((shift) => (
            <TableRow key={shift.schedule_id} className="ct-count">
              <TableCell>
                {t("roster.total", { shift: shift.schedule_name })}
              </TableCell>
              {dates.map((date) => (
                <TableCell key={date}>
                  {totals.get(date + "/" + shift.schedule_id) ?? 0}
                </TableCell>
              ))}
            </TableRow>
          ))}
        </TableBody>
      </Table>
      <div className="cr-inline justify-end">
        <NativeSelect
          aria-label={t("roster.perPage")}
          value={size}
          onChange={(e) => {
            setSize(Number(e.target.value));
            setPage(1);
          }}
        >
          {[10, 20, 50].map((n) => (
            <NativeSelectOption key={n} value={n}>
              {t("roster.pageSize", { size: n })}
            </NativeSelectOption>
          ))}
        </NativeSelect>
        <Button
          type="button"
          variant="outline"
          size="icon-sm"
          disabled={active <= 1}
          aria-label={t("roster.prevPage")}
          onClick={() => setPage(active - 1)}
        >
          <ChevronLeft />
        </Button>
        {t("roster.page", { page: active, last })}
        <Button
          type="button"
          variant="outline"
          size="icon-sm"
          disabled={active >= last}
          aria-label={t("roster.nextPage")}
          onClick={() => setPage(active + 1)}
        >
          <ChevronRight />
        </Button>
      </div>
      {preview && (
        <RuleDialog
          open
          title={t("roster.confirm")}
          onClose={() => setPreview(undefined)}
          onSave={() => {
            onChange(mergeRoster(value.roster, preview));
            setPreview(undefined);
          }}
          width={540}
        >
          <div className="cr-inline">
            <Check />
            {t("roster.apply", {
              month,
              amount: preview.length,
              overwrites: preview.filter(
                (row) =>
                  assignments.has(cellKey(row)) &&
                  assignments.get(cellKey(row)) !== row.schedule_id,
              ).length,
            })}
          </div>
        </RuleDialog>
      )}
    </>
  );
}
