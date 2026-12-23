# Settings window redesign

Date: 2026-12-22. Status: approved by the owner on the clickable mock (structure B), built in slices.

## Why

The settings window grew page by page. An inspection of all ten pages found the same control in two places (the Scaling switch, the team cap, the idle stop, model and thinking), three styles of on and off (green switch, checkbox, pressed button), native selects that E-2 rules out, a Save button beside most fields, and a window too narrow for the Team size cards. The owner saw two structures on a mock and picked B.

## Structure

The list on the left has four groups.

| Group | Pages |
| --- | --- |
| Member | Agent, Prompt, Tools and skills |
| Team | Members, Scaling, Spend, How work runs |
| Factory | Definition, Tidy |
| App | Notifications and hotkeys |

This is the list as built after slice 2. The approved mock had Notes in Member, Definition in Team and a Records group. Notes and Records left with 2026-12-23-settings-trim-design.md. Slice 2 added the Factory group for Definition and Tidy.

- The Member group starts with a member picker. Keys 1 to 9 pick a member while the window is open.
- Members is one table, one row per member: Member, Model, Thinking, Copies. It replaces Team models and the seat cards of Team size. A row opens one editor under it, either the model list or the seat's scale control.
- Scaling holds what applies to the whole team: the Scaling switch, the team cap, the idle stop, Tasks started at once, Tasks now, Held now and How this works. The log of every start and stop is not on the page (the owner's choice, 2026-12-22): the Lead reads it with team_read, so the owner asks the Lead.
- Factory config splits into three pages:
  - Spend has today's spend against today's limit, the spend limit and the slow-down point.
  - How work runs has the stages and Add a stage, the check command, small route, auto mode, fresh start, retro after and what the Lead may do without asking.
  - Definition has the name, the launch facts, what the team's folder asks for and rig-roll ignores, export, update and Remove factory.
- Opened from the hub page, the window shows the App group only.

## Rules for every page

1. Every control is on one page. Another page that needs the value shows it as text with a link.
2. One style of on and off: the green switch of Tools and skills. No checkboxes, no native selects.
3. Switches, pickers, segmented buttons and the minus and plus buttons apply at once. A typed field saves on Enter or when the cursor leaves it. Only Prompt keeps a Save button. Export and Update on Definition keep their buttons, because each starts an action and saves no setting.
4. A number outside its range is refused in words, and the field goes back to the saved value.
5. Alignment:
   - A page is a stack of groups. A group is a bordered panel of rows.
   - A row has its label and help on the left and its control at the right edge, so the right edges of all controls on a page form one line.
   - A number field is a compact minus, number and plus, with its unit after it (`6 copies`, `10 minutes`). The fields in one group have the same width and the units stand in a slot of one width, so the controls line up. Fresh start at is the exception. Its value is a count of tokens such as 175000, so its field is 144px wide and has no minus and plus.
   - A table has fixed column widths. A cell's control fills its column.
6. The window is `min(1120px, 100%)` wide and `min(820px, 100%)` high. The list is 228px wide.
7. Under 760px the window is one column. The list becomes one button that names the group and the page and opens the list. Rows stack, and a row with only a switch keeps the switch at the right.
8. Colours, fonts, focus rings and hotkeys stay as E-2 sets them. No animation is added.

## Slices

The owner uses each slice before the next one is built.

1. **Window, Members, Scaling.** The wider window, the grouped list, the member picker, keys 1 to 9, the narrow layout, the shared row, switch, picker and number field, the Members page and the Scaling page. Factory config loses the Scaling switch, the team cap and the idle stop, and stays one page until slice 2. The words "Team size" and "Team models" leave the page and the server's hints.
2. **Spend, How work runs, Definition.** Factory config splits into the three pages. The top bar's money opens Spend. The server's hints name the page that holds the setting instead of Factory config.
3. **Member pages.** Agent shows the model and the copies as text with a link to Members. Name saves on Enter or on leaving the field. Tools and skills, Notes and Prompt move to the shared rows and controls.
4. **Records and App.** Results and Decisions log move to the shared rows, and the Kind select becomes a segmented control. Notifications and hotkeys uses the switch. The hub page gets a way into the App group.
5. **The agreed mockup.** `docs/mockup/hub-and-factory.dc.html`, the README and the acceptance notes name the new pages.

## What slice 1 changes in behaviour

- A seat's scale control has no Save button. A change is sent 600 ms after the last click or keystroke, once the fields are valid. Past Highest the server still asks first. No takes the change back.
- The Team models quick buttons are gone. The model cell opens the searchable list, which keeps the current model on top.
- Change on a seat's chat opens Members with that seat's scale control open.
- Agent keeps its model and thinking controls until slice 3.

## What slice 2 changes in behaviour

- No field on the three pages has a Save button. A switch applies at once. A number is sent 400 ms after the last click or keystroke. Check command and Name save on Enter or when the cursor leaves the field.
- The money in the top bar is a button that opens Spend.
- Spend shows today's spend against today's limit as a bar with a mark at the slow-down point. The bar is green, amber past the slow-down point and red at the limit. If the owner raised today's limit on a card, a line says how much of it is the spend limit and how much he allowed on the card.
- Tasks started at once is on Scaling, under the team cap and the idle stop. An empty field means rig-roll decides, and the field shows "auto".
- Add a stage is one button under the list of stages. Open, it asks which stage the new one follows, which member works it, its name and what the member does there. The page sends the name of the stage to follow, such as `build`. Before, it sent the line as shown, such as `build (builder)`, and the server matches on the name.
- The launch facts on Definition have no Blueprint row, because the stages are on How work runs.
- The Source folder field of Update is 560px wide, so it shows a whole path.
- The server's hints name the page that holds the setting: "Settings, Spend", "Settings, How work runs", "Settings, Scaling" or "Settings, Definition". The README names the same pages. The mockup and the acceptance notes wait for slice 5.

## For the decisions log

- Decision: the settings window follows structure B. One Members table (model, thinking, copies) replaces Team models and the seat cards of Team size, and a Scaling page holds the team-wide scaling settings. Replaces the Team models page of E-4 and "Settings, Team size" in E-89. Chosen by the owner on a mock, 2026-12-22.
- Decision: in settings, switches, pickers and minus and plus apply at once, typed fields save on Enter or on leaving the field, and only Prompt keeps Save.
- Decision: a number field is a compact minus, number and plus with its unit after it in a slot of one width, so the fields of a group line up. The owner asked for the alignment and turned down a wide box with the unit inside, 2026-12-22.
- Decision: the log of every start and stop ("What changed") is not shown in the settings window. It was long and is a record, not a setting. The Lead still reads it with team_read. Chosen by the owner over a Scaling log page under Records and over a short list with Show all, 2026-12-22.
- Decision: Results and Decisions log stay in the settings window for now, under Records. Replaced on 2026-12-23: see 2026-12-23-settings-trim-design.md.

From slice 2. The owner approved the split into three pages. The agent chose the rest while building, and the owner has not confirmed it yet.

- Decision: Factory config is three pages. Spend has today's spend, the spend limit and the slow-down point. How work runs has the stages, Add a stage, the check command, small route, auto mode, fresh start, retro after and what the Lead may do without asking. Definition has the name, the launch facts, the Ignored list, export, update and Remove factory.
- Decision: the settings list has a Factory group with Definition and Tidy. Team keeps Members, Scaling, Spend and How work runs. Why: Definition and Tidy are about the factory on disk, what it is and what it leaves behind. With them Team would have six pages.
- Decision: Tasks started at once is a row on Scaling, not on How work runs. Why: Scaling already has the team cap, Tasks now and Held now, and every control is on one page.
- Decision: the server's hints name the page that holds the setting, one of Spend, How work runs, Scaling and Definition. Why: a hint about the check command that says Spend sends the owner to the wrong page. Replaces "the server's hints say Spend" in slice 2 of this design.
- Decision: Fresh start at is a plain number field without minus and plus, because a step of one token is no use at 175000. Export and Update keep their buttons, because each starts an action. Both are exceptions to the rules for every page.
- Decision: Add a stage is closed behind one button on How work runs. Definition has no Blueprint row, because the stages are on How work runs.
- Decision: Spend shows today's spend as a bar with a mark at the slow-down point, and a line when the owner raised today's limit on a card.
- Finding: Add a stage sent the stage's line as shown (`build (builder)`) where the server matches the stage's name (`build`). Fixed in slice 2: the page sends the name. Checked in a running hub, where the new stage landed right after build.
