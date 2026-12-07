const visibleAttributes = new Set([
  "placeholder",
  "title",
  "alt",
  "aria-label",
  "label",
]);
const literalText = (node) =>
  node?.type === "Literal" &&
  typeof node.value === "string" &&
  node.value.trim().length > 0;

function unwrapIssue(node) {
  while (
    [
      "TSAsExpression",
      "TSSatisfiesExpression",
      "TSNonNullExpression",
      "TSTypeAssertion",
    ].includes(node?.type)
  )
    node = node.expression;
  return node;
}

function emptyReason(value) {
  const node = unwrapIssue(value);
  if (!node || (node.type === "Identifier" && node.name === "undefined"))
    return true;
  if (node.type === "Literal")
    return typeof node.value !== "string" || !node.value.trim();
  return (
    node.type === "TemplateLiteral" &&
    !node.expressions.length &&
    !node.quasis[0].value.cooked?.trim()
  );
}

function missingIssue(value, previouslyMissing = true) {
  const issue = unwrapIssue(value);
  if (
    !issue ||
    issue.type === "Literal" ||
    issue.type === "ArrayExpression" ||
    emptyReason(issue)
  )
    return previouslyMissing;
  if (issue.type !== "ObjectExpression") return false;
  // Later properties win. A spread or computed key may carry a forwarded reason.
  let missing = previouslyMissing;
  for (const property of issue.properties) {
    if (property.type === "SpreadElement")
      missing = missingIssue(property.argument, missing);
    else if (property.computed && property.key.type !== "Literal")
      missing = missing && emptyReason(property.value);
    else if ((property.key.name ?? property.key.value) === "reason")
      missing = emptyReason(property.value);
  }
  return missing;
}

export const validationCause = {
  meta: {
    type: "problem",
    schema: [],
    messages: {
      missing:
        "Keep the specific validation reason when constructing a user-facing error.",
    },
  },
  create(context) {
    return {
      NewExpression(node) {
        const [code, , issue] = node.arguments;
        if (code?.type !== "Literal" || code.value !== "invalid") return;
        if (
          node.callee.name === "Error" ||
          (node.callee.name === "ApiError" && missingIssue(issue))
        )
          context.report({ node, messageId: "missing" });
      },
    };
  },
};
export const i18nText = {
  meta: {
    type: "problem",
    schema: [],
    messages: {
      resource:
        "Move user-visible copy into an i18next resource and read it with t().",
    },
  },
  create(context) {
    return {
      JSXText(node) {
        if (node.value.trim()) context.report({ node, messageId: "resource" });
      },
      JSXAttribute(node) {
        if (!visibleAttributes.has(node.name.name)) return;
        if (
          literalText(node.value) ||
          (node.value?.type === "JSXExpressionContainer" &&
            literalText(node.value.expression))
        ) {
          context.report({ node, messageId: "resource" });
        }
      },
      JSXExpressionContainer(node) {
        if (node.parent.type !== "JSXAttribute" && literalText(node.expression))
          context.report({ node, messageId: "resource" });
      },
    };
  },
};
export const sdkOnly = [
  "error",
  {
    selector: "CallExpression[callee.name='fetch']",
    message: "Use the generated API SDK and the shared client.",
  },
  {
    selector:
      "CallExpression[callee.type='MemberExpression'][callee.property.name='fetch']",
    message: "Use the generated API SDK and the shared client.",
  },
];

const shadcnElements = new Set([
  "button",
  "input",
  "select",
  "textarea",
  "dialog",
  "details",
  "summary",
  "progress",
  "meter",
  "hr",
  "table",
  "thead",
  "tbody",
  "tfoot",
  "tr",
  "th",
  "td",
]);

export const shadcnControls = {
  meta: {
    type: "problem",
    schema: [],
    messages: {
      primitive: "Use the project's shadcn/ui component for <{{tag}}>.",
    },
  },
  create(context) {
    return {
      JSXOpeningElement(node) {
        if (node.name.type !== "JSXIdentifier") return;
        const tag = node.name.name;
        if (!shadcnElements.has(tag)) return;
        if (tag === "input") {
          const type = node.attributes.find(
            (item) => item.type === "JSXAttribute" && item.name.name === "type",
          )?.value;
          const value =
            type?.type === "JSXExpressionContainer" ? type.expression : type;
          if (
            value?.type === "Literal" &&
            ["file", "hidden"].includes(value.value)
          )
            return;
        }
        context.report({ node, messageId: "primitive", data: { tag } });
      },
    };
  },
};
