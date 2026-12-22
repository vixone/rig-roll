# How rig-roll differs from the Open Factory Spec (audit, T-108)

Dec 22, 2026. The owner asked whether rig-roll really implements and
enforces the Open Factory Spec, where it differs, why, and what should
change. This document answers from evidence only and changes no code.
Decisions E-6 (keep the spec as the format for templates, import and
export), E-87 (the owner's five wanted changes) and E-88 (the spec is the
guideline for the folder; rig-roll's extras stay) frame it.

**How to read the evidence.**
- Upstream files are in the spec clone at `/Users/iamvix/sandbox/ofs`
  (named as `SPEC.md §n`, `docs/x.md`, `schemas/x.schema.json`).
- rig-roll files are named by package: `ofs/` is `internal/ofs/`, `fac/` is
  `internal/factory/`, `hub/` is `internal/hub/`, `web/` is `internal/web/`.
  The team folder in the repository is written `/factory/`.
- Line numbers are at hub commit `3c503bb`. Tasks T-100, T-106 and T-107
  change `fac/engine.go`, `fac/lanes.go` and `fac/leadfree.go`, so those
  rows also name the function.

**Summary.**
- rig-roll reads only `"0.1"`; upstream is at `"0.2.0"`. rig-roll's own five
  folders fail upstream's schemas on `schemaVersion` alone. With that one
  line changed they pass unchanged (§4).
- v0.2.0's new fields (`hooks`, `extends`, `imports`, `params`, `staffing`,
  `agentDefaults`) are about sharing components and running hooks. None
  covers copies per role, the small route, auto mode, the check, the merge
  card or the model fallback. rig-roll's extras already sit under
  `x-rig-roll`, as `SPEC.md §1` asks.
- Opening a v0.2.0 folder today is not honest in three ways:
  - Strict `hooks` are dropped at import with one "left out" line, and the
    team runs without them. `SPEC.md §4` "Unsupported capability" says the
    run MUST be rejected.
  - `x-rig-roll` itself is dropped when a v0.2.0 folder is imported (§4,
    probe). A team exported as 0.2.0 would lose its own settings on
    re-import.
  - 12 of the 22 Warp examples import, register, and then cannot start
    (no blueprint, or nested stages).
- Everything rig-roll does on top of the blueprint is kept (E-88). Two of
  those switches, small route and auto mode, live only in `state.json`, so
  an exported team does not carry them (§3). Verdict routing is already in
  the folder as `x-rig-roll.leadRoutes`, but only when it is set to `ask`.
- The Workmill leftovers in `ofs/plan.go` and `ofs/validate.go` are unused
  outside `internal/ofs` and untested. One part of them still matters: a
  worker with an odd `x-workmill` value makes rig-roll refuse the folder
  (`ofs/validate.go:99-160`).

## 1. Sources

| Source | Where | Commit | Version |
| --- | --- | --- | --- |
| Open Factory Spec | clone at `/Users/iamvix/sandbox/ofs` (read only) | `131a6e04ef01c287967a0470a55a9cf48b05b907`, Dec 18 2026, "Sync schemas and spec for hosting your own shared Factory components (#13)" | `schemaVersion: "0.2.0"` (`SPEC.md` title; `schemas/factory.schema.json` `schemaVersion.const`) |
| Warp factory examples | `git clone https://github.com/warpdotdev/warp-factory-examples` into `/tmp/t108` | `440328101400d7a1b31436c2c2742d6b96fa9f54`, Dec 18 2026, "Bump pillow (#45)" | every folder `schemaVersion: v1alpha1`, Warp's own dialect. The README says it is "not directly interchangeable" with the spec. |
| rig-roll's vendored schemas | `ofs/schemas/` (`SOURCE.md`) | `a2e08ab586c0c962b19a74cec89781c8bd6f88fa` | `"0.1"` |

Upstream history between them (`git log` in the clone): `a2e08ab` (v0.1) →
`cc7327b` "Define portable hooks in Open Factory Spec v0.2.0" → `b1eb020`
"Specify Warp hosted shared factory components" → `131a6e0`.

No web tool was needed: the spec clone was on disk and the examples
repository was cloned with `git`. `web_enable` was not tried.

`SPEC.md §1` says a v0.2.0 tree MUST declare `"0.2.0"` and tools MUST select
the schema for the declared version. `schemas/factory.schema.json` fixes
`schemaVersion` to `const: "0.2.0"`, so upstream's schemas refuse every
other version.

### 1.1 What changed, schema by schema, since a2e08ab

Found by `diff` of each `schemas/*.json` in the clone against
`ofs/schemas/*`, and by a script that lists every property path of each
schema.

| Schema | Change |
| --- | --- |
| `automation.schema.json` | Title says 0.2.0. New `extends` (shared automation). `triggers` is no longer required at the top. It is required only when there is no `extends` (new `if/then`). `worker` may be a shared worker reference `<alias>/<name>`. |
| `benchmark-suite.schema.json` | Title only. |
| `benchmark-task.schema.json` | Title only. |
| `webhook.schema.json` | Title only. |
| `worker.schema.json` | Title. New `extends` (`sharedWorkerRef`), `params` (`promptParam` per name) and `hooks`. New `dependentRequired: params → extends`. |
| `runner.schema.json` | Title. New `extends`. The platform rules (Linux needs `dockerImage`, no `mac`, and the rest) now apply only when there is no `extends`. The rules themselves are the same. |
| `scorer.schema.json` | Title. New `extends`. `labels` and `passingScore` are required only without `extends`. The "exactly one of workers, stages, scopeMode" rule became `allOf`: one target without `extends`, and never two with it. `workers` may name shared workers. |
| `common.schema.json` | New `$defs`: `hookSource`, `hooks`, `promptParam`, `sharedBlueprintRef`, `sharedComponentExtends`, `sharedComponentName`, `sharedImportRef`, `sharedPlainName`, `sharedSettingsImportRef`, `sharedSettingsSourceRef`, `sharedSourceRef`, `sharedWorkerName`, `sharedWorkerRef`. Changed descriptions: `modelDefault`/`modelOverride` (may be `router:<alias>/<name>`), `runnerRef` (may be `<alias>/<name>`), `workerRole` (omission inherits from a shared worker). |
| `factory.schema.json` | `schemaVersion` `const "0.1"` → `"0.2.0"`. `required` lost `workerDefaults`. New `anyOf` needs one of `workerDefaults`, `agentDefaults`, `extends`, and `not` forbids both defaults. New top-level `hooks`, `extends` and `agentDefaults` (deprecated alias). `workerDefaults` moved to `$defs/workerDefaults`: it gained `hooks`, and `model`/`harness` went from "exactly one" (`modelXorHarnessRequired`) to "at most one" (`modelXorHarnessOptional`). `blueprint` gained `extends`, `params`, `staffing`, `workers` and `gateOverrides` (with `extends`, no `worker`/`start`/`stages`). `blueprintStage` no longer requires `worker` and gained the same five import fields. New `$defs` `blueprintImportGateOverrides`, `blueprintImportParams`, `blueprintImportStaffing`, `blueprintImportWorkers`. |
| `component-exports.schema.json` | **New.** `warp-factory-component-exports.yaml` in a shared-source directory: `schemaVersion` (required), `displayName`, `bundles` (per kind lists). |
| `import.schema.json` | **New.** `imports/<alias>.yaml`: `source` (required; string or `{owner, repo, codeForge, ref}`), `path`, `bundles`, per-kind selectors `{include, exclude}`. |
| `settings.schema.json` | **New.** `settings/<name>.yaml` in a shared-source directory: the shareable top-level fields of `factory.yaml`, never both defaults. |

Property counts (paths, `$defs` included): automation 18 (was 17), benchmark
suite 18, benchmark task 9, common 34 (was 21), component-exports 11 (new),
factory 71 (was 54), import 19 (new), runner 22 (was 21), scorer 17 (was
16), settings 11 (new), webhook 5, worker 13 (was 10). Total 248.

## 2. Spec to rig-roll

What rig-roll does with each item, in five words:
- **Checked**: checked when the folder loads, by the vendored 0.1 schema
  (`ofs/decode.go:128-136`) or by code.
- **Run**: the engine acts on it.
- **Ignored**: read and shape-checked, but nothing acts on it.
- **Refused**: a folder that has it does not load.
- **Left out**: Import drops it and lists it in its report.

How Import works (`ofs/import.go`):
- A `"0.1"` folder that loads is copied byte for byte (`import.go:105-112`).
  Nothing is left out.
- A `"0.2.0"` or `"v1alpha1"` folder, or a `"0.1"` folder that does not load,
  goes through the converter (`import.go:114-126`). The converter keeps only
  these: name, description, repository owner/name, a plain
  `workerDefaults.model`, the workers' `description`/`workerRole`/`model`
  and body, and the blueprint (stages, prompts with files inlined, gates and
  edges).
- Everything else is "left out" (`import.go:181-182` `dropField`,
  `import.go:276`, `import.go:758` `dropUnusedFiles`).
- The report is shown once: a toast on the page (`web/page.html:876`) or
  "Left out:" lines from the command line. It is not kept anywhere.

"Ignored" items that the loader notes as advisories (`ofs/plan.go:215-247`,
`ofs/resources.go:9-43`, `ofs/ofs.go:188-190`) reach nobody. Only the unused
`Plan()` reads them (§3, row 47).

### 2.1 Properties of every upstream schema

#### `schemas/factory.schema.json` (71)

| # | Property | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| 1 | `schemaVersion` | Checked: only `"0.1"` loads; `"0.2.0"` refused. Import rewrites it to `"0.1"`. | `ofs/validate.go:26-28`; `ofs/import.go:88-96`, `:152` |
| 2 | `name` | Run: the template's name in the hub; kept at import. | `hub/hub.go:179`; `ofs/import.go:152-158` |
| 3 | `description` | Run: template blurb and the builder's proposal; kept at import. | `hub/hub.go:179`; `builder/propose.go:102`; `ofs/import.go:159-161` |
| 4 | `codeForges` | Checked (multi-forge rule), else ignored. Left out. | `ofs/validate.go:184-199`; `ofs/import.go:687` |
| 5 | `repositories` | Checked (`requiredRepos` must match). Otherwise ignored: rig-roll works in the project folder. Import keeps owner/name and writes `any/any` when empty. | `ofs/validate.go:182-225`; `ofs/import.go:282-316` |
| 6 | `repositories.owner` | Checked, ignored. Kept at import. | same |
| 7 | `repositories.name` | Checked, ignored. Kept at import. | same |
| 8 | `repositories.codeForge` | Checked (multi-forge). Left out. | `ofs/validate.go:192-199`; `ofs/import.go:305-306` |
| 9 | `repositories.deferred` | Ignored. Left out. | `ofs/import.go:293-295`, `:305-306` |
| 10 | `secrets` | Ignored (unseen advisory). Left out. | `ofs/plan.go:231`; `ofs/import.go:683` |
| 11 | `mcpServers` | Ignored (unseen advisory). Left out. | `ofs/plan.go:231`; `ofs/import.go:684` |
| 12 | `hooks` | Refused at load (not in 0.1). **Left out at import, and the team runs without them.** | probe §4.3; `ofs/import.go:689` |
| 13 | `networkPolicy` | Ignored (unseen advisory). Left out. | `ofs/plan.go:231`; `ofs/import.go:685` |
| 14 | `cloudProviders` | Ignored (unseen advisory). Left out. | `ofs/plan.go:231`; `ofs/import.go:686` |
| 15 | `integrations` | Ignored (unseen advisory). Left out. | `ofs/plan.go:231`; `ofs/import.go:682` |
| 16 | `integrations.type` | Ignored. Left out (named in the line). | `ofs/import.go:696-718` `dropField`, `:720` `summarize` |
| 17 | `extends` | Refused at load. Left out ("Shared settings (extends)"), not resolved. | probe §4.3; `ofs/import.go:690` |
| 18 | `workerDefaults` | Checked (0.1 requires it). Import keeps a plain `model` only and writes `included` when none. | `ofs/import.go:318-344` |
| 19 | `agentDefaults` | Refused at load. Import reads it as `workerDefaults` (model only). | `ofs/import.go:319-322` |
| 20 | `scorerDefaults` | Ignored (unseen advisory). Left out. | `ofs/plan.go:232-234`; `ofs/import.go:688` |
| 21 | `scorerDefaults.model` | Ignored. Left out. | — |
| 22 | `scorerDefaults.runner` | Checked (runner file must exist), ignored. Left out. | `ofs/validate.go:71` |
| 23 | `scorerDefaults.secrets` | Ignored. Left out. | `ofs/plan.go:233` |
| 24 | `scorerDefaults.mcpServers` | Ignored. Left out. | `ofs/plan.go:233` |
| 25 | `blueprint` | Checked and run. A folder without one is refused when the team opens. | `ofs/validate.go:73-75`; `fac/factory.go:399-402` `checkRunnable` |
| 26 | `$defs/workerDefaults.model` | Ignored: a member's model comes from `state.json`, the tier, or the hub's default. | `fac/factory.go:125`; `hub/hub.go:50-53`; nothing in `fac/` reads `Front["model"]` |
| 27 | `$defs/workerDefaults.harness` | Ignored (only the unused `Harness()` reads it). Left out. | `ofs/plan.go:25-52` |
| 28 | `$defs/workerDefaults.runner` | Checked (file exists), ignored. Left out. | `ofs/validate.go:70` |
| 29 | `$defs/workerDefaults.secrets` | Ignored (unseen advisory). Left out. | `ofs/plan.go:233` |
| 30 | `$defs/workerDefaults.mcpServers` | Ignored (unseen advisory). Left out. | `ofs/plan.go:233` |
| 31 | `$defs/workerDefaults.hooks` | Refused at load. Left out at import. | probe §4.3 |
| 32 | `$defs/cloudProviders.gcp` | Ignored. Left out. | `ofs/import.go:686` |
| 33 | `…gcp.projectNumber` | Ignored. Left out. | same |
| 34 | `…gcp.serviceAccountEmail` | Ignored. Left out. | same |
| 35 | `…gcp.workloadIdentityFederationPoolId` | Ignored. Left out. | same |
| 36 | `…gcp.workloadIdentityFederationProviderId` | Ignored. Left out. | same |
| 37 | `$defs/cloudProviders.aws` | Ignored. Left out. | same |
| 38 | `…aws.roleArn` | Ignored. Left out. | same |
| 39 | `$defs/blueprint.extends` | Refused at load. Import leaves out the whole blueprint ("extends a shared blueprint … rig-roll cannot fetch"). | `ofs/import.go:348-351` |
| 40 | `$defs/blueprint.params` | Refused at load. Left out: with `extends` the whole blueprint goes; without it, "Blueprint settings … were left out". | `ofs/import.go:348-351`, `:361-371` |
| 41 | `$defs/blueprint.staffing` | Refused at load. Left out. | same |
| 42 | `$defs/blueprint.workers` | Refused at load. Left out. | same |
| 43 | `$defs/blueprint.gateOverrides` | Refused at load. Left out. | same |
| 44 | `$defs/blueprint.worker` | Checked (must be the foreman). Run: the foreman is the Lead who routes, reports and answers. | `ofs/validate.go:228-232`; `fac/factory.go:435` |
| 45 | `$defs/blueprint.start` | Checked and run: one plain edge is taken directly; otherwise the Lead chooses. | `ofs/validate.go:259`, `:316`; `fac/engine.go:580-625` (`step`, case `start`) |
| 46 | `$defs/blueprint.stages` | Checked and run. | `ofs/validate.go:258-305`; `fac/engine.go:627` (case `work`) |
| 47 | `$defs/blueprintImportGateOverrides.<stage>.<gate>.when` | Refused at load. Left out. | as 39 |
| 48 | `…gateOverrides.<stage>.<gate>.prompt` | Refused at load. Left out. | as 39 |
| 49 | `…gateOverrides.<stage>.<gate>.outputs` | Refused at load. Left out. | as 39 |
| 50 | `$defs/blueprintStart.to` | Checked (not `end`, a sibling). Run. | `ofs/validate.go:306-316`; `fac/engine.go:580-625` |
| 51 | `$defs/blueprintEdges.stage` | Checked (sibling or `end`). Run. | `ofs/validate.go:311-312`; `fac/engine.go:1238` `goTo` |
| 52 | `$defs/blueprintEdges.when` | Run: the Lead judges the conditions and ends with `NEXT:`. At the review stage rig-roll picks the edge from the Reviewer's `VERDICT` line instead (see §3). | `fac/engine.go:948` `askLeadRoute`, `:937` `verdictRoute`; `fac/leadfree.go:21-57` |
| 53 | `$defs/blueprintGate.when` | Run: the Lead says whether the gate applies (`ASK: yes/no`). In auto mode the gate is skipped. | `fac/prompts.go:266-291` `gatePrompt`; `fac/engine.go:816-834` |
| 54 | `$defs/blueprintGate.prompt` | Run: the Lead writes the owner's question from it. | `fac/prompts.go:266-291` |
| 55 | `$defs/blueprintGate.outputs` | Ignored: read into `ofs.Gate.Outputs`, used nowhere. The owner answers Yes, No or Other. | `ofs/validate.go:292`; no use in `fac/` |
| 56 | `$defs/blueprintStage.displayName` | Ignored (kept at import). | `ofs/validate.go:276`; `ofs/import.go:422-426` |
| 57 | `$defs/blueprintStage.description` | Ignored (kept at import). | same |
| 58 | `$defs/blueprintStage.worker` | Checked (worker exists). Run: a copy of that role works the stage. | `ofs/validate.go:280`; `fac/engine.go:431` `memberFor` |
| 59 | `$defs/blueprintStage.extends` | Refused at load. Import leaves out the whole blueprint. | `ofs/import.go:353-356` `findExtends` |
| 60 | `$defs/blueprintStage.params` | Refused at load. Left out. | as 59 |
| 61 | `$defs/blueprintStage.staffing` | Refused at load. Left out. | as 59 |
| 62 | `$defs/blueprintStage.workers` | Refused at load. Left out. | as 59 |
| 63 | `$defs/blueprintStage.gateOverrides` | Refused at load. Left out. | as 59 |
| 64 | `$defs/blueprintStage.inputs` | Ignored (kept at import). Members get the previous hand-over instead. | `ofs/import.go:433-437`; `fac/prompts.go:223` |
| 65 | `$defs/blueprintStage.outputs` | Ignored (kept at import). | same |
| 66 | `$defs/blueprintStage.prompt` | Checked and run: the stage brief. | `ofs/validate.go:281`; `fac/prompts.go:223` `stagePrompt` |
| 67 | `$defs/blueprintStage.prompt.file` | Checked (inside the root, a regular UTF-8 file). Run. Import inlines it. | `ofs/validate.go:358-388`; `ofs/import.go:523-553` |
| 68 | `$defs/blueprintStage.gates` | Checked (order kept). Run. | `ofs/validate.go:285-294`; `fac/engine.go:776` (case `gates`) |
| 69 | `$defs/blueprintStage.to` | Checked and run. | `ofs/validate.go:306-342`; `fac/engine.go:890` (case `route`) |
| 70 | `$defs/blueprintStage.start` (nested scope) | Checked, then refused when the team opens. | `ofs/validate.go:295-304`; `fac/factory.go:403-406` |
| 71 | `$defs/blueprintStage.stages` (nested scope) | Checked, then refused when the team opens. | same |

#### `schemas/common.schema.json` (34)

| # | Property | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| 72 | `$defs/sharedSourceRef.source` | Refused at load (no `extends` in 0.1). Left out. | probe §4.3 |
| 73 | `$defs/sharedSourceRef.path` | Same. | same |
| 74 | `$defs/sharedSourceRef.name` | Same. | same |
| 75 | `$defs/sharedSettingsSourceRef.source` | Refused at load. Left out. | same |
| 76 | `$defs/sharedSettingsSourceRef.path` | Same. | same |
| 77 | `$defs/sharedSettingsSourceRef.name` | Same. | same |
| 78 | `$defs/promptParam.text` | Refused at load (`params`). Left out. | same |
| 79 | `$defs/mcpServerEntry.command` | Ignored (unseen advisory). Left out. | `ofs/plan.go:231-238` |
| 80 | `$defs/mcpServerEntry.args` | Same. | same |
| 81 | `$defs/mcpServerEntry.env` | Same. | same |
| 82 | `$defs/mcpServerEntry.url` | Same. | same |
| 83 | `$defs/mcpServerEntry.headers` | Same. | same |
| 84 | `$defs/networkPolicy.allowedHosts` | Ignored. Left out. | same |
| 85 | `$defs/networkPolicy.deniedHosts` | Ignored. Left out. | same |
| 86 | `$defs/harnessAuth.source` | Ignored. Left out ("rig-roll runs every worker with Pi"). | `ofs/import.go:276` |
| 87 | `$defs/harnessAuth.secretName` | Same. | same |
| 88 | `$defs/harnessCommon.type` | Ignored. Left out. | same |
| 89 | `$defs/harnessCommon.model` | Ignored. Left out. | same |
| 90 | `$defs/harnessCommon.reasoningLevel` | Ignored. Thinking is set per member in `state.json`. Left out. | `fac/factory.go:126` |
| 91 | `$defs/harnessCommon.auth` | Ignored. Left out. | `ofs/import.go:276` |
| 92 | `$defs/harnessDefault.type` | Ignored. Left out ("Worker defaults … were left out"). | `ofs/import.go:325-339` |
| 93 | `$defs/harnessDefault.model` | Same. | same |
| 94 | `$defs/harnessDefault.reasoningLevel` | Same. | same |
| 95 | `$defs/harnessOverride.type` | Ignored. Left out. | `ofs/import.go:276` |
| 96 | `$defs/harnessOverride.model` | Same. | same |
| 97 | `$defs/requiredRepos.owner` | Checked (must match `repositories`). Not prepared. Left out. | `ofs/validate.go:206-224` |
| 98 | `$defs/requiredRepos.name` | Same. | same |
| 99 | `$defs/requiredRepos.codeForge` | Checked (needed when ambiguous). Left out. | `ofs/validate.go:216-221` |
| 100 | `$defs/hookSource.format` | Refused at load. Left out. | probe §4.3 |
| 101 | `$defs/hookSource.path` | Same. | same |
| 102 | `$defs/hookSource.repository` | Same. | same |
| 103 | `$defs/hookSource.strict` | Same. A strict source is dropped too. | same |
| 104 | `$defs/hookSource.onAsk` | Same. | same |
| 105 | `$defs/hookSource.allowDeferred` | Same. | same |

#### `schemas/worker.schema.json` (13)

| # | Property | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| 106 | `extends` | Refused at load. Import keeps the local prompt and says the shared worker "cannot be fetched". | `ofs/import.go:268-270` |
| 107 | `params` | Refused at load. Left out. | `ofs/import.go:271-276` |
| 108 | `description` | Ignored (kept at import). | `ofs/import.go:264-267` |
| 109 | `workerRole` | Checked (exactly one foreman). Run: it picks the implement stage (small route), the review stage (check before review, verdict routing) and the task's lane. | `ofs/validate.go:34-55`; `fac/quality.go:17`; `fac/conflict.go:68`; `fac/lanes.go:105-126` |
| 110 | `spawnableBy` | Checked (names exist; none with a blueprint). Ignored: rig-roll does not spawn child runs. | `ofs/validate.go:57-67` |
| 111 | `model` | Ignored (kept at import, never read). | `ofs/import.go:258-263` |
| 112 | `harness` | Ignored. Left out. | `ofs/import.go:276` |
| 113 | `runner` | Checked (file exists). Ignored. Left out. | `ofs/validate.go:68` |
| 114 | `secrets` | Ignored (unseen advisory). Left out. | `ofs/plan.go:237` |
| 115 | `mcpServers` | Same. | same |
| 116 | `requiredRepos` | Checked (matches `repositories`). Not prepared. Left out. | `ofs/validate.go:206-224` |
| 117 | `hooks` | Refused at load. **Left out at import, and the worker runs without them.** | probe §4.3 |
| 118 | `networkPolicy` | Ignored (unseen advisory). Left out. | `ofs/plan.go:237` |

#### `schemas/automation.schema.json` (18)

An automation is never run: no trigger fires anything in rig-roll. A 0.1
folder keeps the file. The converter leaves the folder out
(`ofs/import.go:746-757`).

| # | Property | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| 119 | `extends` | Refused at load (the 0.1 schema has no `extends`). Left out. | `ofs/schemas/automation.schema.json` |
| 120 | `displayName` | Ignored. Left out. | `ofs/resources.go:14-18` |
| 121 | `enabled` | Ignored. Left out. | same |
| 122 | `worker` | Checked (worker exists). Ignored. Left out. | `ofs/resources.go:48` |
| 123 | `stage` | Checked (stage exists; no per-run overrides). Ignored. Left out. | `ofs/resources.go:49-57` |
| 124 | `model` | Ignored. Left out. | — |
| 125 | `harness` | Ignored. Left out. | — |
| 126 | `runner` | Checked (file exists). Ignored. Left out. | `ofs/resources.go:50` |
| 127 | `secrets` | Ignored (unseen advisory). Left out. | `ofs/plan.go:237` |
| 128 | `mcpServers` | Same. | same |
| 129 | `requiredRepos` | Checked (matches). Ignored. Left out. | `ofs/validate.go:206` |
| 130 | `triggers` | Checked (schema). Never fired. Left out. | `ofs/resources.go:58-66` |
| 131 | `$defs/inlineSchedule.name` | Checked (at most one unnamed). Ignored. Left out. | `ofs/resources.go:58-66` |
| 132 | `$defs/inlineSchedule.cron` | Checked (schema). Never fired. Left out. | 0.1 schema `trigger.allOf` |
| 133 | `$defs/trigger.provider` | Checked (schema). Ignored. Left out. | — |
| 134 | `$defs/trigger.event` | Same. | — |
| 135 | `$defs/trigger.filter` | Same. | — |
| 136 | `$defs/trigger.schedule` | Checked (only for `schedule/cron_fired`). Ignored. Left out. | 0.1 schema `trigger.allOf` |

#### `schemas/benchmark-suite.schema.json` (18)

| # | Property | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| 137 | `name` | Checked (unique). Ignored. Left out. | `ofs/resources.go:144-147` |
| 138 | `description` | Ignored. Left out. | — |
| 139 | `worker` | Checked (exists). Ignored. Left out. | `ofs/resources.go:148` |
| 140 | `stage` | Checked (exists). Ignored. Left out. | `ofs/resources.go:149` |
| 141 | `scopeMode` | Checked (schema: one target). Ignored. Left out. | 0.1 schema `oneOf` |
| 142 | `correctnessScorer` | Ignored. Left out. | — |
| 143 | `correctnessScorer.runner` | Checked (file exists). Ignored. Left out. | `ofs/resources.go:150` |
| 144 | `correctnessScorer.model` | Ignored. Left out. | — |
| 145 | `configurations` | Checked (unique names). Ignored. Left out. | `ofs/resources.go:164-175` |
| 146 | `tasks` | Checked (files match both ways). Ignored. Left out. | `ofs/resources.go:151-163` |
| 147 | `$defs/configuration.name` | Checked (unique). Ignored. | `ofs/resources.go:167-171` |
| 148 | `$defs/configuration.workers` | Checked (workers exist). Ignored. | `ofs/resources.go:172-174` |
| 149 | `$defs/workerOverride.worker` | Checked (exists). Ignored. | same |
| 150 | `$defs/workerOverride.model` | Ignored. | — |
| 151 | `$defs/workerOverride.harness` | Ignored. | — |
| 152 | `$defs/workerOverride.harness.type` | Ignored. | — |
| 153 | `$defs/workerOverride.harness.model` | Ignored. | — |
| 154 | `$defs/workerOverride.harness.auth` | Ignored. | — |

#### `schemas/benchmark-task.schema.json` (9)

| # | Property | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| 155 | `title` | Checked (schema). Ignored. Left out. | `ofs/ofs.go:298-300` |
| 156 | `prompt` | Same. | same |
| 157 | `successCriteria` | Same. | same |
| 158 | `tags` | Same. | same |
| 159 | `startingRepoRefs` | Checked (schema: 40-hex SHA). Ignored. Left out. | same |
| 160 | `startingRepoRefs.codeForge` | Same. | same |
| 161 | `startingRepoRefs.owner` | Same. | same |
| 162 | `startingRepoRefs.repo` | Same. | same |
| 163 | `startingRepoRefs.ref` | Same. | same |

#### `schemas/runner.schema.json` (22)

Runners are never run: members run on the owner's machine (or in rig-roll's
Docker image) in the task's worktree.

| # | Property | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| 164 | `extends` | Refused at load. Left out. | 0.1 schema |
| 165 | `description` | Ignored. Left out. | `ofs/resources.go:10-13` |
| 166 | `setupCommands` | Ignored. Left out. | same |
| 167 | `instanceShape` | Ignored. Left out. | same |
| 168 | `instanceShape.vcpus` | Same. | same |
| 169 | `instanceShape.memoryGb` | Same. | same |
| 170 | `capabilities` | Same. | same |
| 171 | `capabilities.computerUse` | Same. | same |
| 172 | `platform` | Checked (schema platform rules). Ignored. Left out. | 0.1 schema `allOf` |
| 173 | `platform.os` | Same. | same |
| 174 | `platform.arch` | Same. | same |
| 175 | `platform.linux` | Same. | same |
| 176 | `platform.linux.dockerImage` | Checked (required on Linux). Ignored. Left out. | same |
| 177 | `platform.linux.registryCredentialSecretName` | Ignored. Left out. | same |
| 178 | `platform.mac` | Checked (not on Linux/Windows). Ignored. Left out. | same |
| 179 | `platform.mac.version` | Ignored. Left out. | same |
| 180 | `$defs/declaresLinuxOrDefault.platform` | Schema helper. Checked. | same |
| 181 | `$defs/declaresLinuxOrDefault.platform.os` | Same. | same |
| 182 | `$defs/declaresMacOS.platform` | Same. | same |
| 183 | `$defs/declaresMacOS.platform.os` | Same. | same |
| 184 | `$defs/declaresWindows.platform` | Same. | same |
| 185 | `$defs/declaresWindows.platform.os` | Same. | same |

#### `schemas/scorer.schema.json` (17)

| # | Property | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| 186 | `extends` | Refused at load. Left out. | 0.1 schema |
| 187 | `name` | Checked (unique). Ignored. Left out. | `ofs/resources.go:93-96` |
| 188 | `description` | Ignored. Left out. | — |
| 189 | `workers` | Checked (exist). Ignored. Left out. | `ofs/resources.go:97-99` |
| 190 | `stages` | Checked (exist). Ignored. Left out. | `ofs/resources.go:100-102` |
| 191 | `scopeMode` | Checked (schema). Ignored. Left out. | 0.1 schema `oneOf` |
| 192 | `output` | Ignored. Left out. | — |
| 193 | `labels` | Checked (unique values, one at or above and one below `passingScore`). Ignored. Left out. | `ofs/resources.go:104-122` |
| 194 | `labels.value` | Same. | same |
| 195 | `labels.score` | Same. | same |
| 196 | `labels.description` | Ignored. Left out. | — |
| 197 | `passingScore` | Checked. Ignored. Left out. | `ofs/resources.go:104` |
| 198 | `samplingRate` | Checked (schema 0–100). Ignored. Left out. | — |
| 199 | `model` | Ignored. Left out. | — |
| 200 | `runner` | Checked (file exists). Ignored. Left out. | `ofs/resources.go:103` |
| 201 | `secrets` | Ignored (unseen advisory). Left out. | `ofs/plan.go:237` |
| 202 | `mcpServers` | Same. | same |

#### `schemas/webhook.schema.json` (5)

| # | Property | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| 203 | `authMode` | Checked. Ignored: no inbound webhooks. Left out. | `ofs/resources.go:72-78` |
| 204 | `signatureScheme` | Checked (only with `signature`). Ignored. Left out. | `ofs/resources.go:73-78` |
| 205 | `secretName` | Checked (schema). Ignored. Left out. | — |
| 206 | `deliveryIdHeader` | Checked (a header name, not a credential header). Ignored. Left out. | `ofs/resources.go:79-89` |
| 207 | `enabled` | Ignored. Left out. | — |

#### `schemas/import.schema.json` (19), new in 0.2.0

`imports/<alias>.yaml` is not a kind the loader knows (`ofs/ofs.go:272-304`
`resourceKind`). A folder that loads never parses the file: it is ignored
without a word. The converter leaves it out with a line ("Imports (…) are
not used by rig-roll", `ofs/import.go:752`). Nothing is fetched.

| # | Property | What rig-roll does |
| --- | --- | --- |
| 208 | `source` | Ignored at load; left out at import. |
| 209 | `path` | Same. |
| 210 | `bundles` | Same. |
| 211 | `blueprints` | Same. |
| 212 | `workers` | Same. |
| 213 | `settings` | Same. |
| 214 | `runners` | Same. |
| 215 | `automations` | Same. |
| 216 | `scorers` | Same. |
| 217 | `routers` | Same. |
| 218 | `skills` | Same. |
| 219 | `$defs/source.owner` | Same. |
| 220 | `$defs/source.repo` | Same. |
| 221 | `$defs/source.codeForge` | Same. |
| 222 | `$defs/source.ref` | Same. |
| 223 | `$defs/componentSelector.include` | Same. |
| 224 | `$defs/componentSelector.exclude` | Same. |
| 225 | `$defs/skillSelector.include` | Same. |
| 226 | `$defs/skillSelector.exclude` | Same. |

#### `schemas/component-exports.schema.json` (11) and `schemas/settings.schema.json` (11), new in 0.2.0

Both files live in a **shared-source** directory, not in a factory folder
(`SPEC.md §4.1`). rig-roll never fetches a shared source, has no copy of
either schema, and never reads either file. When such a file sits in a
folder that rig-roll imports, it is "Other files … left out"
(`ofs/import.go:812-814`).

| # | Property | What rig-roll does |
| --- | --- | --- |
| 227 | exports `schemaVersion` | Not read. |
| 228 | exports `displayName` | Not read. |
| 229 | exports `bundles` | Not read. |
| 230 | exports `$defs/bundle.blueprints` | Not read. |
| 231 | exports `$defs/bundle.workers` | Not read. |
| 232 | exports `$defs/bundle.settings` | Not read. |
| 233 | exports `$defs/bundle.runners` | Not read. |
| 234 | exports `$defs/bundle.automations` | Not read. |
| 235 | exports `$defs/bundle.scorers` | Not read. |
| 236 | exports `$defs/bundle.routers` | Not read. |
| 237 | exports `$defs/bundle.skills` | Not read. |
| 238 | settings `extends` | Not read; a factory's `extends` naming it is left out at import. |
| 239 | settings `description` | Not read. |
| 240 | settings `secrets` | Not read. |
| 241 | settings `mcpServers` | Not read. |
| 242 | settings `hooks` | Not read. Hooks inherited this way are never seen. |
| 243 | settings `networkPolicy` | Not read. |
| 244 | settings `cloudProviders` | Not read. |
| 245 | settings `integrations` | Not read. |
| 246 | settings `workerDefaults` | Not read. |
| 247 | settings `agentDefaults` | Not read. |
| 248 | settings `scorerDefaults` | Not read. |

### 2.2 Rules the spec's text states with MUST or SHOULD

`grep -nE '\b(MUST|SHOULD)\b'` finds them only in `SPEC.md`; `docs/*.md` has
none. One row per rule; a line with several separate rules has one row
for each, and the row says which part of the line it covers. 60 rows:
R1–R51 in line order, then R52–R60 for further rules on lines already
named above.

| # | Rule (`SPEC.md` line) | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| R1 | §1 l.11: a v0.2.0 tree MUST declare `"0.2.0"` | rig-roll's own folders declare `"0.1"`, a version the current spec calls historical. They are valid 0.1. | `/factory/factory.yaml:1`; `templates/*/factory.yaml:1` |
| R2 | §1 l.11: tools MUST select the schema for the declared version | Checked for `"0.1"` only. Other versions are refused by Load and converted by Import. | `ofs/validate.go:26-28`; `ofs/import.go:88-96` |
| R3 | §1 l.12: platform settings SHOULD sit under an `x-` key | Followed: all of rig-roll's own keys are under `x-rig-roll`. | `ofs/validate.go:76`; `ofs/fallbacks.go:44`; `ofs/scale.go:25`; `fac/limits.go:65` |
| R4 | §2 l.18: symlinks SHOULD NOT be followed | Stricter: a symlink anywhere refuses the folder. Import skips links and lists them. | `ofs/ofs.go:183-186`; `ofs/import.go:816-818` |
| R5 | §3 l.53: duplicate mapping keys MUST be rejected | Checked. | `ofs/decode.go:196-198` |
| R6 | §3 l.65: the file MUST open with `---` and have a closing fence | Checked. | `ofs/decode.go:81-101` |
| R7 | §3 l.71: parsers SHOULD normalise line endings | Done. | `ofs/decode.go:71`, `:78` |
| R8 | §4.1 l.103: a runtime MUST report an error if it cannot resolve a reference | Load refuses `extends` (not in 0.1). Import writes one "left out" line and goes on: a report, not an error. | `ofs/import.go:348-356`, `:690`; probe §4.3 |
| R9 | §4.1 l.116, first half: a new configuration MUST fail if a Warp hosted reference cannot be resolved | Same as R8: the blueprint (or worker base) is dropped with a line. | `ofs/import.go:268-270`, `:348-351` |
| R10 | §4.1 l.134: an import alias MUST be space-free and not `warp`/`team` | Not checked: imports are never read. | `ofs/ofs.go:272-304` |
| R11 | §4.1 l.151: aliases, bundle names and settings names MUST be space-free | Not checked: never read. | same |
| R12 | §4 hooks l.169: a runtime MUST append the factory-level list after the worker's | Not done: hooks are refused at load or dropped at import. | probe §4.3 |
| R13 | §4 hooks l.170: a runtime that supports hooks MUST document its formats | Not applicable: rig-roll supports none. | — |
| R14 | §4 hooks l.171, the `repository` part: `path` with `repository` MUST be relative, `/`, no `..`; the repository MUST be attached (absolute path and trust: R52, R53) | Not checked (0.2.0 not loaded). | — |
| R15 | §4 hooks l.172, first sentence: a referenced repository MUST be prepared unless `allowDeferred` (loading before use: R54) | Not done. | — |
| R16 | §4 hooks l.173: a runtime that cannot enforce the hooks MUST reject the configuration for the run | **Not done.** Load refuses a 0.2.0 folder, but Import converts it, drops the hooks with one line, and the team runs. | probe §4.3; `ofs/import.go:689` |
| R17 | §4 hooks l.174, first sentence: a strict source that cannot load MUST stop the run (the rest of the line: R55–R57) | Not done (same path as R16). | same |
| R18 | §4 hooks l.175: an unanswered hook approval MUST deny | Not applicable. | — |
| R19 | §5.1 l.184: with several forges every repository MUST declare `codeForge` | Checked. | `ofs/validate.go:193-199` |
| R20 | §5.1 l.186: every `requiredRepos` entry MUST match a declared repository | Checked. | `ofs/validate.go:206-224` |
| R21 | §5.1 l.186: `codeForge` MUST be given when the name is on several forges | Checked. | `ofs/validate.go:217-218` |
| R22 | §5.1 l.187: secret values MUST never appear in factory files | Not checked (cannot be). rig-roll writes no secrets. | — |
| R23 | §5.2 l.191: at least one effective worker and exactly one foreman | Checked. | `ofs/validate.go:45-55` |
| R24 | §5.2 l.191: without shared components, a local worker MUST declare `foreman` | Checked. | `ofs/validate.go:38-50` |
| R25 | §5.2 l.196: every `spawnableBy` name MUST exist | Checked. | `ofs/validate.go:64-66` |
| R26 | §5.2 l.197: `spawnableBy` MUST NOT be declared with a blueprint | Checked. | `ofs/validate.go:61-63` |
| R27 | §5.2 l.198: `runners/<runner>.yaml` MUST exist (or be a shared runner) | Checked for local names. A shared `<alias>/<name>` is reported as a missing file. | `ofs/validate.go:174-180` |
| R28 | §5.2 l.206: unknown parameters MUST fail resolution | Not applicable (`params` refused at load, left out at import). | — |
| R29 | §5.3 l.210: the root scope's `worker` MUST be the foreman | Checked. | `ofs/validate.go:229-232` |
| R30 | §5.3 l.221: worker containment across nested scopes MUST be acyclic | Checked. | `ofs/validate.go:235-255` |
| R31 | §5.3 l.221: the foreman MUST NOT be staffed inside a nested scope | Checked. | `ofs/validate.go:296-298` |
| R32 | §5.3 l.222: `start.to` targets MUST be siblings, never `end` | Checked. | `ofs/validate.go:306-316` |
| R33 | §5.3 l.224: `end` MUST be reachable from `start` in every scope | Checked. | `ofs/validate.go:320-342` |
| R34 | §5.3 l.231: the expanded graph MUST meet the usual rules; cyclic `extends` MUST be rejected (name collisions: R58) | Not applicable: nothing is expanded. | — |
| R35 | §5.4 l.246: an automation MUST declare a trigger | Checked (0.1 schema requires `triggers`). | `ofs/schemas/automation.schema.json` `required` |
| R36 | §5.4 l.248: a stage-targeted automation MUST name an existing stage | Checked. | `ofs/resources.go:49`; `ofs/validate.go:168-172` |
| R37 | §5.4 l.248: a stage-targeted automation MUST NOT set per-run overrides | Checked. | `ofs/resources.go:51-57` |
| R38 | §5.4 l.250: a schedule trigger MUST declare `schedule.cron` | Checked (schema). | 0.1 `automation` `trigger.allOf` |
| R39 | §5.4 l.250: at most one inline schedule may omit its name | Checked. | `ofs/resources.go:58-66` |
| R40 | §5.4 l.250: non-schedule triggers MUST NOT declare `schedule` | Checked (schema `else`). | same as R38 |
| R41 | §5.5 l.255: Linux runners MUST declare `dockerImage` and no `mac` | Checked (schema). | 0.1 `runner` `allOf` |
| R42 | §5.5 l.256: macOS without `linux`; Windows without `linux`/`mac` | Checked (schema). | same |
| R43 | §5.6 l.262: `deliveryIdHeader` MUST be a valid header name | Checked. | `ofs/resources.go:79-83` |
| R44 | §5.6 l.262: `deliveryIdHeader` MUST NOT name a credential header | Checked (fixed list). | `ofs/resources.go:84-88` |
| R45 | §5.7 l.265: a scorer's body MUST be non-empty | Checked. | `ofs/decode.go:102-104` |
| R46 | §5.7 l.266, first sentence: a scorer MUST target exactly one of workers, stages, `scopeMode: task` (the `extends` case: R60) | Checked (schema `oneOf`; names exist). | `ofs/resources.go:97-102` |
| R47 | §5.7 l.267: scorer `name` MUST be unique | Checked. | `ofs/resources.go:93-95`, `:178-184` |
| R48 | §5.7 l.268: labels: at least 2, unique values, one passing and one failing | Checked. | `ofs/resources.go:104-122` |
| R49 | §5.8 l.272: a suite MUST have a unique `name` and one target | Checked. | `ofs/resources.go:144-149` |
| R50 | §5.8 l.273: every listed task MUST have a file, every file MUST be listed once | Checked. | `ofs/resources.go:31-37`, `:151-163` |
| R51 | §5.8 l.274: configuration workers MUST exist; names MUST be unique | Checked. | `ofs/resources.go:164-175` |
| R52 | §4 hooks l.171: without `repository`, `path` MUST be absolute for the runner's OS | Not checked: hooks are refused at load (0.1 schema) or left out at import, so no `path` is read. | probe §4.3 |
| R53 | §4 hooks l.171: runtimes MUST apply their source-trust and execution permissions | Not applicable: rig-roll runs no hook scripts. | probe §4.3 |
| R54 | §4 hooks l.172: hooks of a deferred repository MUST be loaded before the worker uses the checkout | Not done (no hooks are loaded at all). | same |
| R55 | §4 hooks l.174: a non-strict source that cannot load MUST produce a diagnostic | Not done: hooks are never loaded, so no source fails; import gives one "Hooks … left out" line for all of them. | `ofs/import.go:689` |
| R56 | §4 hooks l.174: when a loaded hook errors, times out or answers wrongly, a strict source MUST deny the action | Not applicable: no hook runs. | — |
| R57 | §4 hooks l.174: an allow result MUST NOT override a denial | Not applicable: no hook runs. | — |
| R58 | §5.3 l.231: a name collision between imported and local stages is an error | Not applicable: imported scopes are refused at load and the whole blueprint is left out at import, so nothing is merged. | `ofs/import.go:353-356` |
| R59 | §4.1 l.116, second half: a new configuration MUST fail if the resolved factory is invalid | Not applicable for shared parts (never resolved). For the folder itself, import refuses to write a result that fails Load. | `ofs/import.go:122-125` |
| R60 | §5.7 l.266, second sentence: even when extending, at most one target field may be declared | Not applicable: scorer `extends` is refused by the 0.1 schema; an imported scorer is left out. | `ofs/schemas/scorer.schema.json` (no `extends`); `ofs/import.go:750` |

### 2.3 What the spec says about running, without MUST

These sentences define how a blueprint behaves. rig-roll runs them its own
way; each difference is also a row in §3.

| # | Spec text | What rig-roll does | rig-roll evidence |
| --- | --- | --- | --- |
| S1 | `docs/blueprints.md:66`: transitions are "evaluated by the orchestrating worker" | The Lead judges `when` (`NEXT:`). Exceptions: one plain edge is taken directly, and at the review stage rig-roll follows the `VERDICT` line unless `x-rig-roll.leadRoutes: ask`. | `fac/engine.go:931-945`; `fac/leadfree.go:21-30` |
| S2 | `SPEC.md` l.223: "Edges in a conditional list are evaluated in order" | The Lead gets the edges in order and picks one; nothing makes the first matching one win. | `fac/prompts.go:293-319` |
| S3 | `SPEC.md` l.217-219, `docs/blueprints.md:68`: same-worker stages share one conversation; others are child runs with `inputs`/`outputs` | The Lead's own stages run in the Lead's one long session. Other stages run in one session per member per task, and get the previous hand-over instead of `inputs`/`outputs`. | `fac/engine.go:479-494` `tryStage` |
| S4 | `SPEC.md` l.225: a gate pauses the stage "until a human response satisfies `outputs`" | The Lead first says whether the gate applies. The owner answers Yes, No or Other; `outputs` is not used. In auto mode the gate is skipped. | `fac/engine.go:776-845` |
| S5 | `SPEC.md` l.211-214: stages may be nested scopes | Refused when the team opens. | `fac/factory.go:403-406` |
| S6 | `SPEC.md §5.2` l.193-197: without a blueprint, the foreman spawns workers | A folder without a blueprint cannot start ("no blueprint with a start"). | `fac/factory.go:400-402` |
| S7 | `SPEC.md §4` l.79-95: model/harness/runner/secrets/mcpServers cascade | None of it is used. The model is per member in `state.json`. | `fac/factory.go:125-127` |
| S8 | `SPEC.md §4` l.97-99: worker skills take precedence over factory skills | Skills folders are noted (unseen) and not given to members. Members get rig-roll's own skills and extras. | `ofs/ofs.go:188-190`; `fac/limits.go:22-29` |

## 3. rig-roll to spec

Every row is something the engine does to a task or a team that the spec
folder does not say.
- **Where** is where its setting lives:
  - `x-rig-roll` in the folder (`.rig-roll/factory/`);
  - `state.json` (`<project>/.rig-roll/state.json`, `fac/factory.go:356`, `:442`);
  - `hub` (`~/.rig-roll/`);
  - **code** (no setting).
- **Export**: `rig-roll export` (`main.go:613`, `hub/hub.go:539-553`) copies
  `.rig-roll/factory` byte for byte (`ofs/write.go:124-162`). It carries
  everything in the folder and nothing else.

| # | What the engine does | Where | Export | Brought in by | rig-roll evidence |
| --- | --- | --- | --- | --- | --- |
| 1 | **Lead's size turn**: at the start the Lead judges small or normal and writes acceptance criteria and a `TITLE:`. | code; switched off by `noRoute` in `state.json` | no | design hub §8.6 "Routing by size" (l.979); E-36, E-43, E-56 | `fac/engine.go:849-889` (case `size`); `fac/quality.go:28-62` |
| 2 | **Brief turn**: a team with a Lead but no size turn gets a criteria-only turn. | code | no | E-68 (T-73); `2026-12-21-lead-owns-done-design.md` | `fac/brief.go:36-45` |
| 3 | **Small route**: a small task runs only the first implement stage, then the check and merge card. | `state.json` `noRoute` (page "Small route") | **no** | design hub §8.6 l.979-1004; E-36 | `fac/engine.go:879-884`, `:893-898`; `fac/factory.go:172-173`; `web/page.html:2956` |
| 4 | **Auto mode skips gates**: no question is asked; the Lead decides and states its assumption. | `state.json` `auto` | **no** | design hub §5.1 l.713 | `fac/engine.go:816-825` |
| 5 | **Auto mode answers rig-roll's own cards**: route always; run-again (visit limit) and talk up to 2; merge only when the check passed and the checkout is on the task's base, not main. | `state.json` `auto` | no | design hub §5.1 l.713-716 | `fac/engine.go:1282-1321` `autoAnswer`, `:1267` `AutoLimit` |
| 6 | **Auto mode sends members' questions to the Lead** first (`card_answer`). | `state.json` `auto` | no | design hub §5.1 l.702-712 (T-26) | `fac/items.go:790` `CardAnswer` |
| 7 | **Gate ask**: the Lead writes the gate question and says `ASK: yes/no`. No on a gate with a plain edge ends the run with a report. | code | no | design hub §5.1 step 4 (l.417-421) | `fac/engine.go:785-845`; `fac/engine.go:1347-1384` |
| 8 | **Route rules**: one plain edge is taken directly. Otherwise the Lead ends with `NEXT:`. After two unusable replies, a route card goes to the owner. | code | no | design hub §5.1 step 5; E-49 | `fac/engine.go:931-968`, `:1224-1236` `routeCard`, `:1429-1442` |
| 9 | **Verdict routing**: after the review stage rig-roll follows `VERDICT: ready` to `end` or `changes needed` to the implement stage, when exactly one edge leads there. | `x-rig-roll.leadRoutes` in `factory.yaml` (`ask` turns it off; absent or `rig-roll` is on) | **only when set** (no folder writes it today) | T-70; `fac/leadfree.go:10-13` | `fac/engine.go:937-944`; `fac/leadfree.go:21-57`; `ofs/validate.go:76-84` |
| 10 | **Own report**: on a ready verdict or a small task, rig-roll writes the report instead of the Lead. | same switch as 9 | only when set | T-70 | `fac/leadfree.go:65-95`; `fac/engine.go:970-979` |
| 11 | **Lead report** at `end`. | code | no | design hub §5.1 step 6 | `fac/engine.go:980-1002`; `fac/prompts.go:321` |
| 12 | **Visit limit**: a stage run more than 5 times in a task asks the owner. | code (`VisitLimit = 5`) | no | design hub §5.1 rules l.432 | `fac/engine.go:107`, `:667-675` |
| 13 | **Stage retries**: a failed model call is tried 3 times (5 s, 15 s), then the task stops. | code | no | T-31 | `fac/engine.go:411-413`, `:458-534` `tryStage` |
| 14 | **Check command**: rig-roll runs it itself before a review stage and before the merge card. | `state.json` `check` | no | design hub §8.6 l.883-907 | `fac/engine.go:646-664`, `:1081`; `fac/check.go:56`, `:173`; `fac/factory.go:163-165` |
| 15 | **Merge card**: rig-roll merges the task's branch into the owner's checkout on Yes; never pushes. | code | no | design hub §4.6 (l.261), §8.6 | `fac/engine.go:1004-1110` (case `merge`) |
| 16 | **One merge at a time**. | code | no | T-29 | `fac/side.go:379` `mergeAhead`; `fac/engine.go:1017-1022` |
| 17 | **Worktree and branch per task**. | code | no | design hub §4.6 (T-18) | `fac/engine.go:580-600`; `fac/lanes.go:667` `newBranch`; `fac/work.go:47` |
| 18 | **Sync with the base** before review and before the card; clash sends the task back to the builder; conflict fixer. | code | no | design hub §8.7 (T-17) | `fac/engine.go:647`, `:1070`; `fac/clash.go:130`; `fac/conflict.go:21` |
| 19 | **Daily spend limit** card; nothing new starts past it. | `state.json` `spendLimit`, `raised` | no | design hub §8.6 l.909-926 | `fac/engine.go:565-578`, `:241-251`; `fac/spend.go:17` |
| 20 | **Tasks side by side**: a line of tasks, started ones first, new ones while there is room. | `state.json` `queue`, `active` | no | T-29, T-38, T-71 | `fac/engine.go:236-282` `nextRunnable`; `fac/side.go:22` |
| 21 | **Copies per role** (lowest, highest). | `x-rig-roll.scale` in `worker.md` | yes | `2026-12-20-autoscaling-design.md` (l.135, l.667) | `ofs/scale.go:20-78`; `fac/scaling.go:617` `SetSize` |
| 22 | **Scaling loop**: team cap, idle stop, slow-down share, switch, fixed numbers. | `state.json` (`teamCap`, `idleSeconds`, `slowAtPercent`, `noScale`, pins) | no | autoscaling design; T-43, T-46, T-54 | `fac/scale.go:112`; `fac/scaling.go:102`; `fac/factory.go:174-186` |
| 23 | **A worker name may not end in `-<number>`** (copies are named so). A spec-valid folder with a worker `agent-2` is refused. | code | — | T-42 | `ofs/scale.go:16`, `:22-24` |
| 24 | **Scale on the foreman ignored**, with a warning on the page. | code | — | T-42 | `ofs/scale.go:35-37`; `web/page.html:2960` |
| 25 | **Tool allowlist** per worker. | `x-rig-roll.tools` in `worker.md` | yes | design hub §8.6 l.927-940 | `fac/limits.go:40-44`, `:59-73` |
| 26 | **Tools switched off** by the owner. | `state.json` `members.<m>.toolsOff` | no | design hub §6.5 | `fac/factory.go:127` |
| 27 | **Extras** (browser, checks, git, design, writing, web). | `x-rig-roll.extras` in `worker.md` | yes | T-47, T-63, T-79 (E-71) | `fac/limits.go:22-29`, `:75-89` |
| 28 | **Model tier** (strong, review) for a new member. | `x-rig-roll.tier` in `worker.md`; models in hub `settings.json` | tier yes, models no | design hub §8.6 l.1013-1019 | `fac/limits.go:74`; `hub/hub.go:50-53` |
| 29 | **Model per member** (the spec's `model`/`harness` are ignored). | `state.json` `members.<m>.model` | no | design hub §6.3 l.564 (Team models); E-15 | `fac/factory.go:125`; `fac/settings.go:39` |
| 30 | **Thinking level per member**. | `state.json` `members.<m>.thinking` | no | T-40 | `fac/factory.go:126`; `fac/settings.go:34` |
| 31 | **Display names and seat order**. | `state.json` (`displayName`, `order`) | no | design hub §6.3 | `fac/factory.go:94-95`, `:124`; `fac/settings.go:537` |
| 32 | **Prompt sections** edited on the page are written into the worker's body. | `worker.md` body | yes | design hub §6.4 | `fac/prompts.go:474` |
| 33 | **Add a stage** from the page writes a stage into the blueprint. | `factory.yaml` `blueprint` | yes | design hub §8.2 l.779 | `fac/settings.go:450-521` |
| 34 | **Model fallback** near an Anthropic model's own limit. | `x-rig-roll.modelFallbacks` in `factory.yaml`, plus the owner's rules in `state.json` (these win) | folder part yes | T-81 (E-74) | `ofs/fallbacks.go:43-76`; `fac/factory.go:197-199`; `fac/fallback.go:341` |
| 35 | **Fresh session at a token count** (handover note). | `state.json` `handoverTokens` | no | E-23 | `fac/factory.go:159-162`, `:214` |
| 36 | **Lead turn queue**: one Lead session; route, gate, report and stage turns wait in line. | `state.json` `leadQueue` | no | T-41, T-70 | `fac/leadq.go:285`, `:422` |
| 37 | **Lanes from `workerRole`**. Correcting the first read: the lanes come from the spec's role enum, not three fixed roles: spec/triage are Planning, review/verify are Reviewing, the foreman's stage is Lead, the rest are Building. | code | no | `2026-12-22-lanes-design.md`; E-70, E-81 | `fac/lanes.go:28-39`, `:105-126` |
| 38 | **Moves by hand** between lanes; a move into a work lane can start a stage out of blueprint order; `moves.log`; watchdog. | code; `.rig-roll/moves.log`, items | no | E-70, E-76, E-83 (T-89, T-99) | `fac/lanes.go:61-72`, `:491`, `:615-636`, `:988` |
| 39 | **Board** of lanes. | code | no | T-99 | `fac/board.go:61` |
| 40 | **Links** pass a finished task to another team. | hub `~/.rig-roll/links.json` | no | design hub §8.3 | `hub/links.go:46`, `:90` |
| 41 | **Lead may do without asking** (approvals). | `state.json` `leadFree` | no | design hub §8.8 (T-56) | `fac/factory.go:187-190` |
| 42 | **Browser addresses allowed**. | `state.json` `browserAllow` | no | T-47 | `fac/factory.go:191-193` |
| 43 | **Mission in focus** (being removed, E-80, E-86). | `state.json` `mission` | no | T-51 | `fac/factory.go:194-196` |
| 44 | **Hand-overs as files** and `brief.md` per task. | `.rig-roll/conversations/` | no | design hub §8.6 point 3 | `fac/quality.go:79` `keepHandover`; `fac/brief.go` |
| 45 | **Decisions log**. | `.rig-roll/decisions.jsonl` | no | T-96 | `fac/declog.go:177` |
| 46 | **Placeholders** that only satisfy the 0.1 schema: `repositories: [{owner: any, name: …}]` and `workerDefaults: {model: included}`. Neither is read. | folder | yes | design hub §3.1; import | `/factory/factory.yaml:4-8`; `templates/*/factory.yaml:4-8`; `ofs/import.go:308-315`, `:334-336`; `builder/propose.go:345` |
| 47 | **Workmill leftovers**: the package comment, `Harness`, `Plan`, `PlanFor`, `RequestedActions`, `Step`, `Ext` and its `x-workmill` checks, `x-workmill.stopAfter`, and `WorkerPromptEdit` (always nil). `grep` finds no caller outside `internal/ofs` and no test. The `x-workmill` checks still refuse a folder with a bad value. | code | — | first home of the reader | `ofs/ofs.go:1`, `:70`, `:76-84`; `ofs/validate.go:99-160`; `ofs/plan.go:16-213`; `ofs/write.go:12-17`, `:108-119`, `:164-194` |

## 4. Proved by running

A throwaway Go program in `/tmp/t108/rr/cmd/audit` (a copy of this commit's
tree) did the following; nothing of it is committed:
- compiled the clone's 12 schemas with the same library rig-roll uses
  (`santhosh-tekuri/jsonschema/v6`);
- validated every resource file of each folder by its kind (`factory.yaml`,
  `worker.md` front matter, runners, automations, scorers, webhooks,
  benchmarks, `imports/*.yaml`);
- imported each example with `ofs.Import`, then ran `ofs.Load` and
  `factory.CheckRunnable` on the result.

The exported team is rig-roll's own team: `/factory/` put into a scratch
project with `ofs.Import`, then written out with `hub.Export`, the function
behind `rig-roll export`.

### 4.1 rig-roll's folders against upstream's schemas at 131a6e0

| Folder | As written | With `schemaVersion: "0.2.0"` | Vendored 0.1 schemas and `ofs.Load` |
| --- | --- | --- | --- |
| `templates/debug` | FAIL: `factory.yaml /schemaVersion: value must be '0.2.0'` | PASS | PASS |
| `templates/solo` | FAIL: same | PASS | PASS |
| `templates/starter` | FAIL: same | PASS | PASS |
| `factory/` | FAIL: same | PASS | PASS |
| exported team (`/factory/` via `hub.Export`) | FAIL: same | PASS | PASS |

Each failure has exactly one error. Nothing else in the five folders breaks
v0.2.0, `x-rig-roll` included.

Two variants of `/factory/` were also checked:
- With `repositories: []`, the 0.1 loader passes.
- With `repositories: []`, `workerDefaults: {}` and `"0.2.0"`, upstream's
  schemas pass.

So both placeholders can go: the empty list is valid in both versions, and
an empty `workerDefaults` is valid in 0.2.0.

### 4.2 Every examples folder (warp-factory-examples 4403281)

"Upstream schemas" is the folder as written against 131a6e0. "Import" is
`ofs.Import`, then `ofs.Load`, then whether the team can open.

| Folder | Upstream schemas (first error) | Import | Opens? |
| --- | --- | --- | --- |
| blueprint-human-gate | FAIL: `/schemaVersion: value must be '0.2.0'` | PASS, v1alpha1, 1 left out | yes |
| blueprint-linear | FAIL: same | PASS, 1 left out | yes |
| blueprint-revision-loop | FAIL: same | PASS, 1 left out | yes |
| code-review-only | FAIL: same | PASS, 5 left out | **no**: no blueprint |
| common-automations | FAIL: same | PASS, 6 left out | **no**: no blueprint |
| cve-remediation | FAIL: same | PASS, 8 left out | yes |
| github-assigned-issue | FAIL: same | PASS, 5 left out | **no**: no blueprint |
| github-skill | FAIL: same | PASS, 5 left out | **no**: no blueprint |
| jira-to-pr | FAIL: same | PASS, 6 left out | **no**: no blueprint |
| linear-to-pr | FAIL: same | PASS, 6 left out | **no**: no blueprint |
| monorepo-product | FAIL: same | PASS, 6 left out | yes |
| multi-harness | FAIL: same | PASS, 7 left out | yes |
| poteto-factory | FAIL: same | PASS, 12 left out | **no**: nested stage `intake` |
| pqc-migration | FAIL: same | PASS, 7 left out | yes |
| product-change-implementation | FAIL: same | PASS, 6 left out | yes |
| related-services | FAIL: same | PASS, 5 left out | yes |
| sdlc-issue-to-pr | FAIL: same | PASS, 11 left out | yes |
| self-hosted-worker | FAIL: `factory.yaml /workerDefaults: additional properties 'workerHost' not allowed` | PASS, 5 left out | **no**: no blueprint |
| single-repo-quickstart | FAIL: `/schemaVersion: value must be '0.2.0'` | PASS, 5 left out | **no**: no blueprint |
| slack-to-pr | FAIL: same | PASS, 6 left out | **no**: no blueprint |
| ui-verification | FAIL: same | PASS, 5 left out | **no**: no blueprint |
| warp-default-blueprint | FAIL: same | PASS, 8 left out | **no**: nested stage `work` |

What the 22 imports leave out, by kind:
- `README.md` in every folder;
- the `alias` field;
- `workerDefaults.runner`;
- integrations;
- automations, runners, webhooks, scorers and skills;
- worker settings that rig-roll does not use.

Twelve of 22 imported teams are registered and then refused on open
(`hub/hub.go:422-443`: "The factory was registered, but it cannot start").
The import gives no warning of it first.

### 4.3 A v0.2.0 probe (made for this audit)

No upstream example is v0.2.0, so a small folder was written in `/tmp`. It
had:
- `"0.2.0"`, with a strict `hooks` source at the top and another hook under
  `workerDefaults.hooks`;
- `extends: shared/defaults` and an `imports/shared.yaml`;
- a builder with `hooks: []` and `x-rig-roll.scale`;
- `x-rig-roll.leadRoutes: ask` in `factory.yaml`.

Results:
- `ofs.Load`: refused. The 5 problems were `schemaVersion`, `hooks` on
  `workerDefaults`, `hooks` and `extends` on the factory, and `hooks` on the
  worker.
- `ofs.Import`: succeeded and wrote a 0.1 folder that loads and opens. The
  report said:
  - "Hooks are not used by rig-roll and were left out."
  - "Worker defaults (hooks) were left out; only a plain model name is kept."
  - "Shared settings (extends) (shared/defaults) are not used by rig-roll and were left out."
  - "Imports (shared) are not used by rig-roll and were left out."
  - **"The factory.yaml field "x-rig-roll" (leadRoutes) is not used by rig-roll and was left out."**
  - **"Worker "builder" settings (hooks, x-rig-roll) were left out; rig-roll runs every worker with Pi."**

So a v0.2.0 folder today does three things:
- It runs without its strict hooks, against `SPEC.md §4` "Unsupported
  capability".
- It runs without the shared settings it names. The report is shown once
  and then lost.
- It loses rig-roll's own `x-rig-roll`, because the converter treats rig-roll's
  own key as foreign (`ofs/import.go:177-182`, `:271-276`).

## 5. Proposals

The owner's rule (E-88) holds throughout: every rig-roll extra stays. The
only questions are whether the folder is valid by the spec, and whether
each extra is written under `x-rig-roll`. "Remove" is used only for dead
code.

### 5.1 One recommendation per deviation

Cost: small (under a day, one area), normal (a few files, tests and page),
large (a new engine capability).

| Deviation (row) | Recommendation | Cost |
| --- | --- | --- |
| Own folders at `"0.1"` (R1, §4.1) | **Close**: write `"0.2.0"`; read both. Build B3. | normal |
| Load knows only `"0.1"` (R2) | **Close**: vendor the 131a6e0 schemas beside a2e08ab and pick by version. B3. | normal |
| Hooks dropped at import, team runs (rows 12, 31, 117; R12, R16, R17) | **Close**: Load refuses a folder whose effective hooks are not empty, naming them. Import stops and asks before writing a folder without them (§6 Q2). B3, B4. | normal |
| `extends`/`imports` not resolved, only a lost line (rows 17, 39, 59, 106; R8, R9) | **Close**: Load refuses with a plain error. Import keeps its report and says on the page what was not fetched (B4, B7). Fetching shared sources stays out. | normal |
| `x-rig-roll` dropped by the converter (§4.3) | **Close**: the converter keeps `x-rig-roll` on the factory and on every worker, and a `"0.2.0"` folder that loads is copied as is. B5. | small |
| Placeholders `owner: any`, `model: included` (row 46) | **Close**: write `repositories: []` (valid in 0.1 and 0.2.0) and, with 0.2.0, `workerDefaults: {}`. Import does the same. B3. | small |
| Small route and auto mode only in `state.json` (rows 3–6) | **Write under `x-rig-roll`**: `x-rig-roll.smallRoute` and `x-rig-roll.auto` in `factory.yaml`; the page switches write the folder, as Team size writes `scale`. B6. | normal |
| Verdict routing written only when `ask` (rows 9–10) | **Write under `x-rig-roll`**: every template and `/factory/` say `leadRoutes: rig-roll` explicitly. B6. | small |
| Gate asked by the Lead, Yes/No/Other, `outputs` unused (row 55; S4) | **Keep** the Lead's question and the card (E-49). **Close** a small gap: put the gate's `outputs` into the gate prompt and the card so the answer has its named form. B9. | small |
| Stage `inputs`/`outputs`, `displayName`, `description` unused (rows 56, 57, 64, 65; S3) | **Close**: name them in the stage brief and show `displayName` on the board. B9. | small |
| Edges not "evaluated in order" (S2) | **Keep**: the Lead sees them in order; a rule that the first true one wins adds nothing the Lead does not already weigh. | — |
| Verdict routing instead of the foreman (S1, row 9) | **Keep** (E-88, T-70); written down in B6. | — |
| Auto mode skips gates (S4, row 4) | **Keep** (E-88); written down in B6. | — |
| Nested stages refused at open (rows 70–71; S5) | **Keep refusing**, but at import, before a team is registered (§6 Q4). B8. | small |
| No blueprint: team cannot open (row 25; S6) | **Close** at import as for nested stages (B8); running such a folder as one foreman stage is the alternative (§6 Q4). | small |
| Worker model, harness, reasoningLevel ignored (rows 26–27, 88–96, 111–112; S7) | **Keep**: models depend on the owner's providers and live per member; list them as ignored (B7). | — |
| Runners, automations, webhooks, scorers, benchmarks, skills, MCP servers, secrets, network policy, cloud providers, integrations, `requiredRepos`, `deferred`, `spawnableBy` never run (rows 4, 9–16, 20–24, 28–30, 32–38, 79–99, 110, 113–116, 118–207; S8) | **Keep** (out of scope for a local hub), and **show** them: B7. | — |
| Advisories collected but shown to nobody (§2 intro) | **Close**: B7 feeds them to the page. | small (in B7) |
| Symlinks refused, not just not followed (R4) | **Keep**: stricter, and safe. | — |
| Worker names ending `-<n>` refused (row 23) | **Keep**: copies need the name; the message says why. | — |
| Scale on the foreman ignored (row 24) | **Keep**: it already shows under "Ignored". | — |
| Shared runner `<alias>/<name>` reported as a missing file (R27) | **Close** with B3: with 0.2.0, say "shared runners are not fetched". | small (in B3) |
| Import aliases and space-free names not checked (R10, R11) | **Keep**: imports are refused (B3) or reported (B4); nothing reads their names. | — |
| Workmill leftovers, `x-workmill` can refuse a folder (row 47) | **Remove** (dead code). B1. | small |
| No test holds the folders to upstream's schemas (§4) | **Close**: B2. | small |
| 12 of 22 examples register and cannot start (§4.2) | **Close**: B8. | small |
| Check command, merge card, worktrees, spend limit, lanes, board, links, scaling loop, Lead queue, fallbacks (rows 12–22, 34–45) | **Keep** in the app (E-88). Their per-team switches stay in `state.json` except as B6 moves them. | — |

### 5.2 Questions a to g

**a. Stay at "0.1" or move to "0.2.0"? Do `staffing`, `hooks`, `params` or
`agentDefaults` replace `x-rig-roll.scale`, the check command or other
settings?**
- Move. rig-roll's own folders pass v0.2.0 with one changed line (§4.1).
  Staying at `"0.1"` means every exported team fails every current upstream
  tool.
- None of the new fields replaces a setting of ours:
  - `staffing` assigns a worker to a stage of an *imported* blueprint
    (`SPEC.md §5.3` table, l.236-241). It says nothing of copies.
  - `params` fills a shared prompt's parameters (l.206, l.238).
  - `agentDefaults` is only the old name of `workerDefaults` (l.182).
  - `hooks` runs hook scripts (l.165-175). That is not a check command:
    hooks guard a worker's actions, while rig-roll's check runs once per
    branch, outside any worker.
- `x-rig-roll` stays where `SPEC.md §1` l.12 asks for it.
- Build B3; cost normal.

**b. Write the small route, auto mode on gates and verdict routing in the
folder?**
- Yes, as `x-rig-roll` keys. Then an exported team carries how it ran, and
  another tool can skip the keys. A tool that is not rig-roll still will not
  *behave* the same; the folder only says what rig-roll did.
- The page switches write the folder so there is one source. Build B6;
  cost normal.

**c. Nested stages: run them or keep refusing?**
- Keep refusing. Running them means child runs inside a task, a scope
  worker that drives its own stages, and a lane for each. That is large.
- Only 2 of 22 examples use them (§4.2).
- Move the refusal to import so no team is made that cannot start (B8);
  cost small.

**d. The two placeholders.**
- `repositories: []`: valid in both versions. rig-roll works on the project
  folder it is given, so declaring none is the truth.
- `workerDefaults: {}` with 0.2.0: models are per member in `state.json`.
- Both in B3; cost small.

**e. Where does the owner see what a folder asks for and rig-roll ignores?**
- In Factory config, in the existing "Ignored" row (`web/page.html:2960`),
  grown into a short list. It covers the loader's advisories (runners,
  automations, webhooks, scorers, benchmarks, skills, MCP servers, secrets,
  network policy, `requiredRepos`, worker model/harness) and the last
  import's report, kept in a file.
- Build B7; cost normal.

**f. Remove the unused reader code?**
- Yes. Remove `Harness`, `Plan`, `PlanFor`, `RequestedActions`, `Step`,
  `Ext` and its `x-workmill` checks, `WorkerPromptEdit` and the edit path
  of `Write`. Rewrite the package comment.
- Keep the advisories and the `Runners`/`Automations`/… lists for B7.
- Build B1; cost small.

**g. A test that holds the folders to the pinned upstream schemas.**
- Yes. Vendor the 131a6e0 schemas into `ofs/schemas/0.2.0/` with their
  commit in `SOURCE.md`.
- One test in `go test ./...` validates `templates/*`, `/factory/` and a
  folder written by `hub.Export` against the schema of their declared
  version. It also checks them against 0.2.0 with the version line set
  (until B3 makes that the declared one).
- Build B2; cost small.

## 6. Questions for the owner

1. **Should rig-roll's own folders say `"0.2.0"`?** Recommended: yes (B3).
   *Other way:* nothing to build now. Exported teams keep failing upstream's
   schemas on their first line, and the two placeholders stay.
2. **When an imported folder has hooks, stop the import or import without
   them after you confirm?** Recommended: stop, name the hooks, and import
   without them only after you confirm on the page. The new folder then
   says no hooks, and you have agreed to that run (B4). *Other way*, refuse
   always: simpler, but such a folder can never be tried. *As today*, drop
   with a line: breaks `SPEC.md §4`.
3. **Should the Small route and Auto mode switches write to the team's
   folder?** Recommended: yes, the folder is the one source, and export and
   import carry them (B6). *Other way*: the folder holds a default and
   `state.json` your override. That means two sources, and the page must
   show which one wins.
4. **A folder with no blueprint, or with nested stages: refuse at import, or
   run a no-blueprint folder as one stage worked by its foreman?**
   Recommended: refuse both at import, before a team is made (B8, small).
   *Other way*: running the 10 no-blueprint examples as one foreman stage
   is normal cost and makes them startable, but they would run nothing of
   their automations.
5. **Where should the list of ignored parts show?** Recommended: Factory
   config's "Ignored" row, grown into a list (B7). *Other way*: a sign on the
   team's card in the hub as well, at small extra cost, seen without opening
   Settings.
6. **Should the check command also go into the folder?** Recommended: no.
   It is the project's (`go test ./...`), and an exported team taken to
   another project would carry a wrong command. *Other way*: one more
   `x-rig-roll.check` key in B6, small cost.
7. **Gate `outputs` and stage `inputs`/`outputs` in the briefs (B9)?**
   Recommended: yes, small. *Other way*: keep ignoring them. Imported
   blueprints lose the answer form their gates ask for.

## 7. The owner's five points

### Point 1. Move to the spec's current version if its new fields can replace rig-roll's own settings

**Verdict: do it differently.**
- The new fields cannot replace our settings (§5.2 a): `staffing`, `params`
  and `extends` are for shared components, and `hooks` for hook scripts.
- Move to `"0.2.0"` anyway, for validity. The folders pass with one line
  changed (§4.1). `x-rig-roll` is already where `SPEC.md §1` l.12 wants it.
- What makes opening a v0.2.0 folder honest:
  - refuse what cannot be enforced: hooks (`SPEC.md §4` l.173-174);
  - report what cannot be resolved: `extends` and imports (`SPEC.md §4.1`
    l.103);
  - keep `x-rig-roll` when a folder is imported (§4.3).

Evidence: §1.1, §4.1, §4.3; `ofs/validate.go:26-28`;
`ofs/import.go:181-182`, `:689-690`.

**Build B3, "Spec: rig-roll reads and writes version 0.2.0".**
- `ofs` vendors the 131a6e0 schemas and loads `"0.1"` and `"0.2.0"`, each
  against its own schemas.
- A `"0.2.0"` folder with effective hooks, `extends`, `imports/` or shared
  references is refused, with plain words naming each.
- Templates, `/factory/` and the builder's proposal write `"0.2.0"`,
  `repositories: []` and `workerDefaults: {}`.
- *Done when:*
  - `go test ./...` loads every template and `/factory/` as `"0.2.0"` and
    still loads an old `"0.1"` team;
  - a test folder with a strict hook does not load and names the hook;
  - `rig-roll export` of a new team passes upstream's schemas unchanged.

B4 (import stops on hooks) and B5 (import keeps `x-rig-roll`) finish the
honest opening.

### Point 2. Write the small route, auto mode on gates and verdict routing into the folder

**Verdict: do it.**
- Verdict routing is half there: `x-rig-roll.leadRoutes` (`ofs/validate.go:76-84`)
  is read, but no folder writes it, and absent means on.
- The small route (`noRoute`) and auto mode (`auto`) live only in
  `state.json` (`fac/factory.go:172-179`), so export drops them (§3 rows
  3–6, 9).
- Writing them under `x-rig-roll` keeps the folder valid (`SPEC.md §1`)
  and changes nothing in how they work (E-88).

**Build B6, "Folder: small route, auto and routing written".**
- `factory.yaml` gains `x-rig-roll.smallRoute: true|false` and
  `x-rig-roll.auto: true|false`. `leadRoutes` is written out in every
  template and `/factory/`.
- The Factory config switches write the folder. The values in a team's
  `state.json` move into its folder once, on open.
- *Done when:*
  - flipping either switch on the page changes `factory.yaml` and nothing in
    `state.json`;
  - `rig-roll export` then import of that team keeps all three values;
  - a test shows an old team's `state.json` values in its folder after open.

### Point 3. Show the owner what a folder asks for that rig-roll ignores

**Verdict: do it.**
- The loader already lists runners, automations, webhooks, scorers,
  benchmarks, skills, MCP servers, secrets, network policy and
  `requiredRepos` as advisories (`ofs/plan.go:215-247`,
  `ofs/resources.go:9-43`). Only the unused `Plan()` reads them.
- Import's report is a toast shown once (`web/page.html:876`).
- Hooks and imports reach the page only through import (B3/B4).

**Build B7, "Settings: a list of folder parts rig-roll skips".**
- The "Ignored" row in Factory config (`web/page.html:2960`) lists each
  advisory in plain words.
- It also lists the last import's report, kept in
  `.rig-roll/factory-import.json`, and the worker `model`/`harness` fields
  that are not used.
- `team_read settings` gives the Lead the same list.
- *Done when:*
  - a team made from `warp-default-blueprint` shows its runner, automations,
    scorers, skills and the import's left-out lines in Settings after a hub
    restart;
  - a template team shows nothing there;
  - a page test covers both.

### Point 4. Remove the dead code (the Workmill leftovers in `internal/ofs`)

**Verdict: do it**, the only removal in this audit.
- Nothing outside `internal/ofs` calls the leftovers, and no test does
  (`grep` across `--include=*.go`, §3 row 47).
- The `x-workmill` checks are not harmless: they refuse a folder that
  another tool's `x-workmill` key would make valid. That is against
  `SPEC.md §1` "open extensions".

**Build B1, "Spec: dead Workmill code is gone".**
- Remove `Harness`, `Plan`, `PlanFor`, `RequestedActions`, `Step`,
  `Unsupported` (replaced by a plain list for the advisories), `Ext` and
  `extension()`, the `x-workmill` reads, and `WorkerPromptEdit` with
  `writeWorkerPrompt`.
- Rewrite the package comment to say what the package is for rig-roll.
- Keep the advisories, `Warnings` and the resource lists (B7 uses them).
- *Done when:* `grep -rn 'workmill\|Workmill' internal` finds nothing; a
  worker with `x-workmill: 3` loads; `go test ./...` and `go vet ./...`
  pass.

### Point 5. Add a test that holds rig-roll's templates and factory/ to the spec's schemas

**Verdict: do it.**
- Today only the vendored 0.1 schemas are checked, on template load
  (`hub/hub.go:175`) and in two tests (`fac/fallback_test.go:309`,
  `fac/check_test.go:112`).
- The run in §4.1 is the test to keep.

**Build B2, "Spec: tests hold folders to the pinned schemas".**
- Vendor the 131a6e0 schemas with `SOURCE.md` naming the commit.
- Add a test in `internal/ofs` (or `main_test.go`, which embeds both
  folders) that validates every resource file of `templates/*`,
  `/factory/` and a folder written by `hub.Export`:
  - against the schema of its declared version;
  - and against 0.2.0 with the version line set, until B3.
- *Done when:*
  - `go test ./...` fails if a template gains a key 0.2.0 refuses
    (tried with a stray key `foo: 1` under `workerDefaults`);
  - it passes on the folders as they are.

## 8. Build order

| Build | Title (`Area: what is different when it is done`) | Needs first | Cost |
| --- | --- | --- | --- |
| B1 | Spec: dead Workmill code is gone | — | small |
| B2 | Spec: tests hold folders to the pinned schemas | — | small |
| B5 | Import: a team's x-rig-roll settings are kept | — | small |
| B3 | Spec: rig-roll reads and writes version 0.2.0 | B1, B2, B5 | normal |
| B4 | Import: hooks and shared parts stop the import | B3 | normal |
| B8 | Import: no team is made that cannot start | — | small |
| B6 | Folder: small route, auto and routing written | B5 | normal |
| B7 | Settings: a list of folder parts rig-roll skips | B1, B4 | normal |
| B9 | Prompts: stage and gate outputs reach members | — | small |

Every title is at most 50 characters. B1, B2, B5, B8 and B9 touch different
files and can run side by side: B1 `ofs/plan.go`, `ofs/validate.go`,
`ofs/ofs.go`; B2 a new test and `ofs/schemas/`; B5 `ofs/import.go`; B8
`hub/hub.go`; B9 `fac/prompts.go`.

## For the decisions log

- Finding: rig-roll's five folders fail upstream v0.2.0 only on
  `schemaVersion`; with `"0.2.0"` they pass, `x-rig-roll` included
  (131a6e0).
- Finding: importing a v0.2.0 folder drops strict hooks and its own
  `x-rig-roll`, and the team runs; 12 of 22 Warp examples register and
  cannot start.
- Decision to take: the answers to §6.
