# Settings window redesign

Date: 2026-12-22. Status: approved by the owner on the clickable mock (structure B), built in slices.

## Why

The settings window grew page by page. An inspection of all ten pages found the same control in two places (the Scaling switch, the team cap, the idle stop, model and thinking), three styles of on and off (green switch, checkbox, pressed button), native selects that E-2 rules out, a Save button beside most fields, and a window too narrow for the Team size cards. The owner saw two structures on a mock and picked B.

## Structure

The list on the left has four groups.

| Group | Pages |
| --- | --- |
| Member | Agent, Prompt, Tools and skills, Notes |
| Team | Members, Scaling, Spend, How work runs, Definition |
| Records | Results, Decisions log |
| App | Notifications and hotkeys |

- The Member group starts with a member picker. Keys 1 to 9 pick a member while the window is open.
- Members is one table, one row per member: Member, Model, Thinking, Copies. It replaces Team models and the seat cards of Team size. A row opens one editor under it, either the model list or the seat's scale control.
- Scaling holds what applies to the whole team: the Scaling switch, the team cap, the idle stop, Tasks now, Held now and How this works. The log of every start and stop is not on the page (the owner's choice, 2026-12-22): the Lead reads it with team_read, so the owner asks the Lead.
- Factory config splits into Spend (today's spend, the spend limit, the slow-down mark), How work runs (stages, check command, small route, auto mode, fresh start, what the Lead may do without asking) and Definition (name, launch facts, export, update).
- Opened from the hub page, the window shows the App group only.

## Rules for every page

1. Every control is on one page. Another page that needs the value shows it as text with a link.
2. One style of on and off: the green switch of Tools and skills. No checkboxes, no native selects.
3. Switches, pickers, segmented buttons and the minus and plus buttons apply at once. A typed field saves on Enter or when the cursor leaves it. Only Prompt keeps a Save button.
4. A number outside its range is refused in words, and the field goes back to the saved value.
5. Alignment:
   - A page is a stack of groups. A group is a bordered panel of rows.
   - A row has its label and help on the left and its control at the right edge, so the right edges of all controls on a page form one line.
   - A number field is a compact minus, number and plus, with its unit after it (`6 copies`, `10 minutes`). The fields in one group have the same width and the units stand in a slot of one width, so the controls line up.
   - A table has fixed column widths. A cell's control fills its column.
6. The window is `min(1120px, 100%)` wide and `min(820px, 100%)` high. The list is 228px wide.
7. Under 760px the window is one column. The list becomes one button that names the group and the page and opens the list. Rows stack, and a row with only a switch keeps the switch at the right.
8. Colours, fonts, focus rings and hotkeys stay as E-2 sets them. No animation is added.

## Slices

The owner uses each slice before the next one is built.

1. **Window, Members, Scaling.** The wider window, the grouped list, the member picker, keys 1 to 9, the narrow layout, the shared row, switch, picker and number field, the Members page and the Scaling page. Factory config loses the Scaling switch, the team cap and the idle stop, and stays one page until slice 2. The words "Team size" and "Team models" leave the page and the server's hints.
2. **Spend, How work runs, Definition.** Factory config splits into the three pages. The top bar's money opens Spend. The server's hints say Spend instead of Factory config.
3. **Member pages.** Agent shows the model and the copies as text with a link to Members. Name saves on Enter or on leaving the field. Tools and skills, Notes and Prompt move to the shared rows and controls.
4. **Records and App.** Results and Decisions log move to the shared rows, and the Kind select becomes a segmented control. Notifications and hotkeys uses the switch. The hub page gets a way into the App group.
5. **The agreed mockup.** `docs/mockup/hub-and-factory.dc.html`, the README and the acceptance notes name the new pages.

## What slice 1 changes in behaviour

- A seat's scale control has no Save button. A change is sent 600 ms after the last click or keystroke, once the fields are valid. Past Highest the server still asks first. No takes the change back.
- The Team models quick buttons are gone. The model cell opens the searchable list, which keeps the current model on top.
- Change on a seat's chat opens Members with that seat's scale control open.
- Agent keeps its model and thinking controls until slice 3.

## For the decisions log

- Decision: the settings window follows structure B. One Members table (model, thinking, copies) replaces Team models and the seat cards of Team size, and a Scaling page holds the team-wide scaling settings. Replaces the Team models page of E-4 and "Settings, Team size" in E-89. Chosen by the owner on a mock, 2026-12-22.
- Decision: in settings, switches, pickers and minus and plus apply at once, typed fields save on Enter or on leaving the field, and only Prompt keeps Save.
- Decision: a number field is a compact minus, number and plus with its unit after it in a slot of one width, so the fields of a group line up. The owner asked for the alignment and turned down a wide box with the unit inside, 2026-12-22.
- Decision: the log of every start and stop ("What changed") is not shown in the settings window. It was long and is a record, not a setting. The Lead still reads it with team_read. Chosen by the owner over a Scaling log page under Records and over a short list with Show all, 2026-12-22.
- Decision: Results and Decisions log stay in the settings window for now, under Records. Replaced on 2026-12-23: see 2026-12-23-settings-trim-design.md.
