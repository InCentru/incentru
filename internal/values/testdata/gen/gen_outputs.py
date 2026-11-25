import json, sys
sys.path.insert(0, sys.argv[1])
from incentru_cp.engine.outputs import OutputResolutionError, resolve_output_ref, resolve_run_outputs
from incentru_cp.engine.valueref import parse_ref

STEPS = {
    "a": {"output": {"mail": "x@example.org", "name": "Alice", "n": 3, "f": 2.0, "g": 1.5, "ok": True, "no": False,
                     "nil": None, "tags": ["p", "q"], "entries": [{"mail": "z@example.org"}, {"mail": "w@example.org"}],
                     "nested": {"deep": {"v": "Ștefan"}}, "matrix": [[1, 2], [3, 4]], "empty": [], "obj": {"k": "v"},
                     "we.ird": 1}},
    "b": {"output": [10, 20, 30]},
    "c": {"status": "done", "output": "plain"},
}
INPUTS = {"d": "  Ada.Example ", "n": 7, "f": 2.0, "ok": False, "nil": None, "list": [1, "a"], "obj": {"x": 1}, "name": "Ștefan Ünal", "long": "abcdefghij"}
CTX = {"inputs": INPUTS, "steps": STEPS}
cases = []
def ref(name, r): cases.append(("ref", name, r))
L = lambda v, **k: {"ref": "literal", "value": v, **k}
I = lambda n, **k: {"ref": "input", "name": n, **k}
S = lambda p, node="a", **k: {"ref": "step", "node": node, "path": p, **k}
C = lambda *parts, **k: {"ref": "concat", "parts": list(parts), **k}

for v in ("k", "", 0, 5, 2.0, 1.5, True, False, None, [1, 2.0, "x"], {"a": {"b": 1.0}}):
    ref(f"literal {v!r}", L(v))
ref("literal ignores transform", L("  Hi ", transform=["trim", "upper"]))
ref("literal number transform", L(5, transform=["upper"]))
for n in ("d", "n", "f", "ok", "nil", "list", "obj", "nope"):
    ref(f"input {n}", I(n))
ref("input transform trim lower", I("d", transform=["trim", "lower"]))
ref("input transform on number", I("n", transform=["upper"]))
ref("input transform on float", I("f", transform=["trim"]))
ref("input transform on bool", I("ok", transform=["upper"]))
ref("input transform on null", I("nil", transform=["upper"]))
ref("input transform on list", I("list", transform=["trim"]))
ref("input transform on obj", I("obj", transform=["trim"]))
ref("input missing with transform", I("nope", transform=["trim"]))
for t in ("lower", "upper", "capitalize", "title", "trim", "first_word", "ascii_fold", "remove_special",
          "html_escape", "shell_escape", "ldap_escape", "dn_escape", "truncate:4", "substring:1:4",
          "format_word"):
    ref(f"input transform {t}", I("name", transform=[t]))
ref("input transform chain", I("long", transform=["upper", "truncate:5", "substring:1:3"]))
ref("input transform bad truncate", I("long", transform=["truncate:x"]))
ref("input unknown transform", I("d", transform=["shout"]))
ref("input unknown param transform", I("d", transform=["truncate"]))
for p in ("output.mail", "output.n", "output.f", "output.g", "output.ok", "output.no", "output.nil", "output.tags",
          "output.entries[0].mail", "output.entries[1].mail", "output.entries[2].mail", "output.entries[-1]",
          "output.nested.deep.v", "output.matrix[1][0]", "output.matrix[1][5]", "output.matrix[0]",
          "output.empty", "output.empty[0]", "output.obj", "output.obj.k", "output.obj.k.z", "output.mail.x",
          "output.absent", "output.tags[0]", "output.tags[0][0]", "output.mail[0]", "output.obj[0]",
          "output", "", "status", "output.", ".output", "output..mail", "output.entries[x]", "output.entries[]",
          "output.entries[0", "output.tags[0]x", "output.tags[00]", "output.tags[01]", "output.we.ird",
          "output.entries[0].mail[0]", "[0]", "output.tags[1][0]"):
    ref(f"step a {p!r}", S(p))
ref("step b list", S("output[1]", "b"))
ref("step b whole", S("output", "b"))
ref("step b index 0 out", S("output[3]", "b"))
ref("step c status", S("status", "c"))
ref("step c output", S("output", "c"))
ref("step c whole record", S("", "c"))
ref("step ghost", S("output.x", "ghost"))
ref("step transform", S("output.nested.deep.v", transform=["ascii_fold"]))
ref("step transform on number", S("output.n", transform=["upper"]))
ref("step transform on null", S("output.nil", transform=["upper"]))
ref("step transform on list", S("output.tags", transform=["upper"]))
ref("step transform on bool", S("output.ok", transform=["upper"]))
ref("step transform on float", S("output.f", transform=["trim"]))
ref("step transform on missing", S("output.absent", transform=["trim"]))
ref("step transform on obj", S("output.obj", transform=["trim"]))
ref("concat basic", C(L("hi "), S("output.name")))
ref("concat numbers", C(L(1), L(2.0), L(1.5), L(-0.0), L(10 ** 6)))
ref("concat bools", C(L(True), L(False), I("ok")))
ref("concat none", C(L("a"), L(None), L("b"), I("nil"), S("output.nil")))
ref("concat list obj", C(L([1, "a", True, None, 2.0]), L({"k": "v", "n": None})))
ref("concat nested", C(L("x"), C(L("y"), I("n")), S("output.tags")))
ref("concat empty", C())
ref("concat transform", C(L("  a "), I("d"), transform=["trim"]))
ref("concat transform ignored on result", C(L("a"), L("b"), transform=["upper"]))
ref("concat part transform", C(I("d", transform=["trim", "upper"]), L("!")))
ref("concat part missing", C(L("a"), I("nope")))
ref("concat nested missing step", C(L("a"), C(S("output.x", "ghost"))))
ref("concat step float", C(S("output.f"), L("|"), S("output.g")))
ref("concat unicode", C(L("é"), I("name")))
ref("concat bad transform", C(L("a"), transform=["nope"]))
ref("var", {"ref": "var", "name": "v"})
ref("secret", {"ref": "secret", "name": "s"})
ref("secret_ref", {"ref": "secret_ref", "source": S("output.x")})
ref("expr", {"ref": "expr", "expr": "1 + 1"})
ref("template", {"ref": "template", "template": "{{ input.d }}"})
ref("concat with expr", C(L("a"), {"ref": "expr", "expr": "1"}))
ref("concat with secret", C(L("a"), {"ref": "secret", "name": "s"}))
ref("unknown kind", {"ref": "frob"})
ref("extra field", {"ref": "literal", "value": 1, "extra": 2})
ref("missing value field", {"ref": "literal"})
ref("input without name", {"ref": "input"})
ref("step without path", {"ref": "step", "node": "a"})
ref("not an object", "x")
ref("transform not list", I("d", transform="trim"))

out = []
for kind, name, r in cases:
    e = {"name": name, "kind": kind, "context": CTX, "ref": r}
    try:
        parsed = parse_ref(json.loads(json.dumps(r)))
        e["expect"] = resolve_output_ref(parsed, inputs=INPUTS, steps=STEPS)
    except (OutputResolutionError, ValueError):
        e["expect_error"] = True
    out.append(e)

def run(name, outputs, ctx=CTX):
    e = {"name": name, "kind": "run_outputs", "context": ctx, "outputs": outputs}
    e["expect"] = resolve_run_outputs(outputs, inputs=ctx["inputs"], steps=ctx["steps"])
    out.append(e)

def o(n, v): return {"name": n, "type": "string", "value": v}
run("run: literal input step concat", [o("lit", L("k")), o("inp", I("d")), o("stp", S("output.mail")),
    o("cat", C(L("hi "), S("output.name")))])
run("run: dangling refs are null", [o("missing_step", S("output.x", "ghost")), o("missing_path", S("output.absent")),
    o("missing_input", I("nope")), o("ok", L(1))])
run("run: transforms", [o("x", I("d", transform=["trim", "lower"])), o("y", S("output.nested.deep.v", transform=["ascii_fold"]))])
run("run: list indexing", [o("first", S("output.entries[0].mail"))])
run("run: typed values", [o("n", S("output.n")), o("f", S("output.f")), o("g", S("output.g")), o("ok", S("output.ok")),
    o("nil", S("output.nil")), o("lit", L(2.0)), o("tags", S("output.tags")), o("obj", S("output.obj"))])
run("run: disallowed kinds", [o("e", {"ref": "expr", "expr": "1"}), o("v", {"ref": "var", "name": "x"}),
    o("s", {"ref": "secret", "name": "x"}), o("t", {"ref": "template", "template": "x"}), o("fine", L("y"))])
run("run: no outputs", [])
run("run: empty context", [o("a", I("d")), o("b", L(3))], {"inputs": {}, "steps": {}})

path = sys.argv[2] + "/outputs/core.json"
with open(path, "w") as f:
    json.dump(out, f, indent=2, ensure_ascii=False)
    f.write("\n")
print(len(out), sum("expect_error" in e for e in out), "errors")
