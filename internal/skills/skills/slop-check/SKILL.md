---
name: slop-check
description: Use when asked to find or clean up junk (slop) code.
---

# Slop check

Junk is code, text or tests that can go, or be made plainer, with no loss: nothing calls it, nobody reads it, it guards nothing, or it says the same thing twice. Find it, prove it, and only then remove it. A bug is not junk: report it apart, and do not fix it inside a clean-up.

If you were asked only to find junk, change nothing.

A clean-up of the project on a rig-roll team (`junk_list`): read [clean-up.md](clean-up.md) first.

## 1. Before you look

1. Read what the project says about itself: AGENTS.md, CLAUDE.md, README, design docs, decision records and, on a rig-roll team, the decisions log (`log_search`). What someone decided on purpose is not junk, however odd it looks.
2. Find the project's check (tests, build, type check, lint) and run it. Note what already fails.
3. Leave out what is not yours to clean: vendored, generated and recorded files, lockfiles, database migrations.
4. Learn who uses the code from outside: a package others install, an HTTP or command-line API, a plugin interface, files that users keep. The package manifest and release tags tell you.

## 2. How to look

This page names no types of junk. The subject files do, each with when it is not junk: before you look, open those the project has something for (most code wants comments, errors, unused, layers, copies and tests) and the file of its language ([the table](#which-file-to-open)). Go through their types one by one.

A search hit is a place to read, not a finding. Read the code around it and its callers before you judge. What a linter or a dead-code tool lists are places to read too.

Read every file when the project is small enough; when it is not, search, and say which parts you covered.

## 3. How to prove a finding

- **"Nobody uses this"** needs a search of the whole project: source, tests, scripts, build and CI files, config, templates, docs. Search also for names put together from parts (`"handle_" + kind`, reflection, decorators, registries, names in config, class names built in a web page). Then ask who is outside: a public export, a route, a command-line flag, an environment variable, a saved file, an older copy of the program still running. If you cannot rule them out, it is a question for the owner, not a finding.
- **"This cannot happen"** needs the source of the value. A value from outside (user, network, file, database, another program, a model) earns its check.
- **"This is the same as that"** needs both read line by line. Say which stays and what differs.
- **"This test guards nothing"** is shown by breaking the code it names, in a throwaway copy, and seeing it still pass.
- **"It can go"** is shown by removing it in a throwaway copy and running the check. A passing check proves little where nothing tests that part.

Try to prove yourself wrong before you report. Write each finding as: type, file and lines, what is there, how you proved it (the search and its result), what to do (delete, merge or simplify), what could break, how sure you are.

Name only places you have read. Report no finding rather than a weak one: a short true list beats a long one.

## 4. How to remove

- One kind of clean-up at a time, each its own change, so it can be reviewed and undone alone.
- Behaviour stays the same: output, errors, messages, saved data, public names. A change of behaviour is not a clean-up; ask first.
- The check passes before and after each change. A test that fails after a removal says the thing was used: put it back and look again.
- A test goes only with the code it tests, or when another test still guards the same thing.
- **In a project without tests**, or where none reach the part, remove only what is plainly safe: a comment that repeats its line, commented-out code, a local variable or import shown as unused (and not imported for its side effect), a leftover debug print. List the rest as findings, and say in your report that nothing could confirm behaviour there.

## 5. Never junk

- Security: checks on input from outside, permission and origin checks, escaping, size limits, timeouts.
- Handling that keeps data from being lost.
- A comment that says why, or warns of a race, a lock rule, an order or a bug elsewhere.
- Licence headers, and comments a tool reads (build directives, a linter or type-checker switch with its reason).
- What the project's documents or decisions ask for.
- A feature someone may be using. Whether it is wanted is the owner's call.
- Size, naming and style alone: a long file or a name you dislike is no finding.

## Which file to open

Open only what fits the project. Each subject file gives, for every type, what it looks like, how to check it and when it is not junk. With a subject file, open the file of the language you are reading.

| File | Holds |
|---|---|
| [comments.md](comments.md) | comments and the voice of code |
| [errors.md](errors.md) | errors, guards, fallbacks, retries, sleeps |
| [unused.md](unused.md) | dead, old and unused code |
| [layers.md](layers.md) | wrappers, abstractions, state, debug output |
| [copies.md](copies.md) | copies, hand-made library code, old forms |
| [tests.md](tests.md) | tests |
| [docs.md](docs.md) | documents and stray files |
| [prompts.md](prompts.md) | text a model reads: prompts and agent files |
| [web.md](web.md) | web pages: HTML, CSS, DOM scripts |
| [go.md](go.md) | Go |
| [python.md](python.md) | Python |
| [javascript.md](javascript.md) | JavaScript and TypeScript |
