# A clean-up on a rig-roll team

The owner asks in his own words: "find the slop", "clean up this project", "only the tests", "only what changed this month", once or in a schedule. It runs as ordinary tasks. rig-roll keeps the list with `junk_list` and holds the rules: a finding goes only after someone who did not write it tried to prove it wrong, and what was judged to stay is not listed again while its text is unchanged.

Read the part that is yours: Starting and Fixing for the Lead, the other three for who is given such a task.

## Starting (the Lead)

Start at once, with no question back. Keep the part he named: paths (`tests` becomes the globs of the test files), or a date ("this month" becomes since "1 month ago").

1. `junk_list size` with those `paths` and `since`. On a large run it shows the owner the cost in one line; say that line in your answer too.
2. Pick the list's name from the scope and the date, as `all-2026-12` or `tests-2026-12`.
3. File the work. Every task's text says: the list's name, the scope, "read clean-up.md in the slop-check skill", and whether it finds or checks. "Change nothing" and "no commit is right: the task ends as Listed" belong in it, and in its criteria.
   - **Small** (up to 10,000 lines): a find task, then a check task that needs it (`needs`), so that someone with a fresh session looks a second time. A team of one: rig-roll refuses a check in the session that wrote the finding and starts a fresh one. Call each `SIZE: small` when rig-roll asks: it then goes to one member, with no plan to approve.
   - **Large**: cut it into parts of about 10,000 lines by folder, one list for all. A find task and a check task for each part; the parts run side by side.
   - **A team with goals**: one goal. In its split, a find piece and a check piece that needs it for each part, both `noCheck: true`; `files` must differ, so name `cleanup/find-1`, `cleanup/check-1` and so on, which no one writes.

A task a schedule made with these words is itself the find task: add only its check task, unless a reviewer stage of that task will check.

## Finding

Change nothing in the project and write no file in it. Follow SKILL.md (sections 1 to 3 and 5), only inside the task's scope; for a date, `git log --since` names the files.

1. `junk_list show` first: it lists what stays, which you do not list again.
2. `junk_list add` with `findings`, in as many calls as you like. Each:
   - `type`, `file`, `from`, `to` (lines), `what`, `proof` (the search and its result)
   - `action`: delete, merge, simplify, or keep (looks like junk, stays: `proof` says why)
   - `risk`: none, low or high; `lines`: how many go; `win`: what gets better
   - `also`: other files the removal changes, so that two fixes never change one file at once
   - `owner`: why only the owner may say. Set it for a feature, something users see, or something other programs may use (a public package, an API, a saved format).
3. Call `add` with `findings: []` when you found nothing.

## Checking

Try to prove each unchecked finding wrong, from the code, not from the finder's words. `junk_list show`, then `junk_list check` with `verdicts`: `{id, holds, why, lines, owner}`. `holds: false` keeps it, with your reason. Correct `lines` or set `owner` where the finder was wrong. With nothing to check, call it with `verdicts: []`.

## A fix task

Remove only the findings the task names, as SKILL.md section 4 says, and commit. One that proves wrong now: leave it, and say so with `junk_list check` (`holds: false`).

## Fixing (the Lead)

When the list is checked (rig-roll tells you):

1. Group the removable findings into tasks, best first: one kind of clean-up in one group, findings in the same file in the same group where they fit, no group too big to review.
2. Auto mode off: tell the owner the best groups with their ids, and file only what he picks. On: file them all.
3. `junk_list file` with `list` and `groups`: `[{title, ids}]`, best first. rig-roll files the tasks and makes those that share a file wait for each other.
4. A finding with `owner` is never filed without his word, in auto mode too. Ask with `ask_owner`, with the list's name in the question, the ids in `evidence`, and `why`, `yes` and `no` filled in; after his Yes, `file` them with `card` set to that card's id. After his No, call `junk_list keep` with that `card`, the `list` and `verdicts`: `{id, why}`, his reason, so that no later run asks him again.

rig-roll posts the report itself when the last fix ends: found, removed, lines gone, cost and what is left. Do not write your own.
