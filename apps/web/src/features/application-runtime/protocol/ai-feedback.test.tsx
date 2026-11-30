import { renderHook, act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { I18nextProvider } from "react-i18next";
import { changeLanguage, i18n } from "@/i18n";
import { useAIFormAdoption } from "./ai-feedback";
import { AIResultFeedback } from "./ai-result-feedback";

const api = vi.hoisted(() => ({ invoke: vi.fn() }));
vi.mock("@/lib/capabilities", () => ({ invokeCapability: api.invoke }));

beforeEach(async () => {
  api.invoke.mockReset().mockResolvedValue({ status: "succeeded" });
  await changeLanguage("en");
});

it("records only an acknowledged submission and distinguishes retention, edits and removal", () => {
  const { result } = renderHook(useAIFormAdoption);
  act(() => {
    result.current.add("generated-draft", [
      {
        suggestion: { field: "description", value: "Draft" },
        previous: "",
        applied: "Draft",
      },
      {
        suggestion: { field: "priority", value: "High" },
        previous: "Low",
        applied: "High",
      },
      {
        suggestion: { field: "date", value: "Tomorrow" },
        previous: "",
        applied: "Tomorrow",
      },
    ]);
    result.current.saved(undefined, {});
  });
  expect(api.invoke).not.toHaveBeenCalled();
  act(() =>
    result.current.saved("saved-task", {
      description: "Draft",
      priority: "Medium",
      date: "",
    }),
  );
  expect(api.invoke).toHaveBeenCalledWith(
    "application.runtime.ai.feedback.record",
    {
      invocationId: "generated-draft",
      submissionId: "saved-task",
      signal: "submitted",
      fields: [
        { field: "description", outcome: "unchanged" },
        { field: "priority", outcome: "edited" },
        { field: "date", outcome: "removed" },
      ],
    },
    expect.any(String),
    "1.0.0",
  );
  act(() => result.current.saved("saved-task", {}));
  expect(api.invoke).toHaveBeenCalledTimes(1);
});

it("allows optional feedback on a single result", async () => {
  const user = userEvent.setup();
  render(
    <I18nextProvider i18n={i18n}>
      <AIResultFeedback invocationId="analysis-result" />
    </I18nextProvider>,
  );
  expect(api.invoke).not.toHaveBeenCalled();
  await user.click(screen.getByRole("button", { name: "Report an issue" }));
  expect(api.invoke).toHaveBeenCalledWith(
    "application.runtime.ai.feedback.record",
    { invocationId: "analysis-result", signal: "rating", rating: "issue" },
    expect.any(String),
    "1.0.0",
  );
  expect(await screen.findByLabelText("Reason (optional)")).toBeInTheDocument();
});
