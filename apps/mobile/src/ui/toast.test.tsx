import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, onTestFinished, vi } from "vitest";
import { Button } from "@/components/ui/button";
import { useMobileToast } from "./toast";

function Feedback({ hidden = false }: { hidden?: boolean }) {
  const { notify, dismiss, toast } = useMobileToast();
  return (
    <div hidden={hidden}>
      <Button type="button" onClick={() => notify("Choose a date")}>
        Submit
      </Button>
      <Button type="button" onClick={() => notify("Saved", "success")}>
        Save
      </Button>
      <Button type="button" onClick={dismiss}>
        Dismiss
      </Button>
      {toast}
    </div>
  );
}

it("replaces a warning without taking focus or showing it in another tab", async () => {
  const user = userEvent.setup();
  const { rerender } = render(<Feedback />);
  const submit = screen.getByRole("button", { name: "Submit" });
  await user.click(submit);
  expect(screen.getByRole("alert")).toHaveTextContent("Choose a date");
  expect(submit).toHaveFocus();
  await user.click(screen.getByRole("button", { name: "Save" }));
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.getByRole("status")).toHaveTextContent("Saved");
  rerender(<Feedback hidden />);
  expect(screen.queryByRole("status")).toBeNull();
  rerender(<Feedback />);
  await user.click(screen.getByRole("button", { name: "Dismiss" }));
  expect(screen.queryByText("Saved")).toBeNull();
});

it("restarts the timer when the same message is triggered twice", () => {
  vi.useFakeTimers();
  onTestFinished(() => {
    vi.useRealTimers();
  });
  render(<Feedback />);
  const submit = screen.getByRole("button", { name: "Submit" });
  fireEvent.click(submit);
  act(() => vi.advanceTimersByTime(2500));
  fireEvent.click(submit);
  act(() => vi.advanceTimersByTime(2000));
  expect(screen.getByRole("alert")).toHaveTextContent("Choose a date");
  act(() => vi.advanceTimersByTime(1600));
  expect(screen.queryByRole("alert")).toBeNull();
});
