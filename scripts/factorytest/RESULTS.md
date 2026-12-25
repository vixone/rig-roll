# New factory chat: old against new (T-233)

Run with `trial.py`: old is the chat at feb5020 (Claude Opus 5.5), new is this
change (Claude Opus 5.6), each on a rig-roll of its own with a real Pi. $3.70 of
the $20 allowed (`ledger.json`, 20 runs). Each request ran **once** per arm, so
a difference in judgment (seats, wording) may be chance.

Folders of every run: `.rig-roll/conversations/T-233/trial/<request>-<old|new>/`
(`chat.json`, `team/`, `project/`, sessions).

## The six teams

| Request | Arm | Team | Seats (copies) | Questions | Project facts | Send-back | Checker can change files |
|---|---|---|---|---|---|---|---|
| Lead and 10 workers | old | template Lead and workers | 2 (up to 10 workers) | 0 | none | no checker | no checker |
| | new | template Lead and workers | 2 (up to 10) | 0 | Go, `go test ./...` | no checker | no checker |
| Vacuum offers daily | old | template Research, scheduled 07:00 | 3 | 1 (country) | no folder | none | no |
| | new | template Research, scheduled 07:00 | 3 | 1 (country) | no folder | none | no |
| Weekly newsletter | old | custom | 3 | 0 | none | none | yes |
| | new | custom | 3 | 0 | issue form, product list | check → write | no |
| Phone app | old | template Starter | 4 | 0 | none | yes (template) | no |
| | new | template Starter | 4 | 0 | yes, though the folder was empty | yes | no |
| Spreadsheets | old | custom | 4 | 0 | none | none | yes |
| | new | custom | 3 | 0 | files, columns, known trouble | check → clean | no |
| Translate a book | old | custom | 3 (up to 3 translators) | 0 | none | none | yes |
| | new | custom | 3 | 0 | files, chosen places | revise → translate | no |

## The custom teams against the guide, line by line

`role-prompts.md`, over the newsletter, spreadsheet and book teams.

| Line of the guide | Old | New |
|---|---|---|
| Five sections, each filled | all | all |
| Project facts hold what `inspect_project` found | 0 of 3 teams | 3 of 3 |
| Rules left empty | all | all |
| Role says who reads the hand-over | no | yes, though not in every words the same |
| Steps in order, with the judgment the job needs | steps; some judgment | steps; traps of the job named (`12,50`, "the glass fell", a pick out of stock) |
| Only lines that must never be crossed | yes | yes |
| Report puts first what the reader needs | yes | yes |
| Done is something to check | yes | yes |
| Nothing rig-roll already says | book Lead repeats `task_create` and copies | no repeat seen |
| The tools the job needs | no web search; every member can change files | checker reads and runs, cannot change files; maker has web |
| Plain words, no capitals or praise | yes | yes |
| Only what is always true for the role | yes | mostly: facts hold some of today's state (the known trouble in the files, the picks so far) |
| Length of one prompt | 135–245 words | 370–640 words |

Template teams have the templates' own prompts in both arms; new adds facts.

## Real tasks, new teams only

Both ran to the end with a merge, checked by hand. Each is a second chat run, so
the team differs a little from the one in the table.

- **Newsletter** (`newsletter-new-task`, $1.22): `issues/2026-12-18.md` has the
  past issues' form, a Friday date, a tip that fits and an in-stock product at
  the price in `products.csv`.
- **Spreadsheets** (`spreadsheets-new-task`, $1.06; a planner joined, 4 seats):
  4 customers and 5 orders, the originals unchanged, the duplicate order gone,
  the unknown customer and the missing total listed. Weak: `6/1/2025` in
  `orders_june.csv` stayed as written ("1 June or 6 January"), though the file
  name settles it.

## A refusal mended

No proposal was refused in the twelve runs. To force one, a throwaway copy of
the chat was told to leave `done` out (`book-refusal`, $0.19). rig-roll answered
"Member "lead" lacks done: what someone can check. Add it." for each member; the
chat added them and proposed again without asking the owner
(`refusals.txt`, `chat.json`).

## Not run, or not shown to be better

- No old team did a real task, so the results of old and new work are **not**
  compared. E-265 found that one trial of this size cannot tell prompts apart.
- Longer prompts cost more on every turn; what they bring in the work is not
  measured.
- Template requests give the same team in both arms; only the facts are new.
- The newsletter chat asked nothing, so it took the past issues' length (about
  40 words) and chose Thursday 08:00 itself.
- The phone app's new team has facts for an empty folder, which the chat's
  instructions say to leave out. They are true (what was asked, what is open).
- Only Anthropic models; no refused model happened in a real run (tests cover it).
