import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { I18nextProvider } from "react-i18next";
import { MemoryRouter } from "react-router";
import { expect, it, vi } from "vitest";
import type { AiUsageGetOutput } from "@/api/generated/capability-ai-config";
import { changeLanguage, i18n } from "@/i18n";
import { RequestSheet } from "./request-sheet";

const row: AiUsageGetOutput = {
  id: "87fe34e7-dd75-40cd-8354-9dc24c9a69a7",
  agent: "agent",
  version: "1",
  startedAt: "2026-01-01T12:00:00Z",
  runRef: "ai:42",
  model: "test-model",
  provider: "test",
  origin: "workbench",
  status: "incomplete",
  usageStatus: "unknown",
  modelConfiguration: "",
  invocationId: "",
  scene: "",
};

function sheet(data: AiUsageGetOutput, refetch = vi.fn()) {
  return (
    <MemoryRouter>
      <I18nextProvider i18n={i18n}>
        <RequestSheet
          selected={data.id}
          onSelect={vi.fn()}
          sequence={[]}
          detail={{
            data,
            isSuccess: true,
            isError: false,
            isLoading: false,
            refetch,
          }}
        >
          {data.model}
        </RequestSheet>
      </I18nextProvider>
    </MemoryRouter>
  );
}

it.each([
  [undefined, "Your current identity can only view usage and request details."],
  ["disabled", "Model message recording is off."],
  ["expired", "The 30-day retention period for these messages has ended."],
  ["missing", "No message record is available for this request."],
] as const)(
  "keeps metadata visible when the record status is %s",
  async (traceStatus, description) => {
    await changeLanguage("en", false);
    render(sheet({ ...row, traceStatus }));
    expect(await screen.findByText(description)).toBeVisible();
    expect(screen.getByText(row.model)).toBeVisible();
    expect(screen.queryByText("AI reply")).toBeNull();
  },
);

it("can retry a record read and distinguishes an empty reply from an unreadable file", async () => {
  await changeLanguage("zh-CN", false);
  const user = userEvent.setup();
  const retry = vi.fn();
  const view = render(sheet({ ...row, traceStatus: "error" }, retry));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "无法读取这次请求的收发记录",
  );
  await user.click(screen.getByRole("button", { name: "重试" }));
  expect(retry).toHaveBeenCalledOnce();
  const content = "项目".repeat(2000);
  view.rerender(
    sheet({
      ...row,
      traceStatus: "available",
      trace: {
        request: [{ role: "user", content }],
        response: [],
        partial: true,
      },
    }),
  );
  expect(screen.getByText(content)).toBeVisible();
  expect(screen.getByText("未记录 AI 回复。")).toBeVisible();
  expect(screen.queryByRole("alert")).toBeNull();
});
