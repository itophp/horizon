import type { ApplicationRuntimeTableColumnsReadOutput } from "@/api/generated/capability-table-columns";

type Column =
  ApplicationRuntimeTableColumnsReadOutput["global"]["columns"][number];
type Step = NonNullable<Column["program"]>[number];
type Scalar = string | number | boolean | null;
type Operand = () => Scalar;

function scalar(value: unknown): Scalar {
  if (value == null) return null;
  if (typeof value === "string" || typeof value === "boolean") return value;
  if (typeof value === "number" && Number.isFinite(value)) return value;
  throw new Error("invalid_formula_value");
}

function numeric(value: Scalar): number {
  if (typeof value !== "number") throw new Error("invalid_formula_value");
  return value;
}

function evaluate(op: string, args: Operand[]): Scalar {
  if (op === "IF") return args[0]() === true ? args[1]() : args[2]();
  if (op === "COALESCE") {
    for (const arg of args) {
      const value = arg();
      if (value !== null) return value;
    }
    return null;
  }
  if (op === "&&") return args[0]() === true && args[1]() === true;
  if (op === "||") return args[0]() === true || args[1]() === true;
  if (op === "CONCAT") return args.map((arg) => arg() ?? "").join("");
  const left = args[0]();
  if (op === "!") return left === null ? null : !left;
  if (op === "negate") return left === null ? null : -numeric(left);
  const right = args[1]();
  if (op === "==") return left === right;
  if (op === "!=") return left !== right;
  if (left === null || right === null) return null;
  const a = numeric(left);
  const b = numeric(right);
  switch (op) {
    case "+":
      return scalar(a + b);
    case "-":
      return scalar(a - b);
    case "*":
      return scalar(a * b);
    case "/":
      return scalar(a / b);
    case "<":
      return a < b;
    case "<=":
      return a <= b;
    case ">":
      return a > b;
    case ">=":
      return a >= b;
    case "ROUND": {
      if (!Number.isInteger(b) || Math.abs(b) > 12)
        throw new Error("invalid_formula_precision");
      const scale = 10 ** b;
      const magnitude = Math.abs(a) * scale;
      return scalar(
        (Math.sign(a) * Math.round(magnitude + Number.EPSILON * magnitude)) /
          scale,
      );
    }
    default:
      throw new Error("invalid_formula_operator");
  }
}

export function tableColumnFormula(
  program: Step[],
  row: Record<string, unknown>,
): Scalar {
  const stack: Operand[] = [];
  for (const step of program) {
    if (step.op === "literal" || step.op === "field") {
      const value: unknown = JSON.parse(step.value ?? "null");
      stack.push(() => {
        if (step.op === "literal") return scalar(value);
        return typeof value === "string" && Object.hasOwn(row, value)
          ? scalar(row[value])
          : null;
      });
    } else {
      if (!step.arity || step.arity > stack.length)
        throw new Error("invalid_formula_program");
      const args = stack.splice(stack.length - step.arity, step.arity);
      stack.push(() => evaluate(step.op, args));
    }
  }
  if (stack.length !== 1) throw new Error("invalid_formula_program");
  return stack[0]();
}
