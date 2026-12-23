---
name: rig-roll
description: A dark, compact control room for standing teams of agents, where only what needs you lights up.
colors:
  night: "#0B0F17"
  side-pane: "#0E131D"
  panel: "#101622"
  window: "#131A27"
  raised: "#161D2B"
  lit: "#1B2435"
  hairline: "#232C3D"
  window-edge: "#2B3548"
  control-edge: "#334056"
  open-edge: "#4A5870"
  ink: "#E6EBF4"
  ink-prose: "#D5DCE8"
  ink-soft: "#C3CCDA"
  ink-muted: "#9AA6BA"
  amber: "#FBBF24"
  amber-text: "#FCD34D"
  green: "#4ADE80"
  green-ink: "#06240F"
  red: "#F87171"
  red-text: "#FCA5A5"
  blue: "#7DB7FF"
  role-lead: "#FF8A7A"
  role-analyst: "#F5C451"
  role-builder: "#3DD6C3"
  role-reviewer: "#B4A0FF"
  role-tester: "#F9A8D4"
typography:
  headline:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "24px"
    fontWeight: 600
    letterSpacing: "-0.01em"
  title:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "20px"
    fontWeight: 600
  subtitle:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "18px"
    fontWeight: 600
  prose:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "15px"
    fontWeight: 400
    lineHeight: 1.6
  body:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "14px"
    fontWeight: 400
    lineHeight: 1.45
  control:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "13px"
    fontWeight: 500
  meta:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "12px"
    fontWeight: 400
  label:
    fontFamily: "IBM Plex Sans, system-ui, sans-serif"
    fontSize: "11px"
    fontWeight: 600
    letterSpacing: "0.08em"
  mono:
    fontFamily: "JetBrains Mono, monospace"
    fontSize: "12px"
    fontWeight: 400
rounded:
  tag: "4px"
  small: "6px"
  control: "8px"
  group: "10px"
  card: "12px"
  window: "14px"
  pill: "999px"
spacing:
  hair: "4px"
  tight: "6px"
  base: "8px"
  row: "12px"
  card: "16px"
  page: "24px"
components:
  button-primary:
    backgroundColor: "{colors.ink}"
    textColor: "{colors.night}"
    rounded: "{rounded.control}"
    height: "40px"
    padding: "0 16px"
  button-primary-hover:
    backgroundColor: "#FFFFFF"
  button-plain:
    backgroundColor: "{colors.raised}"
    textColor: "{colors.ink}"
    typography: "{typography.control}"
    rounded: "{rounded.control}"
    height: "36px"
    padding: "0 14px"
  button-plain-hover:
    backgroundColor: "{colors.lit}"
  button-yes:
    backgroundColor: "{colors.green}"
    textColor: "{colors.green-ink}"
    rounded: "{rounded.control}"
    height: "44px"
    padding: "0 20px"
  button-yes-hover:
    backgroundColor: "#6EE7A0"
  button-no:
    backgroundColor: "transparent"
    textColor: "{colors.red-text}"
    rounded: "{rounded.control}"
    height: "44px"
    padding: "0 20px"
  field:
    backgroundColor: "{colors.night}"
    textColor: "{colors.ink}"
    rounded: "{rounded.control}"
    height: "36px"
    padding: "0 10px"
  switch-on:
    backgroundColor: "{colors.green}"
    rounded: "{rounded.pill}"
    width: "44px"
    height: "26px"
  switch-off:
    backgroundColor: "{colors.night}"
    rounded: "{rounded.pill}"
    width: "44px"
    height: "26px"
  status-pill:
    typography: "{typography.meta}"
    rounded: "{rounded.pill}"
    height: "24px"
    padding: "0 9px"
  factory-card:
    backgroundColor: "{colors.panel}"
    rounded: "{rounded.card}"
    padding: "16px"
  decision-card:
    backgroundColor: "{colors.window}"
    rounded: "{rounded.card}"
    padding: "20px"
  settings-group:
    backgroundColor: "{colors.panel}"
    rounded: "{rounded.group}"
  settings-row:
    padding: "12px 16px"
  nav-item:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.ink-soft}"
    rounded: "{rounded.control}"
    height: "36px"
    padding: "0 10px"
  nav-item-current:
    backgroundColor: "{colors.lit}"
    textColor: "{colors.ink}"
---

# Design System: rig-roll

## Overview

**Creative North Star: "The Night Control Room"**

rig-roll is a quiet, dark room where only what needs you lights up. The page stays dark and even while the teams work. When a card waits on the owner, amber shows on the hub, on the factory's card and on the card itself.

The page is flat, compact and calm. Most text is 12 or 13px, so a factory's tasks, its conversation and a member's live session fit side by side. Depth comes from lighter surfaces and thin borders. Colour states a fact about the work.

The names in this file are for talking about the design. The page, `internal/web/page.html`, writes its colours, sizes and radii as literal values. Its only CSS variables are the `--z-` layers.

**Key Characteristics:**
- Dark surfaces in small steps, separated by 1px borders.
- A near-white main button.
- Amber, green, red and blue with one meaning each.
- One colour for each role, the same wherever that role appears.
- IBM Plex Sans for words, JetBrains Mono for ids, paths, commands and amounts.
- Almost no motion.

## Colors

The palette is blue-black surfaces with near-white text and four signal colours.

### Primary
- **Ink** (#E6EBF4): main text, and the fill of the main button with Night text on it.

### Secondary
The four signals.
- **Amber** (#FBBF24): it waits on you, or something holds it back. Amber Text (#FCD34D) is the lighter one for a sentence or a held state.
- **Green** (#4ADE80): yes, on, passed, saved or working now. Text on a green fill is Green Ink (#06240F). The rig-roll logo is green too.
- **Red** (#F87171): failed, refused or destructive. Red Text (#FCA5A5) is for words.
- **Blue** (#7DB7FF): links, the focus ring, open work, and a task that waits on the Lead.

### Tertiary
Role colours. Each has a 14 to 16% tint of itself for backgrounds.
- **Lead** (#FF8A7A)
- **Analyst** (#F5C451), also Investigator and Researcher.
- **Builder** (#3DD6C3), also Fixer.
- **Reviewer** (#B4A0FF)
- **Tester** (#F9A8D4)
- Designer and Writer use Blue (#7DB7FF).
- A role without a colour of its own takes the next of #93C5FD, #FDBA74, #86EFAC and #C4B5FD.

### Neutral
Surfaces, darkest first.
- **Night** (#0B0F17): the page, and the inside of every field.
- **Side Pane** (#0E131D): the panes at the sides and the row of member tabs.
- **Panel** (#101622): the top bar, factory cards, groups of settings.
- **Window** (#131A27): windows and decision cards.
- **Raised** (#161D2B): plain buttons, menus, the selected row of a list.
- **Lit** (#1B2435): hover, and the current page in the settings list.

Borders and text.
- **Hairline** (#232C3D): between panes, around cards and groups, between rows.
- **Window Edge** (#2B3548): around a window.
- **Control Edge** (#334056): around buttons and fields.
- **Open Edge** (#4A5870): around an open menu and the current item.
- **Prose Ink** (#D5DCE8): long text in a conversation.
- **Soft Ink** (#C3CCDA): secondary text and group headings.
- **Muted Ink** (#9AA6BA): help, times, ids and labels.

### Named Rules
**The Lit Signal Rule.** Amber means it waits on you or is held back. If nobody has to act and nothing is held, it is not amber. Today the page also uses amber for warnings, such as uncommitted changes in the checkout or a high token count on Analytics. Whether the rule should cover warnings is open.

**The No Decoration Rule.** Colour is never decoration. Every coloured thing states a signal or a role, and the words beside it say the same.

## Typography

**Body Font:** IBM Plex Sans (with system-ui, sans-serif)
**Label/Mono Font:** JetBrains Mono (with monospace)

Both ship in the binary, Plex in weights 400, 500 and 600 and JetBrains Mono in 400 and 500. The scale is small and tight. Weight and colour separate levels more than size does.

### Hierarchy
- **Headline** (600, 24px, -0.01em): the title of an open task. The largest text on the page.
- **Title** (600, 20px): the heading of a page or a window.
- **Subtitle** (600, 18px): the question on a decision card, and main figures in mono.
- **Prose** (400, 15px, 1.6): what a member writes to the owner.
- **Body** (400, 14px, 1.45): the default.
- **Control** (500, 13px): buttons, fields, and settings help at 400.
- **Meta** (400, 12px): summaries, times and status.
- **Label** (600, 11px, 0.08em, uppercase): the name of a group in a list. The amber line above a decision has 0.1em.
- **Mono** (400, 11 to 13px): ids, paths, commands, addresses, amounts and key hints.

### Named Rules
**The Mono Means Exact Rule.** Mono is for text the owner may copy or compare: an id, a path, a command, an amount. Sentences are in Plex.

## Layout

The page fills the window and its panes scroll on their own.

- **Hub:** the factory cards in a grid (columns of at least 300px, 14px apart), and a 372px pane at the right for templates.
- **Factory:** the top bar, the member tabs, then three panes. The task list is 320px wide, the live session is 400px, and the conversation takes the rest. The live session can fill the screen.
- **Settings:** a window of at most 1120 by 820px with a 228px list at the left.
- **Settings rows:** label and help at the left, the control at the right edge, so the controls of a page line up. Help is at most 64 characters wide.

Spacing is mostly 6, 8, 10, 12 and 14px inside things, 16px in cards and rows, and 24px at the edge of a page and between groups. Controls are 36px high. Large answers and member tabs are 44px, and controls inside dense rows are 26 to 32px.

Breakpoints:
- **1100px:** the Analytics tiles go from six columns to three.
- **900px:** the panes stack and the page scrolls as a whole.
- **760px:** Settings becomes one column, its list folds into one button, and rows stack. A row with only a switch keeps the switch at the right.

## Elevation & Depth

Depth is tonal. A surface nearer the reader is one step lighter and has a 1px border. Shadows are for things that float over the page. A window has no shadow: the page behind it goes dark (rgba(4, 7, 12, 0.84)).

### Shadow Vocabulary
- **Menu** (`box-shadow: 0 10px 28px rgba(0,0,0,.5)`): the list under a picker.
- **Pop-up** (`box-shadow: 0 12px 32px rgba(0,0,0,.45)`): panels that hang from a button.
- **Tooltip** (`box-shadow: 0 8px 24px rgba(0,0,0,.5)`): the figures over a chart.
- **Question** (`box-shadow: 0 16px 40px rgba(0,0,0,.55)`): the question the Board asks before a move.
- **Side panel** (`box-shadow: -12px 0 32px rgba(0,0,0,.5)`): the task that opens over the Board.
- **Board card** (`box-shadow: 0 1px 2px rgba(0,0,0,.35)`): the one resting shadow, on cards that can be dragged.

### Named Rules
**The Floating Rule.** A thing gets a shadow when it covers other content. Cards, groups and panes that sit in the page have a border instead. The Board card is the exception.

**The Named Layer Rule.** Every z-index is one of the `--z-` names in `page.html`, never a number. `layers_test.go` checks it.

## Shapes

Corners grow with the size of the thing: 4px on tags and key hints, 6px on small buttons, 8px on controls, 10px on groups, 12px on cards and 14px on windows. Pills (999px) are for status and for the switch.

Borders are 1px and solid. A dashed border marks an empty place, such as the one for a new factory or for a tool just removed. Small squares with 2 or 3px corners stand for a member, and round dots stand for a status. Icons are line drawings with a stroke of about 2 on a 24 grid, in the colour of the text beside them.

## Components

### Buttons
Compact and plain. The label says what happens.
- **Shape:** 8px corners, 36px high, 40px for the main action of a page and 44px for an answer.
- **Main:** Ink fill with Night text, weight 600. White on hover.
- **Plain:** Raised fill, Control Edge border, weight 500. Lit on hover.
- **Yes:** Green fill with Green Ink text, weight 600.
- **No and destructive:** a Red border with Red Text and no fill. A light red tint on hover.
- **Merge anyway:** the one button with a red fill. It confirms a merge whose check failed.
- **Focus:** a 2px Blue outline, 2px outside the edge, on every control.
- **Disabled:** 55% opacity.

### Status pills
Small and always in words.
- **Style:** the signal colour as text on a 12 to 14% tint of it, fully round.
- **On the hub:** 24px high with a 7px dot. Waiting on you is Amber, Working is Green, Idle is Muted Ink.
- **In a list:** 11px text without a dot. Open is Blue, Waiting on you is Amber, Done is Muted Ink.

### Cards
- **Factory card:** Panel fill, Hairline border, 12px corners, 16px padding, at least 172px high. The border turns amber when a card waits on the owner and red when the factory cannot start.
- **Decision card:** Window fill, 12px corners, 20px padding. The border is amber until it is answered, then Hairline. It has an uppercase amber line, the question at 18px, then Yes, No and Other.
- **Board card:** 8px corners and tight padding (8px 10px 9px). The border is amber when the card waits on the owner and Blue when it is open.

### Fields
Darker than what they sit on, so they read as a place to type.
- **Style:** Night fill, Control Edge border, 8px corners, 36px high.
- **Error:** a number field turns its border Red. The page says in words what was refused.
- **Number field:** minus, number, plus, then the unit. The browser's own spinner is hidden.
- **Picker:** the page's own list under a button, in place of a native select. The open one has an Open Edge border.

### Switch
The one control for on and off in Settings. It is 44 by 26px with a 20px knob. On is Green with a Green Ink knob at the right. Off is Night with a Muted Ink knob at the left.

### Settings group
A bordered Panel of rows with a Hairline between them. A 13px Soft Ink heading stands above it, with an optional line of help.

### Navigation
- **Top bar:** Panel fill, with the way back to the hub, the factory's name as a switcher, the status, the spend and the settings.
- **Member tabs:** 44px high, each with the member's square, name, status and number key. The selected one has the role's colour as border and text on its tint.
- **Settings list:** 36px items under uppercase group names. The current one is Lit with an Open Edge border.

### Live mark
A dot or square that pulses while a member works (1.6s, down to 35% opacity). It stops when the computer asks for reduced motion.

## Do's and Don'ts

### Do:
- **Do** use Amber (#FBBF24) only for what waits on the owner or is held back.
- **Do** give a role its own colour everywhere it appears: tab, name, square and tint.
- **Do** put the state in words beside its colour.
- **Do** use the main button (#E6EBF4 on #0B0F17) for the action that finishes the job, such as Save or Launch.
- **Do** keep a control 36px high with 8px corners unless it sits in a dense row or answers a card.
- **Do** use the green switch for on and off in Settings.
- **Do** keep the 2px Blue (#7DB7FF) focus outline on every control.
- **Do** use a `--z-` layer name for every z-index.

### Don't:
- **Don't** use colour as decoration.
- **Don't** add animations. The page has the live mark's pulse and small transitions of 0.15s or less: the hover fades, the link dot that grows and the arrow that turns on Analytics. For reduced motion the pulse, the button fades and the arrow stop. The Board card's fade and the link dot do not yet.
- **Don't** add themes or preferences for the look.
- **Don't** add nav bars.
- **Don't** use a native select. One is left, on Board cards ("Move to another lane"), and it is to be replaced.
- **Don't** put a shadow on something that does not float.
- **Don't** load a font, an icon or an image from another host.
