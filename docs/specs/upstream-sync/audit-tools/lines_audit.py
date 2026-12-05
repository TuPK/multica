#!/usr/bin/env python3
"""Fork-added lines dropped by a sync merge and absent everywhere at HEAD."""
import re, subprocess, sys, collections

REPO = subprocess.run(["git", "rev-parse", "--show-toplevel"], capture_output=True, check=True, text=True).stdout.strip()
KEEP = re.compile(r"\.(go|ts|tsx|sql|css|sh)$")
SKIP = re.compile(r"(/generated/|_test\.go|\.test\.|\.spec\.|/__tests__/|testdata|^e2e/|projectaccess|project_access)")
MERGES = ["e4f7bf2adb", "7b6a1ab8ff", "ce85c3b61d", "0ecf290b7f", "25b62a720b", "53dd8c2556", "e85359b035", "7fa880df5d", "437fb61edc"]


def git(*a):
    return subprocess.run(["git", "-C", REPO, *a], capture_output=True, check=True).stdout.decode("utf8", "replace")


def norm(s):
    s = s.replace("MULTICA", "DELEGORA").replace("Multica", "Delegora").replace("multica", "delegora")
    return re.sub(r"\s+", "", s)


def trivial(s):
    t = s.strip()
    return len(norm(t)) < 25 or t.startswith(("//", "/*", "*", "#", "--", "import ", "{/*"))


# every line present at HEAD
head = set()
for line in git("grep", "-h", "-I", "", "HEAD", "--", "server", "packages", "apps", "scripts", "platform-management").split("\n"):
    head.add(norm(line))


def added(a, b):
    out, f = collections.defaultdict(list), None
    for line in git("diff", "-U0", "--no-renames", a, b).split("\n"):
        if line.startswith("+++ "):
            f = line[6:] if line.startswith("+++ b/") else None
        elif f and line.startswith("+"):
            out[f].append(line[1:])
    return out


for m in MERGES:
    f, u = git("show", "-s", "--format=%P", m).split()
    base = git("merge-base", f, u).strip()
    hits = {}
    for path, lines in added(base, f).items():
        if not KEEP.search(path) or SKIP.search(path):
            continue
        try:
            merged = {norm(x) for x in git("show", f"{m}:{path}").split("\n")}
        except subprocess.CalledProcessError:
            merged = set()
        lost = [x for x in lines if not trivial(x) and norm(x) not in merged and norm(x) not in head]
        if lost:
            hits[path] = lost
    total = sum(map(len, hits.values()))
    print(f"\n######## {m}: {total} dropped lines in {len(hits)} files")
    with open(f"{sys.argv[1]}/lines_{m}.txt", "w") as out:
        for path, lost in sorted(hits.items(), key=lambda kv: -len(kv[1])):
            out.write(f"=== {path} ({len(lost)})\n" + "".join(f"  {x.strip()[:200]}\n" for x in lost))
    for path, lost in sorted(hits.items(), key=lambda kv: -len(kv[1]))[:45]:
        print(f"{len(lost):5} {path}")
