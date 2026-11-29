import { screen } from "@testing-library/react";
import type { UserEvent } from "@testing-library/user-event";

export async function chooseOption(
  user: Pick<UserEvent, "click">,
  trigger: HTMLElement,
  name: string | RegExp,
) {
  await user.click(trigger);
  await user.click(await screen.findByRole("option", { name }));
}
