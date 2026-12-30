// Resolve the symbol behind each call (including import aliases), not the
// spelling of a function. Only literal capability identifiers leave this process.
import { createRequire } from "node:module";
import { dirname, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const web = resolve(root, "apps/web");
const ts = createRequire(resolve(web, "package.json"))("typescript");
const adapters = new Map([
  ["invoke", null],
  ["invokeCapability", 3],
  ["runtimeSave", "1.0.0"],
  ["runtimeRead", 3],
  ["runtimeExecute", 1],
]);
const library = "lib/capabilities.ts";
const generated = "api/generated/baseline.ts";

export function analyze(directory, reviews, frontend = []) {
  const file = resolve(directory, "tsconfig.json");
  const config = ts.readConfigFile(file, ts.sys.readFile);
  if (config.error) throw new Error("Unable to read Web tsconfig");
  const parsed = ts.parseJsonConfigFileContent(
    config.config,
    ts.sys,
    directory,
  );
  if (parsed.errors.length) throw new Error("Invalid Web tsconfig");
  const src = resolve(directory, "src");
  const pathOf = (sf) => relative(src, sf.fileName).replaceAll("\\", "/");
  const program = ts.createProgram(parsed.fileNames, parsed.options);
  const checker = program.getTypeChecker();
  const calls = [];
  const seen = new Set();
  const exceptions = new Map();
  const roots = [];
  const imports = new Map();

  function unwrapped(node) {
    while (
      ts.isParenthesizedExpression(node) ||
      ts.isAsExpression(node) ||
      ts.isTypeAssertionExpression(node) ||
      ts.isNonNullExpression(node) ||
      ts.isSatisfiesExpression(node)
    )
      node = node.expression;
    return node;
  }
  function member(source, names, stack) {
    // A dynamic namespace access must still reach the SDK diagnostic.
    const property =
      names.length === 1 && names[0]
        ? checker.getPropertyOfType(checker.getTypeAtLocation(source), names[0])
        : undefined;
    return property ?? symbolOf(source, stack);
  }
  function symbolOf(expr, stack = new Set()) {
    expr = unwrapped(expr);
    let s = ts.isElementAccessExpression(expr)
      ? member(expr.expression, values(expr.argumentExpression), stack)
      : checker.getSymbolAtLocation(expr);
    if (!s || stack.has(s)) return;
    stack.add(s);
    if (s.flags & ts.SymbolFlags.Alias) s = checker.getAliasedSymbol(s);
    const d = s.valueDeclaration;
    if (d && ts.isVariableDeclaration(d) && d.initializer) {
      const value = unwrapped(d.initializer);
      if (
        ts.isIdentifier(value) ||
        ts.isPropertyAccessExpression(value) ||
        ts.isElementAccessExpression(value)
      )
        return symbolOf(value, stack);
    }
    if (d && ts.isBindingElement(d) && ts.isObjectBindingPattern(d.parent)) {
      const source = d.parent.parent.initializer;
      const key = d.propertyName ?? d.name;
      if (source) {
        const names = ts.isComputedPropertyName(key)
          ? values(key.expression)
          : [key.text];
        return member(source, names, stack);
      }
    }
    return s;
  }
  function values(node, stack = new Set()) {
    if (!node) return [];
    // A type assertion does not turn an unknown runtime value into a pin.
    node = unwrapped(node);
    if (ts.isStringLiteralLike(node)) return [node.text];
    if (ts.isTemplateExpression(node)) {
      let names = [node.head.text];
      for (const part of node.templateSpans) {
        const v = values(part.expression, stack);
        if (!v.length || names.length * v.length > 256) return [];
        names = names.flatMap((prefix) =>
          v.map((item) => prefix + item + part.literal.text),
        );
      }
      return names;
    }
    if (ts.isConditionalExpression(node)) {
      const yes = values(node.whenTrue, stack),
        no = values(node.whenFalse, stack);
      return yes.length && no.length ? [...new Set([...yes, ...no])] : [];
    }
    if (
      ts.isBinaryExpression(node) &&
      node.operatorToken.kind === ts.SyntaxKind.PlusToken
    ) {
      const left = values(node.left, stack),
        right = values(node.right, stack);
      if (left.length * right.length > 256) return [];
      return left.flatMap((l) => right.map((r) => l + r));
    }
    // In { version } the new object property can widen to string while the
    // original binding still has its exact literal type.
    const binding = ts.isShorthandPropertyAssignment(node.parent)
      ? checker.getShorthandAssignmentValueSymbol(node.parent)
      : undefined;
    const type = binding
      ? checker.getTypeOfSymbolAtLocation(binding, node)
      : checker.getTypeAtLocation(node);
    const choices = type.isUnion() ? type.types : [type];
    const literals = choices.every((v) => v.isStringLiteral())
      ? choices.map((v) => v.value)
      : [];
    // A const alias of an asserted value has the asserted type, even if its
    // initializer was arbitrary input. Follow the source of the value first.
    if (ts.isIdentifier(node)) {
      let symbol = binding ?? checker.getSymbolAtLocation(node);
      if (symbol && symbol.flags & ts.SymbolFlags.Alias)
        symbol = checker.getAliasedSymbol(symbol);
      const decl = symbol?.valueDeclaration;
      if (
        decl &&
        ts.isVariableDeclaration(decl) &&
        decl.initializer &&
        decl.parent.flags & ts.NodeFlags.Const
      ) {
        if (stack.has(symbol)) return [];
        const next = new Set(stack).add(symbol);
        const source = unwrapped(decl.initializer);
        if (
          ts.isBinaryExpression(source) &&
          source.operatorToken.kind === ts.SyntaxKind.AmpersandAmpersandToken
        ) {
          // After a truthiness guard, every non-empty string from a && b
          // must come from b. Check the source as well as the narrowed type.
          const right = values(source.right, next);
          return literals.every((v) => v && right.includes(v)) ? literals : [];
        }
        return values(source, next);
      }
    }
    return literals;
  }

  // The authoring check needs the plugins passed to the actual registry,
  // not every module that happens to export a FrontendPlugin object.
  function object(expr) {
    if (!expr) return;
    if (ts.isObjectLiteralExpression(expr)) return expr;
    const definition = symbolOf(expr)?.valueDeclaration?.initializer;
    return definition && ts.isObjectLiteralExpression(definition)
      ? definition
      : undefined;
  }
  function property(expr, key) {
    return object(expr)?.properties.find((p) => p.name?.text === key)
      ?.initializer;
  }
  function collectPlugins(node) {
    const list = node.arguments[0];
    if (!list || !ts.isArrayLiteralExpression(list)) return;
    for (const plugin of list.elements) {
      const ids = values(property(plugin, "id"));
      const locales = property(plugin, "translations");
      if (ids.length !== 1 || !locales) continue;
      const keys = (locale) =>
        (object(property(locales, locale))?.properties ?? [])
          .map((p) => p.name?.text)
          .filter(Boolean)
          .sort();
      const en = keys("en");
      const zh = keys("zh-CN");
      if (en.length && JSON.stringify(en) === JSON.stringify(zh))
        frontend.push({ id: ids[0], namespaces: en });
    }
  }

  function call(node, source) {
    const expr = unwrapped(node.expression);
    // Function methods change which arguments are supplied to the SDK.
    // Classify the SDK receiver, never the built-in helper's declaration.
    const methods = ["apply", "bind", "call"];
    const indirect =
      (ts.isPropertyAccessExpression(expr) &&
        methods.includes(expr.name.text)) ||
      (ts.isElementAccessExpression(expr) &&
        values(expr.argumentExpression).some((key) => methods.includes(key)));
    const sym = symbolOf(indirect ? expr.expression : expr);
    const declaration = sym?.valueDeclaration ?? sym?.declarations?.[0];
    if (!declaration) return;
    const from = pathOf(declaration.getSourceFile());
    const symbol = ts.isSourceFile(declaration) ? "dynamic" : sym.getName();
    const file = pathOf(source);
    if (
      from === "app/plugins/registry.ts" &&
      symbol === "registerFrontendPlugins" &&
      file === "app/plugins/builtins.tsx" &&
      ts.isVariableDeclaration(node.parent) &&
      node.parent.name.getText(source) === "frontendExtensions"
    )
      collectPlugins(node);
    const at = {
      file,
      line:
        source.getLineAndCharacterOfPosition(node.getStart(source)).line + 1,
      symbol,
    };
    // Hash the same source text on LF and CRLF checkouts. Preserve every
    // other character so edits to a reviewed call still fail the check.
    const invocationHash = () =>
      createHash("sha256")
        .update(node.getText(source).replaceAll("\r\n", "\n"))
        .digest("hex");
    const reviewed = (path) => {
      const hash = invocationHash();
      const key = [file, symbol, hash].join(":");
      const reason = reviews[key];
      if (typeof reason === "string" && reason && !seen.has(key)) seen.add(key);
      else return calls.push({ ...at, path, reason: "unresolved", key });
      calls.push({ ...at, path, reason });
    };
    if (
      (indirect || ts.isSourceFile(declaration)) &&
      [generated, library, "api/client/request.ts"].includes(from)
    )
      return reviewed("unresolved_sdk");
    if (from === generated && symbol !== "capabilityInvoke") {
      if (reviews["transport:" + symbol]) {
        seen.add("transport:" + symbol);
        calls.push({
          ...at,
          path: "transport",
          reason: reviews["transport:" + symbol],
        });
      } else calls.push({ ...at, path: "transport", reason: "unresolved" });
      return;
    }
    if (
      (from === "api/client/request.ts" &&
        ["request", "openResponse", "customInstance"].includes(symbol) &&
        file !== from) ||
      (symbol === "fetch" && declaration.getSourceFile().isDeclarationFile)
    )
      return reviewed("http");
    const direct = from === generated && symbol === "capabilityInvoke";
    if (!direct && !(from === library && adapters.has(symbol))) return;
    const args = node.arguments;
    const names = values(args[0]);
    let versions = [""];
    if (direct) {
      if (
        !args[1] ||
        !ts.isObjectLiteralExpression(args[1]) ||
        args[1].properties.some(
          (p) => ts.isSpreadAssignment(p) || ts.isComputedPropertyName(p.name),
        )
      )
        return reviewed("gateway");
      const fields = args[1].properties.filter(
        (v) => v.name?.text === "version",
      );
      if (fields.length > 1) return reviewed("gateway");
      const [version] = fields;
      if (version)
        versions = ts.isPropertyAssignment(version)
          ? values(version.initializer)
          : ts.isShorthandPropertyAssignment(version)
            ? values(version.name)
            : [];
    } else {
      const index = adapters.get(symbol);
      if (typeof index === "string") versions = [index];
      else if (index !== null && args[index]) versions = values(args[index]);
      else if (symbol === "runtimeRead") versions = ["1.0.0"];
      else if (symbol === "runtimeExecute") versions = [];
    }
    if (
      !names.length ||
      !versions.length ||
      names.some((v) => !/^[a-zA-Z0-9_.-]+$/.test(v)) ||
      versions.some((v) => v && !/^\d+\.\d+\.\d+$/.test(v))
    )
      return reviewed("gateway");
    for (const name of names)
      for (const version of versions) {
        const key = [
          file,
          symbol,
          name,
          invocationHash(),
        ].join(":");
        const wrapper =
          reviews[key] && ts.findAncestor(node, ts.isVariableDeclaration);
        if (wrapper && ts.isIdentifier(wrapper.name) && !seen.has(key)) {
          seen.add(key);
          const exception = {
            ...at,
            path: "unmounted",
            name,
            version: reviews[key].version,
            reason: reviews[key].reason,
          };
          calls.push(exception);
          exceptions.set(checker.getSymbolAtLocation(wrapper.name), {
            wrapper,
            exception,
          });
        } else
          calls.push({
            ...at,
            path: version ? "pinned" : "current",
            name,
            version,
          });
      }
  }
  for (const sf of program.getSourceFiles()) {
    const path = pathOf(sf);
    if (
      sf.isDeclarationFile ||
      path.startsWith("../") ||
      path.startsWith("api/generated/") ||
      /\.(spec|test)\.tsx?$/.test(path)
    )
      continue;
    if (program.getSyntacticDiagnostics(sf).length)
      throw new Error("Invalid syntax in " + path);
    if (/(^|\/)main\.tsx?$/.test(path)) roots.push(sf);
    const dependencies = [];
    imports.set(sf, dependencies);
    function visit(node) {
      const specifier =
        ts.isImportDeclaration(node) || ts.isExportDeclaration(node)
          ? node.moduleSpecifier
          : ts.isCallExpression(node) &&
              node.expression.kind === ts.SyntaxKind.ImportKeyword
            ? node.arguments[0]
            : undefined;
      if (specifier && ts.isStringLiteralLike(specifier)) {
        const target = checker
          .getSymbolAtLocation(specifier)
          ?.declarations?.[0]?.getSourceFile();
        if (target) dependencies.push(target);
      }
      if (ts.isCallExpression(node)) call(node, sf);
      ts.forEachChild(node, visit);
    }
    visit(sf);
  }
  // A historical SDK wrapper may remain in a shared module. Once a Vite
  // entry imports it (including through a lazy page), require normal review.
  const reachable = new Set(roots);
  for (const sf of reachable) {
    if (!imports.has(sf)) continue;
    for (const dependency of imports.get(sf)) reachable.add(dependency);
    function checkUse(node) {
      if (ts.isIdentifier(node) || ts.isStringLiteralLike(node)) {
        let symbol = checker.getSymbolAtLocation(node);
        if (symbol && symbol.flags & ts.SymbolFlags.Alias)
          symbol = checker.getAliasedSymbol(symbol);
        const item = symbol && exceptions.get(symbol);
        if (item && node !== item.wrapper.name)
          item.exception.reason = "unresolved";
      }
      ts.forEachChild(node, checkUse);
    }
    checkUse(sf);
  }
  for (const key of Object.keys(reviews))
    if (!seen.has(key))
      calls.push({
        file: key,
        symbol: "review",
        line: 0,
        path: "stale",
        reason: "unresolved",
      });
  return calls.sort(
    (a, b) => a.file.localeCompare(b.file, "en") || a.line - b.line,
  );
}
if (
  process.argv[1] &&
  resolve(process.argv[1]) === fileURLToPath(import.meta.url)
) {
  const reviews = JSON.parse(
    readFileSync(
      new URL("./capability-reviews.json", import.meta.url),
      "utf-8",
    ),
  );
  const frontend = [];
  const calls = analyze(web, reviews, frontend);
  process.stdout.write(JSON.stringify({ calls, frontend }));
}
