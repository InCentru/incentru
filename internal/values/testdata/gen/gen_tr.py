import sys, json
sys.path.insert(0, sys.argv[1])
from incentru_cp.engine import resolve
from incentru_cp.engine.valueref import parse_ref
from incentru_cp.engine.errors import ResolutionError
words = ["they're bill's", "straße", "ǆemal", "ÆSA Æsa", "  Đặng  Vũ ", "Țăndărică", "Ștefan-Călin", "ΣΑΣ ΟΔΟΣ",
         "İstanbul", "ﬁne", "a b c\x1fd", "x'y", "", "safe-path/x.txt", "a(b)*c\\", "#lead trail ",
         "<a href=\"x\">'&'</a>", "naïve café", "ÅNGSTRÖM", "abc😀def", "١٢"]
names = ["lower", "upper", "capitalize", "title", "trim", "first_word", "ascii_fold", "format_word",
         "remove_special", "ldap_escape", "dn_escape", "html_escape", "shell_escape",
         "truncate:3", "substring:1:4", "truncate: 2", "truncate:+1", "truncate:1_0", "truncate:٣",
         "truncate:-1", "substring:4:1", "truncate:x"]
rows = []
for w in words:
    for n in names:
        ref = {"ref": "literal", "value": w, "transform": [n]}
        row = {"name": f"{n} of {w!r}", "ref": ref}
        try:
            row["expect"] = resolve.resolve(parse_ref(ref), resolve.Scope())
        except (ResolutionError, ValueError):
            row["expect_error"] = True
        rows.append(row)
json.dump(rows, open(sys.argv[2], "w"), indent=1, ensure_ascii=False)
