import sys, json
sys.path.insert(0, sys.argv[1])
from incentru_cp.engine import resolve
from incentru_cp.engine.valueref import parse_ref
from incentru_cp.engine.errors import ResolutionError
out_dir = sys.argv[2]

INPUTS = {"n": 3, "f": 2.0, "g": 0.1, "big": 1e16, "tiny": 1.5e-7, "b": True, "z": None,
          "s": "it's", "q": "say \"hi\"", "l": ["a", 1, True, None, 1.0], "m": {"a": 1, "b": [True, None]},
          "neg": -2.5, "e": []}

def lit(v): return {"ref": "literal", "value": v}
def inp(n): return {"ref": "input", "name": n}
def concat(*parts): return {"ref": "concat", "parts": list(parts)}
def tmpl(t): return {"ref": "template", "template": t}
def expr(e): return {"ref": "expr", "expr": e}

cases = []
for name in INPUTS:
    cases.append((f"concat of input {name}", concat(lit("<"), inp(name), lit(">"))))
for name in ["n", "f", "g", "big", "tiny", "b", "z", "s", "q", "l", "m", "neg", "e"]:
    cases.append((f"template of input {name}", tmpl("<{{ input." + name + " }}>")))
for e in ["input.n == 3", "input.f * 2.0", "input.n + 1", "input.n * 1.5", "input.n == 3.0",
          "input.f == 2", "size(input.l)", "input.s + \"x\"", "[1, 2.0]", "{\"a\": 1}",
          "7 / 2", "7.0 / 2.0", "1 / 0", "input.missing", "has(input.n)", "has(input.missing)",
          "input.s.startsWith(\"it\")", "int(input.f)", "string(input.n)", "double(input.n)",
          "input.l[0]", "input.l[9]", "input.m.b", "input.z == null", "input.n > 2 && input.b",
          "input.l.filter(x, x == 1)", "input.l.map(x, string(x))", "input.e.size() == 0",
          "\"a\" in input.m", "input.s.contains(\"'\")", "input.s.matches(\"^it\")",
          "input.big", "input.tiny", "-input.neg", "input.n % 2", "uint(3)",
          "input.n < input.f", "input.s < \"z\""]:
    cases.append((f"expr {e}", expr(e)))
    cases.append((f"template {{{{ {e} }}}}", tmpl("{{ " + e + " }}")))

rows = []
for name, ref in cases:
    row = {"name": name, "context": {"inputs": INPUTS}, "ref": ref}
    try:
        row["expect"] = resolve.resolve(parse_ref(ref), resolve.Scope(inputs=INPUTS))
    except (ResolutionError, ValueError) as exc:
        row["expect_error"] = True
    rows.append(row)
json.dump(rows, open(f"{out_dir}/value_resolution/stringify.json", "w"), indent=2, ensure_ascii=False)

# for_each: items resolved first (must be a list, at most the cap), then the body config per item.
loops = [
    ("list of names", {"inputs": {"users": ["ana", "bo"]}}, inp("users"),
     {"name": {"ref": "var", "name": "item"}, "pos": {"ref": "var", "name": "index"},
      "label": tmpl("{{ index }}:{{ item }}")}, None),
    ("list of objects with expr", {"inputs": {"rows": [{"id": 1}, {"id": 2.5}]}}, inp("rows"),
     {"id": expr("item.id"), "next": expr("index + 1")}, None),
    ("empty list", {"inputs": {"rows": []}}, inp("rows"), {"x": {"ref": "var", "name": "item"}}, None),
    ("items from a step output", {"steps": {"s": {"output": {"entries": [{"mail": "a@x"}]}}}},
     {"ref": "step", "node": "s", "path": "output.entries"},
     {"to": concat({"ref": "step", "node": "s", "path": "output.entries[0].mail"}, lit("/"), expr("item.mail"))}, None),
    ("items that are not a list", {"inputs": {"rows": "abc"}}, inp("rows"), {}, None),
    ("items that are an object", {"inputs": {"rows": {"a": 1}}}, inp("rows"), {}, None),
    ("items from a missing input", {}, inp("rows"), {}, None),
    ("items over the cap", {"inputs": {"rows": [1, 2, 3]}}, inp("rows"), {}, 2),
    ("items at the cap", {"inputs": {"rows": [1, 2]}}, inp("rows"), {"v": {"ref": "var", "name": "item"}}, 2),
    ("item data that looks like a reference stays data", {"inputs": {"rows": [{"ref": "secret", "name": "x"}]}},
     inp("rows"), {"v": {"ref": "var", "name": "item"}}, None),
]
rows = []
for name, ctx, items_ref, config, cap in loops:
    row = {"name": name, "context": ctx, "items": items_ref, "config": config}
    if cap:
        row["max_items"] = cap
    scope = resolve.Scope(inputs=ctx.get("inputs", {}), steps=ctx.get("steps", {}))
    try:
        items = resolve.resolve(parse_ref(items_ref), scope)
        if not isinstance(items, list):
            raise ResolutionError("not a list")
        if len(items) > (cap or 10_000):
            raise ResolutionError("cap")
        row["expect"] = [resolve.resolve_for_agent(config, scope.with_loop(item=it, index=i)).value
                         for i, it in enumerate(items)]
    except (ResolutionError, ValueError):
        row["expect_error"] = True
    rows.append(row)
json.dump(rows, open(f"{out_dir}/branching/loop.json", "w"), indent=2, ensure_ascii=False)
print("ok")
