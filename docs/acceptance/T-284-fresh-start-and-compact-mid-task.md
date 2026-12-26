# T-284: fresh start and compact mid-task, with the real Pi

26 December 2026. Real Pi 1.11.0, `anthropic/claude-haiku-4-5`, a server
built from this branch with its own home folder, and a Solo team made for
the test on a scratch git project. The handover limit was 55,000 tokens.

The one task: read 22 files of about 5,000 tokens each, one tool call at a
time with `sleep 12` before each, write each file's code to `codes.txt`, and
commit. The buttons were pressed by their page routes
(`POST /api/f/scratch/members/solo/compact` and `/fresh`).

| Time (UTC) | What happened |
|---|---|
| 22:54:05 | The stage "work" of T-1 is sent to Solo, on session `scratch-solo`. |
| 22:57:18 | **By itself:** the context passed the limit (58k). Solo wrote its note; 22:57:28 the stage went on in `scratch-solo.1`, at file 10. |
| 22:59:35 | **Compact pressed** at file 16. The member shows "compact asked". |
| 22:59:39 | The turn ended after the step under way, then Pi compacted (done 22:59:49). The stage went on in the same session. |
| 23:00:29 | **Fresh start pressed**, then pressed again. One request was kept; 23:00:39 the stage went on in `scratch-solo.2`. |
| 23:02:28 | The stage ended with its report. |
| 23:02:38 | The merge card. |

Result: `codes.txt` has all 22 codes, each right. The stage ran once
(`visits: {work: 1}`), with one hand-over; no handover note is in the task's
thread. Cost $0.64 at list prices, as the session files count it.

## Pi's `compact` on a turn under way

Tried alone over RPC: a prompt that runs `sleep 20`, and `{"type":
"compact"}` two seconds into it. The tool call ended with "Command aborted",
the answer with `stopReason: aborted`, the run settled, and only then did
compaction start (and here refused: "Nothing to compact (session too
small)"). So Pi's compact cuts the step under way even when it then does
nothing, and rig-roll never calls it in a turn.
