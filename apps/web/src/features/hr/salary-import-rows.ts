import { z } from "zod";

const fields = [
  "employeeNo",
  "day",
  "planCode",
  "version",
  "standard",
  "target",
  "reason",
] as const;
export const salaryHeader = fields.join("\t");
const code = z.string().min(1).max(255);
const amount = z.string().regex(/^\d{1,13}(\.\d{1,2})?$/);
const rowSchema = z.object({
  employeeNo: code,
  day: z.iso.date(),
  planCode: code,
  version: z
    .string()
    .regex(/^\d+$/)
    .transform(Number)
    .pipe(z.number().int().positive()),
  standard: amount,
  target: amount.optional(),
  reason: z.string().max(1000),
  fixed: z.array(z.object({ code, amount })),
});
export type SalaryRow = z.output<typeof rowSchema>;
export type SalaryPreview = {
  rows: SalaryRow[];
  issue?: { field: string; line: number };
};

// Excel quotes cells containing tabs, line breaks or literal quotation marks.
// Consume the complete cell before checking the number of columns.
function cells(text: string) {
  const lines: string[][] = [];
  let row: string[] = [];
  let value = "";
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c !== '"') value += c;
      else if (text[i + 1] === '"') {
        value += '"';
        i++;
      } else {
        quoted = false;
        if (i + 1 < text.length && text[i + 1] !== "\t" && text[i + 1] !== "\n")
          return;
      }
    } else if (c === '"' && value === "") quoted = true;
    else if (c === "\t" || c === "\n") {
      row.push(value.trim());
      value = "";
      if (c === "\n") {
        lines.push(row);
        row = [];
      }
    } else value += c;
  }
  if (quoted) return;
  if (row.length || value) lines.push([...row, value.trim()]);
  return lines;
}

export function readSalaryRows(text: string): SalaryPreview {
  const invalid = (field: string, line = 1) => ({
    rows: [],
    issue: { field, line },
  });
  const lines = cells(text.replace(/\r\n?/g, "\n"));
  if (!lines) return invalid("columns");
  const [header, ...records] = lines;
  if (!header || fields.some((field, index) => header[index] !== field))
    return invalid("header");
  const fixed = header
    .slice(fields.length)
    .map((key) => (key.startsWith("fixed.") ? key.slice(6).trim() : ""));
  if (
    fixed.some((key) => !code.safeParse(key).success) ||
    new Set(fixed).size !== fixed.length
  )
    return invalid("fixedHeader");
  if (!records.length) return invalid("empty");
  const rows: SalaryRow[] = [];
  const seen = new Set<string>();
  for (const [i, values] of records.entries()) {
    if (values.length !== header.length) return invalid("columns", i + 2);
    const [
      employeeNo,
      day,
      planCode,
      version,
      standard,
      target,
      reason,
      ...amounts
    ] = values;
    const result = rowSchema.safeParse({
      employeeNo,
      day,
      planCode,
      version,
      standard,
      ...(target ? { target } : {}),
      reason,
      fixed: amounts.flatMap((amount, j) =>
        amount ? [{ code: fixed[j], amount }] : [],
      ),
    });
    if (!result.success)
      return invalid(String(result.error.issues[0].path[0]), i + 2);
    const key = employeeNo.toLowerCase();
    if (seen.has(key)) return invalid("duplicate", i + 2);
    seen.add(key);
    rows.push(result.data);
  }
  return { rows };
}
