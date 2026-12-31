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

it("separates proposed tools from receipts and shows recorded failures even for partial exchanges", async () => {
  await changeLanguage("zh-CN", false);
  const trace = {
    request: [],
    response: [
      {
        role: "assistant",
        toolCalls: [{ name: "lookup", arguments: "proposed input" }],
      },
    ],
    partial: false,
  };
  const available = { ...row, traceStatus: "available" } as const;
  const view = render(sheet({ ...available, trace }));
  expect(await screen.findByText("模型请求使用工具 lookup")).toBeVisible();
  expect(screen.getByText("本次请求未采集能力调用记录。")).toBeVisible();
  expect(screen.queryByText("本次请求未调用能力。")).toBeNull();
  view.rerender(
    sheet({ ...available, trace: { ...trace, capabilityCalls: [] } }),
  );
  expect(screen.getByText("本次请求未调用能力。")).toBeVisible();
  view.rerender(
    sheet({
      ...available,
      trace: { ...trace, partial: true, capabilityCalls: [] },
    }),
  );
  expect(
    screen.getByText("记录不完整，无法确认是否调用了能力。"),
  ).toBeVisible();
  expect(screen.queryByText("本次请求未调用能力。")).toBeNull();
  view.rerender(
    sheet({
      ...available,
      trace: {
        ...trace,
        partial: true,
        capabilityCalls: [
          {
            capability: "item.read",
            version: "1.0.0",
            status: "failed",
            durationMs: 0,
            input: '{"name":"<img src=x>"}',
            output: "",
            errorCode: "forbidden",
            invocationId: "receipt-1",
            toolCallId: "proposal-1",
          },
          {
            capability: "item.list",
            version: "2",
            status: "succeeded",
            durationMs: 25,
            input: '{"omitted":"input_too_large"}',
            output: '{"omitted":"result_too_large"}',
          },
        ],
      },
    }),
  );
  expect(screen.getByText("item.read@1.0.0")).toBeVisible();
  expect(screen.getByText("item.list@2")).toBeVisible();
  expect(screen.getByText("输入参数超过记录上限，未保存内容。")).toBeVisible();
  expect(screen.getByText("返回结果超过记录上限，未保存内容。")).toBeVisible();
  expect(screen.getByText("错误码 forbidden")).toBeVisible();
  expect(screen.getByText("0 毫秒")).toBeVisible();
  expect(screen.getByText("失败")).toBeVisible();
  expect(screen.getByText("receipt-1")).toBeVisible();
  expect(screen.getByText("proposal-1")).toBeVisible();
  expect(screen.getByText('{"name":"<img src=x>"}')).toBeVisible();
  expect(screen.queryByRole("img")).toBeNull();
  expect(screen.getByText("暂无可显示的内容。")).toBeVisible();
  expect(screen.queryByText("proposed input")).toBeNull();
});
