# rig-roll

A local hub for software factories: standing teams of Pi agents, each working
on one project folder, watched and steered from one browser page. Go, one
binary, no build step for the page.

## The plan lives in the mission store

Mission: **`mission-vuhq`**. Before doing anything here:

```bash
mx show mission-vuhq        # description and the latest Context Snapshot
mx children mission-vuhq    # decisions (closed), work left and open questions
```

Follow `~/Missions.md`. Record new decisions, findings and remaining work
there, and add a Context Snapshot before you stop.

## Where things are

- `docs/mockup/hub-and-factory.dc.html`: the agreed look and behaviour
  (clickable mockup source).
- `docs/superpowers/specs/`: one design per slice. A slice is built only
  after the owner has approved its design.
- `internal/ofs/`: reader and writer for the Open Factory Spec.
- `templates/`: the Starter team and Debug and fix templates; `factory/`: the
  team that works on this repository, also offered as a template.
- `internal/`: the packages of section 4.4 of the design; `main.go` is the
  command line.

## Rules

- Check with `go test ./...` and `go vet ./...`.
- Work on a branch. Do not commit to `main`, merge or push without the
  owner's Yes.
- Keep the page safe: Host and Origin checks, the strict content policy,
  localhost only, nothing loaded from another host.
- The owner uses each slice in person before the next one is built.
