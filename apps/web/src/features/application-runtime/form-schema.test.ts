import { expect, it } from "vitest";
import { runtimeFieldV2Schema } from "@/api/generated/runtime";
import { formSchema } from "./form-schema";
import { changeLanguage } from "@/i18n";

const emptyExpression = {
  kind: "",
  path: "",
  literal: "",
  items: [],
  fields: [],
};

it("keeps money exact and identifies malformed nested values and row limits", async () => {
  await changeLanguage("zh-CN", false);
  const base = runtimeFieldV2Schema.parse({
    name: "title",
    labelKey: "projects:tasks.title",
    type: "string",
    component: "string",
    componentVersion: "2.0",
    required: true,
    readOnly: false,
    sensitive: false,
    derived: false,
    hidden: false,
    visibleWhen: emptyExpression,
    disabledWhen: emptyExpression,
    compute: emptyExpression,
    minLength: 0,
    maxLength: 0,
    enum: [],
    valueLabelPrefix: "",
    default: emptyExpression,
    reference: "",
    linkPage: "",
    width: 0,
    fixed: false,
  });
  const money = runtimeFieldV2Schema.parse({
    ...base,
    name: "amount",
    type: "money",
    component: "money",
  });
  expect(
    formSchema([money], {}).parse({ amount: "900719254740993.01" }).amount,
  ).toBe("900719254740993.01");
  expect(
    formSchema([money], {}).safeParse({ amount: Number("900719254740993.01") })
      .success,
  ).toBe(false);
  const table = runtimeFieldV2Schema.parse({
    ...base,
    name: "rows",
    type: "array",
    component: "subtable",
    maxItems: 2,
    children: [{ ...money, name: "amount" }],
  });
  const nested = formSchema([table], {}).safeParse({
    rows: [{ amount: false }],
  });
  expect(nested.error?.issues[0]).toMatchObject({
    path: ["rows"],
    params: {
      issue: { field: "rows[0].amount", reason: "type", constraint: "string" },
    },
    message: "字段 rows[0].amount 需要 string 类型的值。",
  });
  const excess = formSchema([table], {}).safeParse({
    rows: [{ amount: "1" }, { amount: "2" }, { amount: "3" }],
  });
  expect(excess.error?.issues[0]).toMatchObject({
    params: { issue: { field: "rows", reason: "maxItems", constraint: "2" } },
  });
});
