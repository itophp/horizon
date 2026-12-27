import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { changeLanguage, i18n } from "@/i18n";
import type { RuntimeProps } from "./runtime";
import { SalaryImport } from "./salary-import";
import { readSalaryRows, salaryHeader } from "./salary-import-rows";

const auth = vi.hoisted(() => ({
  permissions: [] as string[],
  tenantId: "demo",
}));
vi.mock("@/features/identity/auth", () => ({
  useSession: () => ({ ...auth, account: { id: 7 } }),
}));
vi.mock("@/features/governance/runtime", () => ({
  useConfiguration: () => ({
    value: (_: string, fallback: unknown) => fallback,
  }),
}));
const emit = vi.fn<RuntimeProps["emit"]>();
const header = salaryHeader + "\tfixed.MEAL";
const row = '001\t2026-04-01\tOPS\t2\t22.50\t\t"Line 1\nLine 2"\t0';
const events = ["payerOptions", "import", "reload"];
function mount() {
  const client = new QueryClient();
  const tree = () => (
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={client}>
          <SalaryImport
            emit={emit}
            events={events}
            props={{}}
            readOnly={false}
          />
        </QueryClientProvider>
      </I18nextProvider>
    </MemoryRouter>
  );
  const result = render(tree());
  return { user: userEvent.setup(), update: () => result.rerender(tree()) };
}
beforeEach(async () => {
  await changeLanguage("zh-CN", false);
  auth.tenantId = "demo";
  auth.permissions = ["hr.salary.import", "hr.salary.get", "hr.payer.options"];
  emit.mockReset().mockImplementation((name, _, options) => {
    if (name === "payerOptions")
      options?.onResult?.({ items: [{ id: 4, label: "总部", code: "HQ" }] });
    if (name === "import") options?.onResult?.({ count: 1 });
  });
});

it("previews Excel rows locally and submits the exact amount strings after validation", async () => {
  const { user } = mount();
  await user.click(screen.getByRole("button", { name: "批量创建薪档" }));
  const dialog = within(await screen.findByRole("dialog"));
  await user.click(dialog.getByRole("combobox", { name: "发薪主体" }));
  await user.click(await screen.findByRole("option", { name: "总部 · HQ" }));
  const input = dialog.getByLabelText("粘贴含表头的数据");
  const submit = dialog.getByRole("button", { name: "提交复核" });
  fireEvent.change(input, { target: { value: [header, row, row].join("\n") } });
  expect(await dialog.findByText(/本批已出现同一工号/)).toBeVisible();
  await user.click(submit);
  expect(emit.mock.calls.some(([name]) => name === "import")).toBe(false);
  fireEvent.change(input, { target: { value: [header, row].join("\n") } });
  expect(await dialog.findByText("MEAL · 0")).toBeVisible();
  expect(dialog.getByText("22.50")).toBeVisible();
  await user.click(submit);
  await waitFor(() => expect(emit).toHaveBeenCalledWith("reload"));
  expect(emit.mock.calls.find(([name]) => name === "import")?.[1]).toEqual({
    payerId: 4,
    requestId: expect.any(String),
    rows: [
      {
        employeeNo: "001",
        day: "2026-04-01",
        planCode: "OPS",
        version: 2,
        standard: "22.50",
        reason: "Line 1\nLine 2",
        fixed: [{ code: "MEAL", amount: "0" }],
      },
    ],
  });
  expect(screen.getByText(/已提交 1 份薪档/)).toBeVisible();
  expect(screen.queryByText("22.50")).toBeNull();
});

it("clears private input on scope changes and requires both import and amount access", async () => {
  const { user, update } = mount();
  await user.click(screen.getByRole("button", { name: "批量创建薪档" }));
  fireEvent.change(await screen.findByLabelText("粘贴含表头的数据"), {
    target: { value: [header, row].join("\n") },
  });
  auth.tenantId = "other";
  update();
  expect(screen.queryByRole("dialog")).toBeNull();
  auth.permissions = ["hr.salary.import", "hr.payer.options"];
  update();
  expect(screen.queryByRole("button", { name: "批量创建薪档" })).toBeNull();
});

it("rejects malformed dates, ambiguous item codes and non-decimal or rounded amounts", () => {
  const valid = [header, row].join("\r\n") + "\r\n";
  for (const text of [
    valid.replace("04-01", "02-30"),
    valid.replace("fixed.MEAL", "fixed.MEAL\tfixed.MEAL"),
    valid.replace("22.50", "1e3"),
    valid.replace("22.50", "10.755"),
    valid.replace("22.50", "-1"),
    valid.replace("OPS\t2", "OPS\t0"),
  ]) {
    expect(readSalaryRows(text).rows).toEqual([]);
  }
  expect(readSalaryRows(valid).rows).toHaveLength(1);
});
