# Slice 2 acceptance: teamwork

Run on 2026-12-20, macOS, Pi 1.10.0, every member on
`anthropic/claude-haiku-4-5`, with rig-roll's own agent directory
(`~/.rig-roll/pi-agent`, login linked). The installed binary served the page
at 127.0.0.1:4600, and I looked at it in Chrome through playwright-cli.
Screenshots are in `slice-2/`. The factory was the Notes Factory from slice
1, on a scratch Go project.

## Checks

`go test ./...` and `go vet ./...` pass. New tests, all with the fake Pi:

- a member's message is delivered with "From <member> about C-n" and
  recorded in the conversation, and an unknown member is refused with the
  list of members;
- after 20 messages in a conversation, the 21st pauses delivery and raises
  a card, and Yes lets the team go on;
- `ask_owner` makes a "Question from Builder" card that is in the waiting
  list, and the owner's answer is sent back to the Builder;
- notes are in the composed prompt, and the extension file is written;
- files outside the project, and links out of it, are refused for
  `send_file`, attachments and reveal, and upload names are cleaned;
- an attached picture goes in Pi's `images` field. That test fails without
  the fix described below;
- the agent routes need the member's own token: no token, or another
  member's token, gets 401. They still refuse another Host, and only the
  page can remove a note;
- an upload is stored under `.rig-roll/uploads/`.

## What was done with real Pi, and what was seen

> Later, by the owner's decision `.49`, rig-roll lost its link to missions.
> Items 3 and 7 below describe features that are no longer in rig-roll; they
> stay here as the record of what was run.

1. **Notes and messages through the extension. Pass.** I asked the Builder
   to keep a note and tell the Reviewer:
   - `note_add` kept N-1;
   - `message_member` answered "Delivered to Reviewer.";
   - the Reviewer ran `go test ./...` and replied.

   The Builder's notes page shows N-1 with its date and a delete button
   (`s2-notes.png`).
2. **A member asks the owner. Pass, with a caveat.** For C-4 ("Add
   Longest(ns []Note) string"), the Lead told the Builder to ask whether ties
   go to the first note before writing code.
   - The card read "Question from Builder" on the hub
     (`s2-hub-question.png`) and in C-4 (`s2-question-card.png`).
   - Yes reached the Builder as a message mid-run ("The owner confirmed…").
   - **Caveat:** the Builder wrote the code before the answer arrived. The
     first tool text invited it to "carry on with what does not depend on
     it". It now says to end the turn when the next step depends on the
     answer. I did not run this again after the change.
3. **Decisions go to the mission. Pass.** The factory's mission was set to
   a scratch action, mission-vuhq.44, so that my test answers would not be
   recorded as the owner's decisions under mission-vuhq. The plan gate and
   the Builder's question became closed decisions .44.1 and .44.2, and the
   Lead's pane said "Recorded in the mission as mission-vuhq.44.1."
4. **A file from a member. Pass.** After committing, the Builder used
   `send_file`. C-4 shows the caption and a row with the path and "Show in
   Finder" (`s2-file-row.png`). Clicking it opened Finder at notes.go and
   the button changed to "Shown in Finder". The merge card then merged
   (42b33a7).
5. **Attachments. Pass after a fix.**
   - Attach in the Analyst's chat opened the file chooser. The picture
     uploaded and its preview showed, served from the server, because the
     content policy forbids `blob:` (`s2-attach.png`).
   - First run: the Analyst answered correctly but opened the picture with
     its `read` tool. rig-roll had checked whether the model takes images
     before the member's Pi was running, so it sent only the path.
   - Fixed, with a test. Asked again with "do not use any tool", the
     Reviewer named the three templates in the picture straight away.
6. **Tools page from what Pi reports. Pass.** The Builder's Tools and
   skills page lists the seven coding tools and the seven team tools with
   Pi's own descriptions, plus the skills (`s2-tools.png`). Tools that Pi
   has but keeps off (codemode, powershell, tool_search) are not listed.
7. **Context Snapshot when the server stops. Pass, with a caveat.** On
   `rig-roll stop` the Lead ran `mx note mission-vuhq.44 …` and replied
   "Done." **Caveat:** its snapshot said C-2 was still waiting to be merged,
   but C-2 had been merged earlier. The model got it wrong; rig-roll did
   what it should.

## Found and fixed during the run

- **The chat header lost the member's name** when the context meter showed.
  The meter and its buttons now sit on a second line.
- **Pictures went as paths only** on a member's first message (item 5).
- **The tool list included tools that were off** (item 6); the extension
  now reports which are active.

## Not checked

- The 20-message pause with real Pi; it is tested with the fake Pi only.
- Pasting and dropping files. They use the same upload as Attach, which was
  checked; paste and drop were not driven in the browser.
- `item_update` and `note_remove` from a member, with real Pi; both are
  covered by the route tests.

## To do: paste and drop to the Lead (C-4)

Pictures sent in a new conversation with the Lead now reach the Lead's first
prompts as images (tests in `internal/factory/team_test.go`). Still to do, once,
in a real browser with a screenshot: paste a picture into the Lead's chat box,
drop one on it, and start a new conversation with only a picture.
