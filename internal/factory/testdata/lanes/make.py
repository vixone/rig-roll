#!/usr/bin/env python3
"""Makes the lanes test data from a live .rig-roll folder, read only.

    python3 make.py /path/to/project/.rig-roll

It keeps each item's place (state, step, stage, pause, cards, line) and
drops what people and members wrote (requests, hand-overs, blocks, card
text, prompts), so no secret goes into the repository. A branch is written
as rig-roll/<id>, without the words of the request in its name, and finished
work items that no task points to are left out, all but T-1, which a test
reads.
"""
import glob, json, os, sys

src = sys.argv[1]
here = os.path.dirname(os.path.abspath(__file__))
os.makedirs(os.path.join(here, "items"), exist_ok=True)
for old in glob.glob(os.path.join(here, "items", "*.json")):
    os.remove(old)

GONE = "(removed)"
items = {p: json.load(open(p)) for p in sorted(glob.glob(os.path.join(src, "items", "*.json")))}
named = {(d.get("run") or {}).get("workItem") for d in items.values()}
for p, d in items.items():
    if d.get("kind") == "work" and d.get("state") == "done" and d["id"] not in named | {"T-1"}:
        continue
    out = {k: d[k] for k in ("id", "kind", "member", "state", "parent", "branch", "work", "created", "updated", "ended", "talk") if k in d}
    if out.get("branch"):
        out["branch"] = "rig-roll/" + (d.get("parent") or d["id"])
    out["title"] = d["id"] + " " + d.get("kind", "")
    out["summary"] = GONE
    out["blocks"] = []
    decs = []
    for c in d.get("decisions") or []:
        decs.append({k: c[k] for k in ("id", "kind", "answer", "answeredAt", "used", "auto", "withdrawn", "to", "by", "gate", "from") if k in c} | {"question": GONE, "evidence": []})
    if decs:
        out["decisions"] = decs
    r = d.get("run")
    if r:
        keep = {k: r[k] for k in ("step", "stage", "gate", "paused", "workItem", "base", "baseCommit", "visits", "route", "declined", "fresh", "members", "fixes", "started") if k in r}
        keep["request"] = GONE
        if r.get("handover"):
            keep["handover"] = GONE
        out["run"] = keep
    json.dump(out, open(os.path.join(here, "items", os.path.basename(p)), "w"))

s = json.load(open(os.path.join(src, "state.json")))
st = {k: s[k] for k in ("queue", "active", "running", "counters") if k in s}
st["config"] = {"auto": bool(s.get("config", {}).get("auto"))}
st["leadQueue"] = [{k: t[k] for k in ("id", "task", "kind", "owner", "running", "at") if k in t} | {"prompt": GONE} for t in s.get("leadQueue") or []]
json.dump(st, open(os.path.join(here, "state.json"), "w"))
