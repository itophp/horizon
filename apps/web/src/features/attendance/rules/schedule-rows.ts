import type { RosterEntry, Shift } from "./model";
import { calendarDays, shiftMonth } from "./time-dates";

export type Member = { id: number; name: string };
export type ImportIssue = {
  key: string;
  line: number;
  column?: number;
  date?: string;
};
export type ImportResult = { issue: ImportIssue } | { entries: RosterEntry[] };

export function cellKey(item: Pick<RosterEntry, "employeeId" | "date">) {
  return item.employeeId + "/" + item.date;
}
export function mergeRoster(
  current: RosterEntry[],
  changes: RosterEntry[],
  remove?: string,
) {
  const all = new Map(current.map((item) => [cellKey(item), item]));
  if (remove) all.delete(remove);
  for (const entry of changes) all.set(cellKey(entry), entry);
  return Array.from(all.values());
}
export function previousEntries(
  current: RosterEntry[],
  month: string,
  members: Member[],
) {
  const previous = shiftMonth(month, -1);
  const days = calendarDays(month);
  const scope = new Set(members.map((item) => item.id));
  return current.flatMap((entry) => {
    if (!scope.has(entry.employeeId) || entry.date.slice(0, 7) !== previous)
      return [];
    const date = days[Number(entry.date.slice(8)) - 1];
    return date ? [{ ...entry, date }] : [];
  });
}

// Match the precise, authorised directory label (including employee number).
// Quote formulas as text; do not expose local database ids in spreadsheets.
function spreadsheetText(value: string) {
  return /^\s*[=+\-@']/u.test(value) ? "'" + value : value;
}
function csvLine(row: string[]) {
  return row
    .map((value) => '"' + spreadsheetText(value).replaceAll('"', '""') + '"')
    .join(",");
}

export function rosterCSV(
  month: string,
  members: Member[],
  shifts: Shift[],
  roster: RosterEntry[],
) {
  const dates = calendarDays(month);
  const names = new Map(
    shifts.map((item) => [item.schedule_id, item.schedule_name]),
  );
  const cells = new Map(
    roster.map((item) => [cellKey(item), names.get(item.schedule_id)]),
  );
  const rows = members.map(({ id, name }) =>
    csvLine([
      name,
      ...dates.map(
        (date) => cells.get(cellKey({ employeeId: id, date })) ?? "",
      ),
    ]),
  );
  return "\ufeff" + [csvLine(["member", ...dates]), ...rows].join("\r\n");
}

function parseCSV(input: string) {
  const rows: string[][] = [];
  let row: string[] = [],
    current = "",
    quoted = false;
  const source = input.replace(/^\uFEFF/, "").replace(/\r\n?/g, "\n");
  for (let i = 0; i < source.length; i++) {
    const ch = source[i];
    if (quoted) {
      if (ch !== '"') current += ch;
      else if (source[i + 1] === '"') {
        current += '"';
        i++;
      } else {
        quoted = false;
        if (i + 1 < source.length && ![",", "\n"].includes(source[i + 1]))
          return;
      }
    } else if (ch === '"') {
      if (current) return;
      quoted = true;
    } else if (ch === "," || ch === "\n") {
      row.push(current);
      current = "";
      if (ch === "\n") {
        rows.push(row);
        row = [];
      }
    } else current += ch;
  }
  if (quoted) return;
  if (row.length || current) rows.push([...row, current]);
  return rows;
}

export function importRoster(
  input: string,
  month: string,
  members: Member[],
  shifts: Shift[],
): ImportResult {
  const fail = (key: string, line = 1, column = 1, date = "") => ({
    issue: { key, line, column, date },
  });
  const rows = parseCSV(input);
  if (!rows?.length) return fail("csv");
  const [header, ...lines] = rows;
  const dates = calendarDays(month);
  if (
    header[0] !== "member" ||
    header.length !== dates.length + 1 ||
    dates.some((date, index) => header[index + 1] !== date)
  )
    return fail("header");
  const directory = new Map<string, number>();
  for (const person of members) {
    const label = spreadsheetText(person.name);
    directory.set(label, directory.has(label) ? -1 : person.id);
  }
  const choices = new Map(
    shifts.map((item) => [
      spreadsheetText(item.schedule_name),
      item.schedule_id,
    ]),
  );
  const seen = new Set<number>();
  const entries: RosterEntry[] = [];
  for (const [index, row] of lines.entries()) {
    if (row.length !== header.length) return fail("columns", index + 2);
    const employeeId = directory.get(row[0]);
    if (!employeeId || employeeId === -1) return fail("employee", index + 2);
    if (seen.has(employeeId)) return fail("duplicate", index + 2);
    seen.add(employeeId);
    for (const [i, date] of dates.entries()) {
      if (!row[i + 1]) continue;
      const schedule_id = choices.get(row[i + 1]);
      if (schedule_id === undefined)
        return fail("shift", index + 2, i + 2, date);
      entries.push({ employeeId, date, schedule_id });
    }
  }
  return entries.length ? { entries } : fail("empty");
}
