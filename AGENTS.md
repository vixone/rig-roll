# rig-roll

A local hub for AI teams: standing teams of Pi agents, each working
on one project folder, watched and steered from one browser page. Go, one
binary, no build step for the page.

## The team's memory is the decisions log

Decisions and findings live in rig-roll's own decisions log
(`.rig-roll/decisions.jsonl`).
Before you plan or ask, search it with `log_search`. The Lead records new
entries with `log_add`; members put what is worth keeping in their
hand-over under "For the decisions log:".

## Where things are

- `DESIGN.md`: the look of the page (Graphite): colours, type, layout, parts,
  do's and don'ts. `docs/mockup/`: the mockups the owner approved for it.
  `docs/design.md` 6.3 says how the page behaves.
- `docs/design.md`: the design of the whole build. The design of a new slice
  goes in its task's plan. A slice is built only after the owner has approved
  its design.
- `internal/ofs/`: reader and writer for the Open Factory Spec.
- `templates/`: the templates Starter team, Lead and workers, Debug and
  fix, Solo and Research; `internal/members/`: the ready-made members; `factory/`: the team that works on this
  repository, also offered as a template.
- `internal/`: the packages of section 4.4 of the design; `main.go` is the
  command line.

## Rules

- Check with `go test ./...` and `go vet ./...`.
- Trial records, measurements, acceptance notes and anything with the owner's
  spend go in the task's hand-over or its folder under
  `.rig-roll/conversations/`, not in the repository.
- Work on a branch. Do not commit to `main`, merge or push without the
  owner's Yes.
- Keep the page safe: Host and Origin checks, the strict content policy,
  nothing loaded from another host. The page is served on 127.0.0.1, and a
  rig-roll on a server answers only with its key.
- The owner uses each slice in person before the next one is built.
