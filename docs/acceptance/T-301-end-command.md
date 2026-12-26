# T-301: the Lead's message ends a running command, with the real Pi

26 December 2026. Real Pi 1.11.0, `anthropic/claude-haiku-4-5`, a server
built from this branch with its own home folder, and a team of a Lead and a
Builder with one stage, `build`, on a scratch git project. Cost $0.08.

The task: run `sleep 900`, then create `done.txt` and commit it.

| Time (UTC) | What happened |
|---|---|
| 09:27:30 | The stage "build" of T-1 is sent to the Builder. |
| 09:27:35 | The Builder calls `bash` with `sleep 900`. |
| 09:28:00 | The owner tells the Lead that the wait is over. |
| 09:28:02 | The Lead calls `message_member` with `end_command` true. Its answer: "Delivered to Builder. Ended `sleep 900`, which had run 26 seconds." |
| 09:28:02 | The command's result, no error: "The Lead's message ended this command after 26 s. It did not fail on its own; it may have left work half done." The message follows it in the same turn. No `sleep 900` process is left. |
| 09:28:05 | The Builder has written `done.txt` and commits it. |
| 09:28:08 | Its hand-over ends the stage. The build stage ran once, in one session. |

## The extension alone

Over RPC, two `bash` calls in one reply (one with two sleeps, one in the
background), a `steer`, then `/rigroll-end` with both call ids: all `sleep`
processes were gone, both results held the output so far and the sentence
above, and the same run read the steer. The commands ran with the
`shellCommandPrefix` of the project's settings when Pi trusted the project,
and else with the one of the agent folder. `bash` stayed active and
`powershell` inactive, as before.
