#!/usr/bin/env python3
"""Fork features present before a merge, gone after it, and still gone at HEAD."""
import json, re, subprocess, sys

REPO = subprocess.run(["git", "rev-parse", "--show-toplevel"], capture_output=True, check=True, text=True).stdout.strip()
CODE = re.compile(r"\.(go|ts|tsx|js|mjs|cjs|sql|sh|css)$")
SKIP = re.compile(r"(/generated/|pnpm-lock|^server/ee/|^packages/ee/|/node_modules/)")
TOKEN = re.compile(r"[A-Za-z_][A-Za-z0-9_]{4,}")
DECL = [
    re.compile(r"^func (?:\([^)]*\) )?([A-Za-z_]\w{5,})"),
    re.compile(r"^type ([A-Za-z_]\w{5,})"),
    re.compile(r"^(?:export )?(?:default )?(?:async )?(?:function\*? |const |class |abstract class |type |interface |enum )([A-Za-z_]\w{5,})"),
    re.compile(r"^-- name: (\w{5,})"),
]
ROUTE = re.compile(r'\br\.(Get|Post|Put|Patch|Delete|Route|Handle)\("([^"]+)"')


def git(*a, binary=False):
    r = subprocess.run(["git", "-C", REPO, *a], capture_output=True, check=True)
    return r.stdout if binary else r.stdout.decode("utf8", "replace")


def norm(s):
    return s.replace("MULTICA", "DELEGORA").replace("Multica", "Delegora").replace("multica", "delegora")


_blob = {}


def tree(ref):
    out = {}
    for line in git("ls-tree", "-r", "--full-tree", ref).splitlines():
        meta, path = line.split("\t", 1)
        mode, kind, sha = meta.split()
        if kind == "blob":
            out[path] = sha
    return out


def load(shas):
    need = [s for s in set(shas) if s not in _blob]
    if not need:
        return
    p = subprocess.run(["git", "-C", REPO, "cat-file", "--batch"], input=("\n".join(need) + "\n").encode(), capture_output=True, check=True)
    data, i = p.stdout, 0
    for s in need:
        nl = data.index(b"\n", i)
        size = int(data[i:nl].split()[2])
        _blob[s] = data[nl + 1 : nl + 1 + size].decode("utf8", "replace")
        i = nl + 2 + size


_snap = {}


def snap(ref):
    """tokens, declarations{name: path}, routes, locale keys, paths"""
    if ref in _snap:
        return _snap[ref]
    t = tree(ref)
    code = {p: s for p, s in t.items() if CODE.search(p) and not SKIP.search(p)}
    loc = {p: s for p, s in t.items() if re.search(r"/locales/en/[^/]+\.json$", p)}
    load(list(code.values()) + list(loc.values()))
    tokens, decls, routes, keys = set(), {}, set(), set()
    for p, s in code.items():
        text = norm(_blob[s])
        tokens.update(TOKEN.findall(text))
        is_test = re.search(r"(_test\.go|\.test\.|\.spec\.|/__tests__/|^e2e/)", p)
        if not is_test:
            for line in text.split("\n"):
                for rx in DECL:
                    m = rx.match(line)
                    if m:
                        decls.setdefault(m.group(1), norm(p))
                        break
        if p.endswith(".go") and not is_test:
            for m in ROUTE.finditer(text):
                routes.add((m.group(1), m.group(2)))

    def flat(o, pre):
        if isinstance(o, dict):
            for k, v in o.items():
                flat(v, pre + "." + k)
        else:
            keys.add(norm(pre))

    for p, s in loc.items():
        try:
            flat(json.loads(_blob[s]), p)
        except ValueError:
            print(f"  !! invalid JSON at {ref[:10]}:{p}")
    paths = {norm(p) for p in t if not SKIP.search(p)}
    _snap[ref] = dict(tokens=tokens, decls=decls, routes=routes, keys=keys, paths=paths)
    return _snap[ref]


def main():
    merges = []
    for line in git("log", "--merges", "--format=%H %P", "HEAD").splitlines():
        h, *par = line.split()
        if len(par) != 2:
            continue
        merges.append((h, par[0], par[1]))
    up = "upstream/main"

    def in_up(c):
        return subprocess.run(["git", "-C", REPO, "merge-base", "--is-ancestor", c, up]).returncode == 0

    sync = []
    for h, a, b in merges:
        ia, ib = in_up(a), in_up(b)
        if ib and not ia:
            sync.append((h, a, b))  # fork, upstream
        elif ia and not ib:
            sync.append((h, b, a))
    head = snap("HEAD")
    upnow = snap(up)
    result = []
    for h, f, u in reversed(sync):
        date = git("show", "-s", "--format=%ad", "--date=short", h).strip()
        base = git("merge-base", f, u).strip()
        B, F, U, M = snap(base), snap(f), snap(u), snap(h)
        files = sorted(p for p in F["paths"] - B["paths"] - U["paths"] if p not in M["paths"] and p not in head["paths"])
        syms = sorted((n, p) for n, p in F["decls"].items() if n not in B["tokens"] and n not in U["tokens"] and n not in M["tokens"] and n not in head["tokens"])
        routes = sorted(r for r in F["routes"] - B["routes"] - U["routes"] if r not in M["routes"] and r not in head["routes"])
        keys = sorted(k for k in F["keys"] - B["keys"] - U["keys"] if k not in M["keys"] and k not in head["keys"])
        print(f"== {h[:10]} {date} fork={f[:10]} up={u[:10]} base={base[:10]}: files={len(files)} symbols={len(syms)} routes={len(routes)} localekeys={len(keys)}")
        result.append(dict(merge=h[:10], date=date, files=files, symbols=syms, routes=routes, keys=keys))
    json.dump(result, open(sys.argv[1], "w"), indent=1)

    # fork-only declarations that nothing references any more (unwired features)
    t = tree("HEAD")
    code = {p: s for p, s in t.items() if CODE.search(p) and not SKIP.search(p)}
    load(list(code.values()))
    use = {}
    for p, s in code.items():
        if re.search(r"(_test\.go|\.test\.|\.spec\.|/__tests__/|^e2e/)", p):
            continue
        for tok in TOKEN.findall(norm(_blob[s])):
            use[tok] = use.get(tok, 0) + 1
    gen = {p: s for p, s in t.items() if "/generated/" in p and CODE.search(p)}
    load(list(gen.values()))
    dead = []
    for n, p in head["decls"].items():
        if n in upnow["tokens"] or p.endswith(".sql"):
            continue
        if use.get(n, 0) <= 1 and not re.match(r"(Test|Benchmark)", n):
            dead.append((p, n))
    json.dump(sorted(dead), open(sys.argv[2], "w"), indent=1)
    print("fork-only declarations with no non-test reference:", len(dead))


main()
