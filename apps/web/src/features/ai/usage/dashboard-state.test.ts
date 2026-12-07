import { expect, it } from "vitest";
import { displayedDateRange, readableParameter } from "./dashboard-state";

it("accepts calendar dates and zoned timestamps from report links", () => {
  for (const value of ["2024-02-29", "2026-01-03T00:00:00.123456789+08:00"]) {
    expect(readableParameter(value)).toBe(value);
  }
  for (const value of [
    "12/01/2026",
    "2026-02-30",
    "2026-02-30T01:00:00Z",
    "2026-01-02T12:00:00",
    "2026-01-02T24:00:00Z",
  ]) {
    expect(readableParameter(value)).toBeUndefined();
  }
});

it("displays the last included day in the report time zone", () => {
  const from = "2026-01-01T16:00:00Z";
  expect(
    displayedDateRange(from, "2026-01-03T16:00:00Z", "Asia/Shanghai"),
  ).toEqual({
    start: "2026-01-02",
    end: "2026-01-03",
  });
  expect(
    displayedDateRange(from, "2026-01-03T16:00:00.000001Z", "Asia/Shanghai")
      .end,
  ).toBe("2026-01-04");
});
