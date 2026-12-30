// Excel quotes cells with line breaks and doubles inner quotation marks.
export function parseRows(raw: string) {
  const text = raw.replace(/\r\n?/g, "\n");
  const rows: string[][] = [];
  let row: string[] = [],
    value = "",
    quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (c === '"' && quoted && text[i + 1] === '"') {
      value += '"';
      i++;
    } else if (c === '"' && (quoted || !value)) quoted = !quoted;
    else if (!quoted && (c === "\t" || c === "\n")) {
      row.push(value.trim());
      value = "";
      if (c === "\n") {
        rows.push(row);
        row = [];
      }
    } else value += c;
  }
  row.push(value.trim());
  rows.push(row);
  return rows.filter((r) => r.some(Boolean));
}
