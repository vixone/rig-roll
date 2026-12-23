# rig-roll on Linux and Windows

Task T-67, Dec 21. Design and check only: no product code changed here.
Mission: `mission-vuhq.26` (the last slice), hub design §8.5, and the X1–X3
briefs in `docs/handover-to-factory.md`.

The owner asked: "how do we make rig-roll work on linux and windows, do we
make it work inside docker? or how?"

**Changed Dec 21 (owner): Docker is now the Windows path; native Windows (tasks 5–8) is dropped.** rig-roll
runs in a container with everything it needs, from the repository's
`Dockerfile` and `compose.yaml` (T-94); the README's "With Docker" says how.
Where the text below says WSL first and native Windows later, or Docker
"not the main way", this replaces it.

## 1. The short answer

- **Linux:** it works today. It builds, vets and passes `go test ./...` in a
  Linux container (arm64 checked here); left are a flaky test, the browser
  and folder opening on a machine with no desktop, and install notes.
- **Windows inside WSL:** that is Linux, so the line above applies; only
  opening the browser on the Windows side needs a small fix.
- **Windows native:** it builds and vets, and Pi runs there natively (with
  Git for Windows), but it has never run. Four things need fixing first:
  console windows, finding `mx`, the tests' fake programs, and the
  rename-based restart. WSL comes first; native Windows comes after.
- **Docker:** not the main way. The hub has to reach your project folders,
  git, Pi and its sign-in, `mx`, your browser and `playwright-cli`, and a
  container puts a wall in front of each one. Offer it later as an option,
  for a server with no desktop. It needs `--listen` and `--allow-host`.
- **How you get it:** today, build it from a clone (`go build`). Next: a
  release script that makes ready-made binaries for the six systems, and
  install notes for each in the README.

## 2. What was run, and what it said

All runs are on the owner's Mac (darwin/arm64, `go version go1.27.4`),
at commit 632900a on this branch. `go.mod` says `go 1.27` and the toolchain
in use accepts it.

### 2.1 Cross builds: no failures

```
for os in linux windows; for a in amd64 arm64:
  GOOS=$os GOARCH=$a go build ./...                 → exit 0 (all four)
  GOOS=$os GOARCH=$a go vet ./...                   → exit 0 (all four)
  GOOS=$os GOARCH=$a go test -c -o /dev/null <pkg>  → every package compiles
```

The only output was `?  rigroll/internal/pirun/fakepi [no test files]`
(and the same for `pitest` and `platform`). There is nothing to fix to
make it compile. `internal/platform` is split into `unix.go`
(`//go:build !windows`) and `windows.go`, and `syscall.SIGTERM` in
`main.go:359` exists on Windows too. When warm, the four cross vets
together take 1.3 s.

### 2.2 The Mac

`go test ./...` → all 12 packages `ok`, exit 0. `go vet ./...` → clean.

### 2.3 Linux, really run

The test was run in Docker (`golang:1.27-bookworm`, aarch64, git 2.39.5,
no Node), on a copy of the worktree:

- As root: every package `ok`, exit 0, with `internal/factory` taking 107 s.
- As a normal user, with `-v`, all packages `ok` except `internal/factory`.
  It failed once on each of two runs:
  - `TestALeadPinEndsByItself` (`scaling_test.go:298`): the test waits for
    "Stopped Builder-2: idle for 0.1 seconds." but got "Stopped Builder-1".
    Run alone 20 times, it failed **4 of 20 on Linux and 0 of 20 on the
    Mac**. This is the test's timing, not a Linux fault. `Scale()` stops
    the highest-numbered copy among those already idle for the idle wait
    (`scale.go:259-266`). Builder-2 started later, so on a slower machine
    only Builder-1 has been idle long enough.
  - `TestTheLeadClosesAndReopensATask` (`leadacts_test.go:156`): after the
    reopen, the task was already back at work ("Builder is on S-1
    (build).") before the test read the summary. This is a race in the
    test, and it did not happen again in 20 runs.
- Skipped on Linux because Node was missing: about 40 page tests
  (`page_test.go`), the two extension tests (`extension_test.go:15`), and
  `TestThePageSaysWhetherTheMissionStoreIsOn` (`web/mx_test.go:91`). With
  Node 22.19+ installed they run, just as on the Mac. Also skipped:
  `TestImportExamples`, which needs `RIGROLL_EXAMPLES`, as on the Mac.

So Linux needs no product change to pass its tests. It needs the flaky
test fixed and Node in any Linux check.

### 2.4 Windows: not run

There is no Windows machine here. Everything below on Windows comes from
reading the code and Pi's docs. One fact was checked: `GOOS=windows go
build -o dir/fakepi` writes a file named `fakepi`, without `.exe`. Go's
`exec` on Windows looks only for the names in PATHEXT (`fakepi.exe`, …),
so it cannot start that file (§3, gap W3).

## 3. Read through the code: what is Unix- or Mac-only

| Area | What the code does | Linux | Windows |
|---|---|---|---|
| Starting in the background | `platform.Detach`: `Setsid` on Unix; on Windows `CREATE_NEW_PROCESS_GROUP \| DETACHED_PROCESS` (`windows.go:18-20`), used by `up` (`main.go:242`) and the restart (`main.go:381`) | fine | **gap W1**: a detached server has no console, so every console program it starts (Pi through `pi.cmd`, node, git, go, the check) opens a console window of its own |
| Members' Pi | `pirun.Start`: `exec.Command(argv[0], …)` with `platform.Group` (`pirun.go:80-86`); `Command()` is `RIGROLL_PI` split on spaces, or `pi` (`pirun.go:27-31`) | fine | `pi` resolves to npm's `pi.cmd` through PATHEXT and runs via cmd.exe. Prompts go over stdin, so only flags pass through cmd.exe. **Gap W6**: a `RIGROLL_PI` path with a space (`C:\Users\Ann Lee\…`) is split apart |
| Stopping Pi | `Proc.Stop`: close stdin, wait, `Terminate`, wait, `Kill` (`pirun.go:225-243`) | `SIGTERM`/`SIGKILL` to the group (`unix.go:24-37`) | `Terminate` = `Kill` = `taskkill /T /F` (`windows.go:29-37`). Closing stdin comes first and is Pi's normal way to end, so the hard kill comes only after the wait. **Gap W7** (small): there is no polite step |
| Is it alive | `platform.Alive` (`main.go:129`, `stop`) | `kill(pid, 0)` | runs `tasklist` and reads "INFO:" (`windows.go:40-56`). This is English text only; it could use `OpenProcess` instead. **Gap W8** |
| Stopping the server | `rig-roll stop` posts `/api/shutdown`, then waits for `Alive` to say no (`main.go:404-426`); `signal.Notify(os.Interrupt, SIGTERM)` (`main.go:359`) | fine | fine: stop goes over HTTP, and Ctrl+C is `os.Interrupt`. SIGTERM never comes on Windows, which does no harm |
| Check command | `shell()`: `sh -c` or `cmd /C` (`check.go:41-46`) | fine | the default `go test ./... && go vet ./...` works in cmd.exe. Lines written for sh (`;`, `$VAR`, quotes) do not: document it |
| Run checks tool | `pi.exec("go", …)` in `rigroll-tools.ts:512`, no shell | fine | fine |
| Opening the browser | `OpenURL`: `open`, `rundll32 url.dll`, or `xdg-open` (`platform.go:12-21`) | **gap L2**: there is no `xdg-open` on a server with no desktop. `up` ignores the error and prints the address (`main.go:213,258`). `rig-roll open` prints it, then returns the error (`main.go:428-438`) | native: fine. **WSL, gap L3**: `xdg-open` is usually missing or opens nothing; it should use `wslview` or `explorer.exe` |
| Show the folder | `Reveal`: `open -R` on Mac, else `xdg-open <dir>` (`unix.go:45-50`); `explorer /select,` (`windows.go:59-61`) | **L2**: it fails with no desktop, and the page shows the error (`web/team.go:193`) | fine |
| Paths | `os.UserHomeDir` + `filepath.Join` everywhere: state at `~/.rig-roll` or `RIGROLL_HOME` (`hub.go:129-137`), Pi login at `~/.pi/agent/auth.json` or `PI_CODING_AGENT_DIR` (`pi.go:112-120`) | fine | fine: `%USERPROFILE%\.rig-roll`, `%USERPROFILE%\.pi\agent` |
| Finding `mx` | `MX_BIN`, then `~/.local/bin/mx`, then PATH; `runnable()` demands an exec bit (`mission.go:48-69`) | fine | **gap W2**: Windows files have no exec bit, so `MX_BIN` and `~/.local/bin/mx` are never taken, and there is no `mx.exe` name. PATH (`LookPath`) does work |
| Finding git, go, npm, playwright-cli | `exec.LookPath` (`worktree.go:63`, `update.go:146`, `pi.go:218`, `browser.go:213`) | fine | fine: PATHEXT finds `.exe` and `.cmd` |
| Pi sign-in link | symlink, else hard link (`pi.go:200-213`) | fine | without Developer Mode a symlink is refused, so the hard link is tried. A hard link fails if `~/.rig-roll` and `~/.pi` are on different drives; then the owner signs in for rig-roll. **Gap W9** (small): say so in the README |
| Writing state | `store.WriteFile`: temp file + `os.Rename` over the old one (`store.go:26-50`) | fine | rename over a file another reader has open just then (page poll, antivirus) can fail with "Access is denied". **Gap W5**: retry briefly, as Pi itself had to (`CHANGELOG`: auth.json EPERM retry) |
| Rebuild and restart | `update.swap`: keeps `.prev`, on Windows renames the running exe to `.old`, then `next.exe` → exe (`update.go:161-200`); restart = `Detach` a new `exe serve` (`main.go:378-386`) | fine | **gap W4**: never run. Renaming a running exe is allowed on Windows, but it is untested, and the `.old` file stays until the next build |
| Git worktrees | `git worktree add <project>/.rig-roll/tasks/T-n` (`worktree/task.go:30-60`); git's paths are compared with `filepath.FromSlash` + `EvalSymlinks` (`worktree.go:150-155`) | fine | short paths by themselves. A project's deep folders (`node_modules`) inside a worktree can go past 260 characters, which **gap W10** handles with `git config core.longpaths true` (documented) |
| Line endings | readers strip `\r\n` (`ofs/decode.go:71`, `prompts.go:303`, `store.go:103`, `ofs/scale.go:136`); git output is split on `\n` (`worktree.go:589`) | fine | **gap W11**: no `.gitattributes`. A clone with `core.autocrlf=true` turns `page.html`, templates and test data into CRLF. Tests that compare embedded text may fail, and `pageVersion` changes. Fix: `* text=auto eol=lf` |
| Test hub | builds `rig-roll` and `fakepi` without `.exe` (`testhub.go:130-135`); stops with `Signal(os.Interrupt)`, then `Kill` (`testhub.go:232-236`) | fine | **W3**: neither binary can be started. `Signal(Interrupt)` is not supported on Windows, so it goes straight to `Kill`, which leaves the test hub's fake members running |
| Browser tool | `playwright-cli` on PATH (`browser.go:37,213`) | works if installed | unknown: it is an npm package, so `.cmd` should be found, but it has not been tried |
| macOS-only calls | `open`, `open -R` only behind `darwin` checks. No `osascript`, `launchd`, `pkill` or `defaults` in Go code | — | — |
| Listening | `127.0.0.1:<port>` only (`main.go:394-402`). `guard` wants `Host` to be exactly that address and `Origin` to be `http://` + it (`web.go:136-151`) | fine | fine. **D1** for Docker: §6 |

## 4. Tests on each system

| Test | Linux | Windows | Why |
|---|---|---|---|
| Everything using the fake Pi (`pitest.Main`): most of `factory`, `hub`, `web`, `builder` | pass | **fail** | `pitest.go:23` builds `fakepi` without `.exe` (W3). It can also fail if the temp folder has a space (W6) |
| `mission_test.go:31,55,61,104,119`, `factory/mx_test.go:28`, `web/mx_test.go:27` | pass | **fail** | the fake `mx` is a `#!/bin/sh` script with mode 0755; Windows runs neither the script nor the mode (W2) |
| `check_test.go:15,122`, `auto_test.go:31,152` | pass | skipped | already `t.Skip` on Windows: the check lines (`true`, `false`) are sh |
| `testhub_test.go:94` | pass | **fail** | `cp -R` (also W3) |
| `ofs/import_test.go:264` (symlinks) | pass | fails without Developer Mode | `os.Symlink` needs the privilege; it should skip when Symlink fails |
| `factory/team_test.go:151` | pass | passes | it already does nothing if Symlink fails |
| Page and extension tests | skip without Node | skip without Node | Node is needed; Node 26 loads the `.ts` |
| `TestALeadPinEndsByItself`, `TestTheLeadClosesAndReopensATask` | flaky (4/20) | likely flaky | the tests' timing (§2.3) |
| `TestTheExtensionRegistersOnlyTheExtrasAsked` | fails if the shell has `RIGROLL_MX` | same | known (notes); this is not about the system |

## 5. Pi, mx and the rest on each system

- **Pi on Windows runs natively.** Pi's `docs/windows.md`: "Run Pi either as
  a native Windows process or inside Windows Subsystem for Linux (WSL).
  Native Windows uses Git Bash by default for Bash commands". The installer
  for it is `powershell -c "irm https://pi.dev/install.ps1 | iex"` (README).
  So Windows does **not** have to mean WSL. Native needs Git for Windows,
  which rig-roll needs for git anyway. Node is 22.19 or newer.
- **mx** is a Rust program (mission-stack `mx/Cargo.toml`). Its
  `scripts/build-release.sh` already knows `*-windows-msvc` and `.exe`, but
  `install.sh` has cases only for Darwin and Linux. So on Windows mx can be
  built but has no installer. rig-roll works without mx; the mission sign
  says "mx not found".
- **playwright-cli**: an npm package, so it should work on Linux and
  Windows. That is not tried; the browser tool is optional.
- **git** for Windows reports paths as `C:/…`. rig-roll already compares
  them with `FromSlash` and `EvalSymlinks`.

## 6. Docker

**Changed Dec 21 (owner): Docker is now the Windows path; native Windows (tasks 5–8) is dropped.** Built in T-94: `serve
--listen` and `--allow-host` (D1), the image, `compose.yaml` (port on the
host's 127.0.0.1 only; volumes `state`, `pi`; projects at `/projects`, a
host folder or a volume, so "same path inside" is dropped), and a
development way (`compose.dev.yaml`) where Rebuild works in the container.

**Added by T-185: tools and folders outlive the container.** The owner names
Debian packages (`RIGROLL_PACKAGES`) and a start command (`RIGROLL_SETUP`) in
`.env`. The home folder is a volume, `home`, so what members install for
themselves is kept; the image's programs come first on `PATH`, so it never
hides a newer rig-roll or Pi. A new factory's folder must be under `/projects`
(or rig-roll's checkout in the development way), and every member's prompt
says it runs in a container and what to ask the owner for.

What follows is the first reading, kept as it was.

It is not the main path. Each thing the hub reaches becomes a mount, or
something set inside the image:

- **Project folders** must be mounted **at the same path** inside as
  outside. The factory's state, the git worktree links (`.git` files hold
  absolute paths) and the "Show in folder" paths are all absolute.
- **`~/.rig-roll`** (state) and **`~/.pi/agent`** (sign-in) are mounted.
  Pi's `containerization.md` warns that mounting `~/.pi/agent` exposes
  credentials. The other way is a key in the environment
  (`ANTHROPIC_API_KEY`, …), which `envKey()` already accepts (`pi.go:166`).
- **Pi, Node, git, go** (for the check command) and **mx** go in the image.
- **The browser** stays on the host. The server must listen on `0.0.0.0`
  inside, which makes `addr` `0.0.0.0:4600`. The browser sends
  `Host: 127.0.0.1:4600`, which `guard` refuses (`web.go:136`). So this
  needs **D1**: `serve --listen <addr> --allow-host <host:port>`. The guard
  compares against the allowed host, the members' tools still call back on
  the inside address, and the documented run is
  `docker run -p 127.0.0.1:4600:4600 …`, open only to the owner's machine.
- **Build and restart** does nothing in a container (the source is not
  there), and that is right: update by pulling the image.
- **Show in folder** and **open browser** cannot work inside, so the page
  must say so (the same fix as L2).

It is worth it for one case: a Linux server with no desktop that the owner
reaches through an SSH tunnel. Even there, plain Linux plus the SSH tunnel
works without Docker. Sealing *members* in a container (brief X3) is a
separate idea: it protects the machine from members and does not make
rig-roll run anywhere new.

## 7. How people get it, and where things live

Today: clone, then `go build -o ~/.local/bin/rig-roll .` (README "Build").
No CI, no Makefile, no release script, no git remote. The module path is
`rigroll`, not a URL, so `go install <url>@latest` cannot work. `go install
.` from a clone does work.

Proposed:

1. **From a clone, every system:** `go install .`, which puts the binary in
   `$(go env GOPATH)/bin`, or the existing `go build -o`. This keeps
   "Build and restart", because the binary knows its checkout.
2. **Ready-made binaries:** a script `scripts/release.sh` (plain `go build`
   with `-trimpath -ldflags "-s -w"`, `GOOS`/`GOARCH` for darwin, linux and
   windows × amd64 and arm64, `.exe` on Windows, a `.tar.gz` or `.zip` each,
   and `SHA256SUMS`). Release binaries have no "Build and restart": their
   source folder is not found (`update.SourceDir`), and the page already
   says so. Where they get published needs the owner (§10).
3. **README:** an "Install" section per system.

| | macOS | Linux | Windows (native) | WSL |
|---|---|---|---|---|
| Binary | `~/.local/bin/rig-roll` | `~/.local/bin/rig-roll` | `%LOCALAPPDATA%\Programs\rig-roll\rig-roll.exe`, on PATH | as Linux |
| rig-roll state | `~/.rig-roll` | `~/.rig-roll` | `%USERPROFILE%\.rig-roll` | `~/.rig-roll` in the Linux home |
| Pi and sign-in | `~/.pi/agent` | `~/.pi/agent` | `%USERPROFILE%\.pi\agent` | `~/.pi/agent` in the Linux home |
| Per project | `<project>/.rig-roll/` (factory, worktrees) | same | same | keep projects in the Linux home, not `/mnt/c` (slow, and git modes) |
| Also needed | git, Node 22.19+, Pi | same | Git for Windows, Node, Pi | same as Linux |

`~/.rig-roll` stays the same on every system, as Pi does with `~/.pi`. It
is not moved to XDG folders (§10).

## 8. Keeping it working

- **In rig-roll's own check** (`go test ./... && go vet ./...`): add one
  test, `TestBuildsForEverySystem` (package `main`). It runs `go vet ./...`
  for linux and windows × amd64 and arm64, and is skipped under `-short`
  and when `go` is missing. When warm it costs about 1.3 s, and it catches a
  Unix-only call slipping into shared code. No change to the check command
  is needed.
- **Linux runs** from the Mac: `scripts/linux-test.sh` runs `go test ./...`
  in `golang:1.27-bookworm` with Node added, as in §2.3. The owner runs it
  by hand, or as a second check command.
- **CI**: there is no remote today. If the code goes to GitHub, a workflow
  runs `go test ./...` on `ubuntu-latest` and `windows-latest`, with Go
  1.27 and Node 22.
- **Cannot be tested from the Mac:** anything at run time on Windows. That
  covers console windows, `taskkill`, the `.old` swap and restart,
  `tasklist`, rename-over-open-file, `pi.cmd`, long paths, and the Windows
  `mx` and `playwright-cli`. It also covers a desktop Linux `xdg-open` and
  WSL's browser hand-off. Cross builds prove only that it compiles. Docker
  proves Linux; x86-64 Linux would need `--platform linux/amd64`
  (emulated).

## 9. Gaps

| # | Gap | Where | Size | Blocks |
|---|---|---|---|---|
| L1 | Flaky test: which idle copy stops depends on timing | `internal/factory/scaling_test.go:298`; also `leadacts_test.go:156` (reopen races the restart) | small | Linux check (4/20) |
| L2 | No desktop: `xdg-open` is missing. `open` returns an error, and "Show in folder" shows a raw error | `internal/platform/platform.go:19`, `unix.go:49`, `main.go:428-438`, `web/team.go:193` | small | Linux servers |
| L3 | WSL: the browser is not opened on the Windows side | `internal/platform/platform.go:12-21` | small | WSL |
| L4 | Page tests skip without Node; a Linux check must install Node | test setup only | small | Linux check |
| W1 | A detached server opens a console window for every program it runs | `internal/platform/windows.go:12-25` (`detachedProcess`; `Group` lacks `CREATE_NO_WINDOW`) | medium | Windows |
| W2 | `mx` lookup demands an exec bit and the name `mx` | `internal/mission/mission.go:55-69` | small | Windows |
| W3 | Fake Pi and test hub binaries lack `.exe`; tests use `sh` scripts and `cp -R` | `internal/pirun/pitest/pitest.go:23`, `internal/testhub/testhub.go:130-135,232`, `testhub_test.go:94`, `mission_test.go:31…119`, `factory/mx_test.go:28`, `web/mx_test.go:27` | medium | Windows tests (nearly all) |
| W4 | Build-and-restart swap never run on Windows | `internal/update/update.go:161-200`, `main.go:378-386` | medium | Windows rebuild |
| W5 | Rename over an open file can fail | `internal/store/store.go:43-45` | small | Windows, now and then |
| W6 | `RIGROLL_PI` split on spaces | `internal/pirun/pirun.go:27-31` | small | Windows with a space in the user name (tests, test hub) |
| W7 | No polite stop for Pi (only `taskkill /F` after stdin closes) | `internal/platform/windows.go:27-29` | small | Windows |
| W8 | `Alive` parses `tasklist`'s English output | `internal/platform/windows.go:40-56` | small | Windows in other languages |
| W9 | Sign-in hard link fails across drives | `internal/hub/pi.go:207-213` | small (README) | Windows, some setups |
| W10 | Paths over 260 characters in worktrees | `internal/worktree/task.go:30-60` (git) | small (README) | Windows, big projects |
| W11 | No `.gitattributes`; CRLF checkouts change embedded files | repository root | small | Windows clones |
| W12 | Symlink test needs a privilege | `internal/ofs/import_test.go:279` | small | Windows tests |
| D1 | Host and Origin checks fix one exact address; no `--listen` / `--allow-host` | `internal/web/web.go:136-151`, `main.go:394-402` | medium | Docker, remote use |
| P1 | No release build or install notes per system | README "Build" | small | everyone not on a Mac with Go |

## 10. Build order

Each is one task that can merge alone, with its tests. Linux comes first.

1. **Cross-build test (L4 too).** Add `TestBuildsForEverySystem` in
   `main_test.go`, plus `scripts/linux-test.sh` (Docker, with Node). README:
   one line on each. Test: the new test itself.
2. **Fix the two flaky tests (L1).** In `TestALeadPinEndsByItself`, accept
   whichever copy stops, or wait until both copies are idle before the pin
   ends. In `TestTheLeadClosesAndReopensATask`, read the reopen line from
   the item's history and not the live summary. Test: `-count=20` in the
   Linux container.
3. **No desktop, and WSL (L2, L3).** `platform.OpenURL` and `Reveal` find
   the opener first (`xdg-open`, or `wslview` / `explorer.exe` under WSL,
   found from `/proc/sys/kernel/osrelease`). If there is none, they return a
   plain error ("No desktop here: open http://… yourself"). `RevealLabel`
   returns "" when nothing can show a folder, and the page then hides the
   button. Tests: the pure choice of opener from (GOOS, WSL, what is on
   PATH), as a table.
4. **Install notes and release script (P1, W9, W10).** `scripts/release.sh`
   and a README "Install" section per system, with §7's table. It covers WSL
   (keep projects in the Linux home), `core.longpaths`, and signing in
   when the hard link fails. Test: the script builds all six into a temp
   folder (run by hand, as it is slow).
5. **Windows test portability (W3, W6, W12, W11).** Name the built binaries
   with `.exe` on Windows (`pitest`, `testhub`). Replace the `sh` fake `mx`
   with a small Go fake built like `fakepi`. Replace `cp -R` with
   `os.CopyFS`. Skip the symlink test when `os.Symlink` fails. Add
   `.gitattributes` (`* text=auto eol=lf`). `RIGROLL_PI` gets a single
   program path, with arguments in `RIGROLL_PI_ARGS`, or a path with spaces
   is quoted. Tests: the existing ones, which stay green on the Mac and
   Linux.
6. **`mx` on Windows (W2).** `runnable()` checks the exec bit only on Unix.
   It also tries `mx.exe` in `~/.local/bin` and in `MX_BIN`'s folder. Test:
   a table of names per GOOS (a pure function).
7. **Windows processes (W1, W7, W8).** Run the server with
   `CREATE_NO_WINDOW` instead of `DETACHED_PROCESS`, so children share a
   hidden console. `Terminate` sends `CTRL_BREAK_EVENT` to the group
   (`GenerateConsoleCtrlEvent`) before `taskkill /F`. `Alive` uses
   `OpenProcess` + `GetExitCodeProcess`. Tests: only on Windows (build tag),
   by starting and stopping a fake Pi. Needs a Windows run (§11).
8. **Windows store and restart (W4, W5).** Retry `os.Rename` for up to
   about 1 s on "Access is denied". Remove `<exe>.old` at start. Test:
   `update` swap tested on Windows. The retry is tested with a seam on all
   systems.
9. **CI (optional, if there is a remote).** A workflow on `ubuntu-latest`
   and `windows-latest`.
10. **Docker (T-94; D1, then brief X2).** **Changed Dec 21 (owner): Docker is now the Windows path; native Windows (tasks 5–8) is dropped.**
    Built as the README's "With Docker"; projects live at `/projects`, not
    at the same path. The first reading was: First `--listen` and
    `--allow-host` with Host and Origin tests. Then a `Dockerfile` (Pi's
    `containerization.md` image plus rig-roll) and the run command with
    `-p 127.0.0.1:4600:4600` and same-path mounts.

Tasks 1–4 make Linux and WSL ready to hand to people. Tasks 5–8 make native
Windows ready, and each needs a Windows run before it is called done.

## 11. Questions only the owner can answer

1. **Native Windows, or WSL only?** Default: WSL is the supported way now
   (tasks 1–4). Native Windows tasks 5–8 come after, when the owner has a
   Windows machine or CI to try them on.
2. **Is there a Windows machine (or a VM) to try it on, or may we use
   GitHub Actions?** Default: no CI until the code has a remote. Windows
   tasks stay "built, not tried" until one run passes.
3. **Ready-made binaries: where do they go?** (GitHub releases needs a
   remote and a public or private repo.) Default: the release script only
   writes the files into `dist/`, and nothing is published.
4. **Docker: build it at all?** Default: not now. D1 (`--listen`,
   `--allow-host`) only when someone runs rig-roll on a server.
5. **State folder on Linux: `~/.rig-roll`, or the XDG folders
   (`~/.local/state/rig-roll`)?** Default: `~/.rig-roll` everywhere, the
   same as Pi's `~/.pi`.
