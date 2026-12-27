---
name: rig-roll
description: Graphite. A quiet, dark workspace for standing teams of agents, with a thin bar of teams and views at the left, one centred column to read, and the news, your questions and the team at the right.
colors:
  bg: "#111014"
  side: "#0D0C10"
  card: "#17161B"
  ask: "#19171D"
  pop: "#1A1920"
  raised: "#1D1C22"
  tip: "#1E1C24"
  lit: "rgba(255,255,255,.07)"
  hover: "rgba(255,255,255,.05)"
  line: "rgba(255,255,255,.07)"
  line2: "rgba(255,255,255,.1)"
  edge: "rgba(255,255,255,.14)"
  edge2: "rgba(255,255,255,.26)"
  track: "#2E2C36"
  bar: "#77738A"
  ink: "#ECEAF0"
  soft: "#C2BFCA"
  mute: "#9895A3"
  dim: "#8A8699"
  accent: "#B69CFF"
  accent2: "#CDBBFF"
  you: "#EDB07A"
  go: "#6CCFBF"
  ok: "#86D99A"
  bad: "#F08A8A"
  role-lead: "#B69CFF"
  role-analyst: "#93B4F0"
  role-builder: "#6CCFBF"
  role-reviewer: "#E79BC6"
  role-tester: "#C3CC7A"
  role-designer: "#8FC4DB"
typography:
  headline:
    fontFamily: "Geist, system-ui, sans-serif"
    fontSize: "22px"
    fontWeight: 600
    letterSpacing: "-0.015em"
  title:
    fontFamily: "Geist, system-ui, sans-serif"
    fontSize: "18px"
    fontWeight: 600
  question:
    fontFamily: "Geist, system-ui, sans-serif"
    fontSize: "17px"
    fontWeight: 600
    lineHeight: 1.35
  prose:
    fontFamily: "Geist, system-ui, sans-serif"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.55
  control:
    fontFamily: "Geist, system-ui, sans-serif"
    fontSize: "13px"
    fontWeight: 500
  meta:
    fontFamily: "Geist, system-ui, sans-serif"
    fontSize: "12px"
    fontWeight: 400
  label:
    fontFamily: "Geist, system-ui, sans-serif"
    fontSize: "11px"
    fontWeight: 600
    letterSpacing: "0.06em"
  mono:
    fontFamily: "Geist Mono, ui-monospace, monospace"
    fontSize: "12px"
    fontWeight: 400
rounded:
  tag: "4px"
  row: "6px"
  control: "7px"
  card: "8px"
  group: "10px"
  window: "14px"
  round: "50%"
spacing:
  hair: "4px"
  tight: "6px"
  base: "8px"
  row: "12px"
  card: "16px"
  page: "24px"
components:
  button-main:
    backgroundColor: "{colors.ink}"
    textColor: "{colors.bg}"
    rounded: "{rounded.control}"
    height: "36px"
    padding: "0 14px"
  button-main-hover:
    backgroundColor: "#FFFFFF"
  button-plain:
    backgroundColor: "transparent"
    textColor: "{colors.ink}"
    typography: "{typography.control}"
    rounded: "{rounded.control}"
    height: "36px"
    padding: "0 14px"
  button-bad:
    backgroundColor: "transparent"
    textColor: "{colors.bad}"
    rounded: "{rounded.control}"
    height: "36px"
    padding: "0 14px"
  field:
    backgroundColor: "{colors.bg}"
    textColor: "{colors.ink}"
    rounded: "{rounded.control}"
    height: "36px"
    padding: "0 10px"
  message-box:
    backgroundColor: "{colors.card}"
    rounded: "{rounded.group}"
  message-box-floating:
    backgroundColor: "{colors.raised}"
    rounded: "14px"
  switch-on:
    backgroundColor: "{colors.accent}"
    rounded: "10px"
    width: "36px"
    height: "20px"
  switch-off:
    backgroundColor: "{colors.track}"
    rounded: "10px"
    width: "36px"
    height: "20px"
  sidebar-row:
    textColor: "{colors.soft}"
    typography: "{typography.control}"
    rounded: "{rounded.row}"
    height: "30px"
    padding: "0 8px"
  sidebar-row-current:
    backgroundColor: "{colors.lit}"
    textColor: "{colors.ink}"
  factory-card:
    backgroundColor: "{colors.card}"
    rounded: "{rounded.card}"
    padding: "10px 14px"
  decision-card:
    backgroundColor: "{colors.ask}"
    rounded: "9px"
    padding: "18px 20px"
  board-card:
    backgroundColor: "{colors.card}"
    rounded: "{rounded.card}"
    padding: "9px 10px 10px"
  settings-group:
    backgroundColor: "{colors.card}"
    rounded: "{rounded.group}"
---

# Design System: rig-roll

## Overview

**The look is called Graphite.** It is a quiet, dark workspace. A thin bar at the left holds your teams and the views, the thing you read is one column in the middle, and the right bar holds the news, your questions and the team. The page is calm while the team works. Only what waits on you takes a warm colour.

Three questions decide where a thing goes:

1. What waits on me? It is the questions in the right bar, a dot on a team's square and the tab's title; in the header when the right bar is away.
2. What is happening? The team list says who works on what.
3. What was done? The open task tells its story from the request to the merge, on one line down the page.

The page is `internal/web/page.html`. Its colours are CSS variables with the names used here (`--bg`, `--ink`, `--you`). `tokens_test.go` fails when a colour stands anywhere else, and when an ink is hard to read on a surface.

`docs/mockup/` has the mockups the owner approved: `task.html`, `chat.html`, `board.html` and `analytics.html`. Open one in a browser.

**Key characteristics:**
- Neutral graphite surfaces, close together, parted by thin lines.
- One accent, a soft violet, for links, focus and what is chosen.
- One warm colour, for what waits on you.
- Members are rings with a letter. Tasks are small round signs.
- Geist for words, Geist Mono for ids, paths, commands and figures.
- Almost no motion.

## Colors

### Surfaces, darkest first
- **Side** (#0D0C10): the left bar, the right bar and the list in Settings.
- **Bg** (#111014): the page, and the inside of a field.
- **Card** (#17161B): cards, groups of settings, a message box in the page.
- **Ask** (#19171D): a card that asks you something.
- **Pop** (#1A1920): menus and windows. **Raised** (#1D1C22) is a card that was found or picked and the box that floats under a view or in the Board's panel, **Tip** (#1E1C24) the figures over a chart.
- **Lit** and **Hover** are 7% and 5% white over any of them: the current row, and the row under the pointer.

### Lines
White at 7% (**Line**) parts rows and panes, 10% (**Line2**) goes round a box in the page, 14% (**Edge**) round a button or a field, and 26% (**Edge2**) round one under the pointer or open.

### Inks
- **Ink** (#ECEAF0): what you read. It also fills the main button, with Bg as its text.
- **Soft** (#C2BFCA): rows, buttons and secondary text.
- **Mute** (#9895A3): help, times, ids and labels.
- **Dim** (#8A8699): placeholders and key hints. **Off** (#6E6A7A) is only for what cannot be used.

### Signals
- **Accent** (#B69CFF): links, the focus ring, a switch that is on, what is chosen. **Accent2** (#CDBBFF) is a link under the pointer.
- **You** (#EDB07A): it waits on you, or something needs a look: a limit that is near, a program that is out of date, a task that cannot go on.
- **Go** (#6CCFBF): a task in progress.
- **Ok** (#86D99A): done, passed, saved, working now.
- **Bad** (#F08A8A): failed, refused, or an act that takes something away.

You, Ok and Bad each have an edge (40 to 45%) and a tint (10%).

### Roles
A role has one colour wherever it appears: its ring, its name in a chat, its part of a chart.
- **Lead** #B69CFF
- **Analyst**, Investigator and Researcher #93B4F0
- **Builder** and Fixer #6CCFBF
- **Reviewer** #E79BC6
- **Tester** #C3CC7A
- **Designer** and Writer #8FC4DB
- Any other role takes the next of #A9B9CC, #C9B79C, #A8CBA0 and #C6A9DE.

### Charts
A filled bar needs a stronger colour than a letter does, so the charts have fills of their own for the same roles: Lead #9887EF, Builder #00A888, Analyst #338CED, Reviewer #E24D8B, Tester #8F9A1C, any other #1F9BB5. A bar that stands for no role is **Bar** (#77738A). Each fill has its word beside it.

What fills a member's context has six parts. The three that every request carries are greys: Pi system prompt #BDBBD0, Tool definitions #615F72, rig-roll prompt #8E8CA4. The three that grow have a colour: Messages in #66C4BE, Its own replies #DACCF7, Tool results #816DD2. So colour shows what changes. Neighbours in the stack are checked to stay apart for every kind of colour vision.

### Rules
**You means you.** The warm colour marks what waits on the owner or needs their look. It is never decoration.

**A colour never speaks alone.** The word beside it says the same.

**A colour is a token.** Only the roles and the charts keep theirs in the script, as data.

## Typography

**Geist** (400, 500, 600) and **Geist Mono** (400, 500) ship in the binary. Sizes stay close together; weight and ink part the levels.

- **Headline** (22px, 600): the title of an open task.
- **Title** (18px, 600): a window, a Settings page.
- **Question** (17px, 600): what a card asks.
- **Prose** (14px, 1.55): what a member or you wrote.
- **Control** (13px): rows, buttons, fields, most of the page.
- **Meta** (12px): times, help, who works on what.
- **Label** (11px, 600, capitals): the heading of a list in a sidebar or of a group.
- **Mono** (11 to 13px): ids, paths, commands, branches, key hints.
- Figures in tables and charts have equal widths (`tabular-nums`).

**The page is drawn at its measures.** Every size in this document is the size on the screen at the browser's 100%: a 13px button is 13px. The scale is one value, now 1, `--scale` in `page.html`; a part of the window (`vh`, `vw`) is divided by it, a place the pointer gives goes through `pg()`, and a breakpoint is the width of the window. `scale_test.go` checks it.

**Mono means exact.** Mono is for what the owner may copy or compare. A sentence is in Geist.

## Layout

The page is made for a computer's screen. It fills the window, and each part scrolls on its own.

| Part | Width | Holds |
|---|---|---|
| Left bar | 68px | a square for each team, a plus for a new factory, Chat, Board and Analytics (Phone and Servers on All factories), and at the foot All factories and Settings |
| Header | 48px high, no line | in Chat, who you talk to and what they do; elsewhere where you are; at the right the signs, New task on the Board, Jump to a task, ⋯ and the button that folds the right bar |
| Bar | under the view, in the column | the box and, under it, one small line: at the left what is under way and next, at the right what is left of the week's limit and today's spend |
| Column | 720px, centred | the open task, a chat, and the bar's box and line |
| Right bar | 312px | in Chat and Tasks, every member and what it does, what the chosen member did and today's figures; then the news since you last looked and the cards that wait on you |
| Strip | 48px | the right bar folded, in Chat and Tasks: one ring for each member and each running copy, the Lead first |

- **The task and the chat** are one column of the same width in the middle of the page. An open task has no message box of its own; the bar's writes to the Lead, and *Board* in the header leads back. You make a task in the Lead's chat or with *New task* on the Board.
- **The header** is no bar: no line, no band of another colour, and icons without frames. What you read goes away under it, as it does behind the box. The left bar's marked square says which team it is, so the header does not. It shows what is, and ⋯ holds what you can do: to the member of the chat (Compact, Fresh start, copies, settings), then *Pause all work*, *Rebuild rig-roll* and *Full screen*. *Rebuild* stands in the header itself only with something to say: a newer version, a build, a restart that waits.
- **The left bar** is Side with a Line at its right. A team's square is 38px with its letters, never the same for two teams; the open one has an Accent line, and a warm dot says a card waits on you. With more teams than fit, only the squares scroll. A view is its icon over its word.
- **The chat alone** (`F`, or *Full screen* in ⋯) has no left bar and no right bar, only the header, the column and the box. The team's name and what waits on you then stand in the header. The other views always keep the left bar.
- **The bar** stands under the view of a team's page, never over its end, and shows no bar: no line across the view and no band of another colour. Its box floats, and in a chat or on a task's page the text runs up to the box and goes away behind its top edge; on the Board and in Analytics the view ends a little above it. The box is the only one for its member: the chat has none of its own. In a chat the box has two rows: the text, and under it what holds for the next message (the model, Auto, the member's context) with Attach and Send at the right. Under the box, on the page's own background, one small quiet line. A narrow line cuts the next task's name first, then leaves out the day the week starts over; a warning is never cut, and the line wraps for it. Box and line are one column, the same shape in every view, centred under the view; in a chat their edges are the conversation's. A window too narrow for the column is used up to 16px at each side. At 900px and less, where the page stacks, it stays at the bottom of the window.
- **The right bar** stands beside the header, the view and the bar, on Side with a Line at its left. The fold button puts it away, and while it is away the button shows how many cards wait. In Chat and Tasks it then leaves the strip at the right edge, from the top of the page to the bottom as the bar was: the header ends at its left line, and the Lead's ring stands in the header's row. The header beside the strip keeps one row, its signs and a long member name cut short with "…" when they must. Under 1024px, with three signs or more, a task's path leaves out *Board*, which the thin bar says. At 900px and less the strip starts under the header. A ring is 28px in a 38px square, the open chat's has an Accent line, a green dot says the seat works and a warm one that it waits on you. The rings under the Lead's scroll. News are plain rows; a card that waits is an ask card with its buttons sharing the width.
- **The Board** takes all the width the right bar leaves. A card opens its task in a 420px panel over the right side of the Board, beside the right bar. The panel has the same four parts on every card: the task's number and title with Open and Close, one row for who has it, the middle, and a message box at the bottom. The middle is the chat of the copy at work, or else the task's own story as a short timeline. The bar under the page does not change with the card.
- **Analytics** is at most 1240px wide: one strip of figures, then the charts and tables. One seat has its conversations at the left (248px), by day. The chosen one is a title, a ruled strip of the facts that stand out, the bars, and under a line the chosen request. Nothing there has a frame of its own but a switch and a field, and one thing takes the warm colour: the small arrow and figure of a conversation that went past the handover limit, in the list and at the fact that says when.
- **A state that needs a reason** (paused, on hold) is a chip in the header, as high as its buttons: a sign, the word and until when. A click opens a panel under it with the reason and the button that ends it. A reason is never written out in the header or on a card.
- **All factories** has a team page's left bar and right bar, and no bottom row: the week's limit and today's spend of all teams are in its header. Its header says how many teams there are and how many are at work, then one chip for all that is paused, the limit and the spend, Rebuild, *New factory* and the button that folds the right bar. The wall is cards of at least 400px, 14px apart. Only with more than six teams, when a glance is not enough, do the filters *All*, *For you*, *At work* and *Idle*, each with its count, and *Find a team* stand in a row over it. The right bar holds the cards of every team and under them the news, each with its team's name: what needs you comes first. It folds, slides and stacks at a team page's widths; there is no strip and no message box.
- **Settings** is a window of at most 1120 by 820px with a 228px list. A row has its words at the left and its control at the right edge.

Space is 4, 6, 8, 10, 12 and 14px inside things, 16px in cards and 24px at the edge of the page. A row of the switcher is 30px high, a button in the header 32px, any other control 36px, a field on a card that asks 40px. In a dense row a control is 28px.

At 1180px and less the right bar is away until its button slides it over the page, from top to bottom and so over that button, with its own Close and Escape to close it, and the strip stands in its place in Chat and Tasks. At 900px and less the page stacks, the left bar lying across the top, so that it can be used in a small window; that layout gets no design of its own.

## Depth

A surface nearer to you is a little lighter and has a thin line round it. A shadow is only for what lies over other content: a menu (`0 10px 28px`), a panel that hangs from a button (`0 12px 32px`), the Board's question (`0 16px 40px`), the Board's side panel (`-12px 0 32px`), the right bar slid over the page (`-16px 0 32px`), a card being moved on All factories (`0 16px 40px`), the figures over a chart (`0 8px 24px`) and the arrow back to the newest over a chat (`0 8px 24px`), all in **Shade**. Behind a window the page goes dark (**Veil**).

Every z-index is one of the `--z-` names in `page.html`, never a number. `layers_test.go` checks it.

## Shapes

Corners: 4px on tags and key hints, 6px on rows, 7px on controls, 8px on cards in the page, 10px on groups and a message box in the page, 14px on windows and the floating box. Lines are 1px. A dashed line marks an empty place, such as the card for a new factory.

Icons are line drawings on a 24 grid with a stroke of about 2, in the colour of the words beside them. Nothing is an emoji.

**The logo** is a ring with a violet dot off its centre: the team, and the one who steers. The browser's tab shows it on a Graphite ground (`icon` in `web.go`), a little heavier so it reads at 16px. Its address has the sum of the drawing, so a new drawing shows at once.

## Components

A row shows what is; its ⋯ menu holds what you can do. Nothing is on a row and in that row's menu.

### Rings
A member is a ring in its role's colour with its first letter, 16 to 24px. A copy adds its number (B2). A member that is off or not at work is fainter where the ring stands alone.

### Task signs
A task's state is a small round sign, always beside a word or under a heading that says it.

| Sign | Means |
|---|---|
| ring with a dot, warm | waits on you |
| half filled, teal | in progress |
| empty ring | next, in line |
| ring with a stroke | stands still |
| dashed ring | Backlog |
| green with a check | done |
| ring with a dash | ended without a merge |

### Buttons
The label says what happens.
- **Main:** Ink fill with Bg text. One in a group at most: Yes, Save, Start it, Launch.
- **Plain:** no fill, an Edge line.
- **Takes something away:** Bad line and text, no fill. A Bad tint under the pointer.
- **Icon:** 32px square with a line, and a name for screen readers.
- **Link:** Accent text. It goes somewhere or shows more.
- Focus is a 2px Accent outline, 2px outside. A button that cannot be used is at half strength.

### Sidebar rows
The rows of the switcher and Jump to a task, 30px high. A task found is a sign, the id in mono, the title cut to one line, then one short word at the end (*merge*, *reply*, *next*, *2*) or the ring of who works on it. The current row is Lit.

### The story of a task
A thin line down the left with a point for each step: the request, the criteria, who worked on it and for how long, what they said, the check, the card. A card that waits on you is the last point, filled with the warm colour. Older or finished detail folds into one line that says what is in it.

### Decision card
Ask fill and a warm line round it until it is answered. The question comes first, then what speaks for it (the criteria, the check, the changed files), then Yes, No and Other.

### Team card
A team on All factories is a card with the look of a Board card, in three parts parted by a Line. At the top the name, the state as a sign and a word, and a ⋯ menu with what can be done; under them the folder in mono, or the server and the folder. In the middle up to three tasks, a row each: id, title on up to two lines, what it asks in the warm colour (*Merge?*) or the ring of who works on it, and how long the present stage has run; then *and 2 more*, or a muted sentence when nothing is under way. A link is a line in words (*Sends work to …*, *Takes work from …*) with an arrow, Accent, warm when it has trouble. At the foot the members' rings, faint when not at work, and the figures that are not nought. The line round it is warm while the team waits on you and Bad when it cannot start. The dot on its right edge starts a link; it shows while the card is pointed at or has the focus, on every card while a link is made, and always on a touch screen.

### Message box
One box with the text on top and its controls inside at the bottom: Attach, what else applies, and the main button. In the bar under a team's page it starts one line high, with the controls beside the text. There and in the Board's panel it floats: Raised, a Line2 edge, 14px corners. Attached files are inside it, above the text. Its line turns Accent while you write in it.

### Steps
Finished steps in a row fold into one line, for example *12 steps · read 5, bash 4*. A step that runs or that failed stays in sight.

### Switch
36 by 20px in Settings and 24 by 14px in the message box. On is Accent with the knob at the right.

### Choice of a few
A row of words in one thin frame, the chosen one Lit. It is used for the period on Analytics, for the thinking level and for what a tools page shows.

### Lists to pick from
The page's own list under a button, never the browser's. Three native lists are left: *Move to* on a Board card, the ssh host when connecting a server, and the team in *Make a crew*.

## Do's and Don'ts

### Do:
- **Do** use the warm colour only for what waits on the owner or needs their look.
- **Do** give a member its role's colour everywhere it appears.
- **Do** put the state in words beside its sign.
- **Do** keep the open task and the chat in the centred column.
- **Do** fold detail into a line that says what is in it, with a number.
- **Do** use a token for every colour and a `--z-` name for every layer.
- **Do** keep a function where the owner finds it when you change the look.

### Don't:
- **Don't** put a message box inside an open task (the owner took it out twice); the bar under it writes to the Lead.
- **Don't** let a key answer a card. Keys only move around the page.
- **Don't** make Board cards draggable. *Move to* asks first.
- **Don't** use colour or shadow as decoration, or a gradient.
- **Don't** add animations. There is the pulse of a live mark, and changes of 0.15s or less. All stop for reduced motion.
- **Don't** put a sign, a key or a fact in a frame when a word in Mute says it.
- **Don't** add themes or settings for the look.
- **Don't** spend design on phone widths. Your phone talks to the team through Telegram.
- **Don't** load a font, an icon or an image from another host.
