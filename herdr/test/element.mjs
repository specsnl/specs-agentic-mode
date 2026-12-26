// A stand-in for gpui's elements: every method chains, and what the tests ask
// about is recorded.

export function element() {
  const node = { children: [], handlers: {}, calls: {} };
  const el = new Proxy(node, {
    get(_, name) {
      if (name === "node") return node;
      return (...args) => {
        if (name === "child") node.children.push(args[0]);
        else if (name === "children") node.children.push(...args[0]);
        else if (name === "when") return args[0] ? args[1](el) : el;
        else if (name.startsWith("on_")) node.handlers[name] = args.at(-1);
        else node.calls[name] = args;
        return el;
      };
    },
  });
  return el;
}

function walk(el, visit) {
  if (!el?.node) return visit(el);
  visit(el);
  for (const child of el.node.children) walk(child, visit);
}

export function text(el) {
  const parts = [];
  walk(el, (x) => { if (!x?.node && x !== "" && x != null) parts.push(String(x)); });
  return parts.join(" ");
}

export function byId(el, id) {
  let found = null;
  walk(el, (x) => { if (x?.node?.calls.id?.[0] === id) found ??= x; });
  return found;
}

export function tooltips(el) {
  const found = [];
  walk(el, (x) => { if (x?.node?.calls.tooltip) found.push(x.node.calls.tooltip[0]); });
  return found;
}
