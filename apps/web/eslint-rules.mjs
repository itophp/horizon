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
