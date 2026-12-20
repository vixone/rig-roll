# Slice 3 acceptance: the builder agent

Run on 2026-12-20, macOS, Pi 1.10.0, `anthropic/claude-haiku-4-5` for the
builder and every member, with rig-roll's agent directory. The installed
binary served 127.0.0.1:4600, and I looked at it in Chrome through
playwright-cli. Screenshots are in `slice-3/`.

## Checks

`go test ./...` and `go vet ./...` pass. New tests, all with the fake Pi:

- a custom team is checked, launched into a folder that did not exist yet,
  and its members carry the six sections;
- a second factory on the same folder is refused;
- a broken proposal comes back with every problem and never reaches the
  card: no foreman, a bad role, a stage worked by nobody, a missing prompt,
  a missing job, a relative folder, an unknown template;
- a template proposal lists the template's members, Lead first;
- a proposed member with a taken name, or a second foreman, is refused. A
  good one is added, the factory reloads, and the new member can be
  messaged;
- the builder's Pi starts with only `read,grep,find,ls` and its four own
  tools, without the owner's skills, with its two skills and rig-roll's
  agent directory;
- its tool route needs the builder's token: none, or a member's token, gets
  401. Confirming needs the page's Origin;
- "Add a stage" puts a stage after a chosen one, refuses a duplicate or a
  missing stage, and the next conversation runs the new member in it.

## What was done with real Pi, and what was seen

1. **New factory by chat. Pass, after a fix.** I pressed `n` and wrote
   "Research three note-taking apps and write up what our notes tool should
   copy from them. Work in …/accept/notes-research", a folder that did not
   exist.
   - First try: no card. The builder described a team in prose; its
     `propose_factory` call had failed with "Tool propose_factory not found".
     `--tools` is an allowlist that also covers extension tools (finding
     .52). Fixed, with a test.
   - Second try: a card "Custom team, built for this" with Lead, Researcher,
     Writer and Reviewer and the order of stages. The name and folder were
     filled in, with "This folder does not exist yet; it is made when you
     launch." (`s3-new-factory.png`).
   - I asked "Drop the reviewer, and ask me to approve the list of apps
     before the writer starts." The builder proposed again: plan (asks you)
     → research → writeup. It put the question after the Lead's plan, where
     the apps are chosen, not literally before the writer.
   - Launch made the folder, wrote the definition and opened the factory.
2. **The new team runs. Pass.** One request to its Lead. The gate asked
   whether the three apps fit, and I answered Yes. Research and write-up ran,
   leaving `research-findings.md` and `report.md` in the folder.
3. **Add member. Pass, after a fix.** On the Notes Factory: "Someone who
   writes tests for every change and runs them, and reports what fails."
   - The card proposed Tester, role verify, with job, instructions and
     report (`s3-add-member.png`). "Add to the team" added it as member 5,
     ready to message (`s3-member-added.png`).
   - **Found on the way (finding .50):** on the first try the dialog's box
     did not get the focus, and my typed text went to the page underneath.
     It opened the Lead's settings and changed its model to
     claude-haiku-5-5. Fixed: the page under any dialog is inert, and focus
     moves in after drawing. I set the Lead back to haiku-4-5 and checked
     that typing straight after opening now lands in the dialog.
4. **Put the new member into the blueprint. Pass.** In Factory config, "Add
   a stage" after build, worked by Tester, named test (`s3-stage-form.png`).
   - The blueprint became understand → build → test → review.
   - The next conversation, C-5 ("Shortest"), ran the Tester in its stage:
     it ran the tests and reported that all passed, including the new
     TestShortest.
   - C-5 was merged (b9ff765). **That Yes was given by my polling script,
     not by a deliberate click.** Its check meant to stop at the merge card
     failed under zsh. I stopped the script; the merge was on the scratch
     project and was the answer I meant to give.

## Not checked

- `inspect_project` on a folder where a factory already works, with real
  Pi. The refusal is tested with the fake Pi only.
- Two dialogs open at once. The builder refuses a second while it answers
  the first; not tried in the browser.
