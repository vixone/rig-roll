// rig-roll's tools for the members of a factory. rig-roll writes this file
// to <project>/.rig-roll/run/ and starts every member with `-e` on it. Each
// tool calls back into the rig-roll server on 127.0.0.1 with the member's
// own token; nothing else is reached.

import { spawn } from "node:child_process";
import { readFileSync, statSync } from "node:fs";
import { resolve } from "node:path";

const URL = process.env.RIGROLL_URL ?? "";
const TOKEN = process.env.RIGROLL_TOKEN ?? "";
const FACTORY = process.env.RIGROLL_FACTORY ?? "";
const MEMBER = process.env.RIGROLL_MEMBER ?? "";
const LEAD = process.env.RIGROLL_LEAD === "1";

async function call(tool: string, body: unknown): Promise<string> {
	if (!URL || !TOKEN) throw new Error("rig-roll's address is not set; this Pi was not started by rig-roll.");
	const res = await fetch(`${URL}/api/agent/${tool}`, {
		method: "POST",
		headers: {
			"Content-Type": "application/json",
			Authorization: `Bearer ${TOKEN}`,
			"X-Rigroll-Factory": FACTORY,
			"X-Rigroll-Member": MEMBER,
		},
		body: JSON.stringify(body ?? {}),
	});
	const data: any = await res.json().catch(() => ({}));
	if (!res.ok) throw new Error(data.error || `rig-roll answered ${res.status}`);
	return data.result ?? "{}"; // "{}": the body could not be read
}

const text = (s: string) => ({ content: [{ type: "text" as const, text: s }], details: {} });

// The biggest screenshot handed back as a picture; a bigger one is named only.
const SHOT_MAX = 3_500_000;

// shot gives the member the screenshot it just took, in the same answer, so
// that it sees the page and not only the page's text. When the file is too
// big or cannot be read, the answer says to open it with read.
function shot(answer: string) {
	const m = answer.match(/Saved the screenshot as (.+?\.png)/);
	if (!m) return text(answer);
	try {
		if (statSync(m[1]).size > SHOT_MAX) throw new Error("too big");
		const data = readFileSync(m[1]).toString("base64");
		return {
			content: [
				{ type: "text" as const, text: answer + " The picture follows: look at it now." },
				{ type: "image" as const, data, mimeType: "image/png" },
			],
			details: {},
		};
	} catch {
		return text(answer + " The picture could not be shown here: open " + m[1] + " with read and look at it.");
	}
}

const str = (description: string) => ({ type: "string", description });
const opt = (description: string) => ({ type: "string", description });
const list = (description: string) => ({ type: "array", items: { type: "string" }, description });
const flag = (description: string) => ({ type: "boolean", description });

// A message of the Lead's can end a running command (endcmd.go). Pi can only
// end a whole turn, so each shell call runs with an abort signal of its own:
// Pi then kills that command's processes and the turn goes on.
const ENDED = "The Lead's message ended this command after";

export function ender() {
	const running = new Map<string, AbortController>();
	// Ended before Pi began to run them: a call waits on the guard first.
	const early = new Set<string>();
	return {
		end(ids: string[]) {
			for (const id of ids) {
				const c = running.get(id);
				if (c) c.abort();
				else early.add(id);
			}
		},
		wrap: (def: any) => ({
			...def,
			async execute(id: string, params: any, signal: AbortSignal | undefined, onUpdate: any, ctx: any) {
				const own = new AbortController();
				if (early.delete(id)) own.abort();
				running.set(id, own);
				const started = Date.now();
				try {
					return await def.execute(id, params, signal ? AbortSignal.any([signal, own.signal]) : own.signal, onUpdate, ctx);
				} catch (err: any) {
					if (!own.signal.aborted || signal?.aborted) throw err;
					const out = String(err?.message ?? "").replace(/\s*Command aborted$/, "");
					const after = Math.round((Date.now() - started) / 1000);
					return text(`${out ? out + "\n\n" : ""}${ENDED} ${after} s. It did not fail on its own; it may have left work half done.`);
				} finally {
					running.delete(id);
				}
			},
		}),
	};
}

// endableShells puts Pi's own bash and powershell, with that signal, in the
// place of the built-in ones. A tool of an owner's extension stays as it is.
async function endableShells(pi: any, ctx: any, ends: ReturnType<typeof ender>) {
	const builtin = (pi.getAllTools?.() ?? []).filter((t: any) => ["bash", "powershell"].includes(t.name) && t.sourceInfo?.source === "builtin");
	if (!builtin.length) return;
	const sdk: any = await import("@earendil-works/pi-coding-agent");
	const settings = sdk.SettingsManager.create(ctx.cwd, sdk.getAgentDir(), { projectTrusted: ctx.isProjectTrusted() });
	for (const t of builtin) {
		pi.registerTool(
			ends.wrap(
				t.name === "bash"
					? sdk.createBashToolDefinition(ctx.cwd, { commandPrefix: settings.getShellCommandPrefix(), shellPath: settings.getShellPath() })
					: sdk.createPowerShellToolDefinition(ctx.cwd),
			),
		);
	}
}

// The names of the tools the session has declared to the model and not taken
// back: what it loaded stays loaded when it resumes.
function declared(branch: any[]): Set<string> {
	const had = new Set<string>();
	for (const e of branch) {
		if (e.type !== "message" || e.message.role !== "system") continue;
		for (const t of e.message.toolsRemoved ?? []) had.delete(t.name);
		for (const t of e.message.toolsAdded ?? []) had.add(t.name);
	}
	return had;
}

const WEB = ["web_search", "source_check", "fetch_content", "get_search_content"];

// loadLater leaves out of what Pi declares the tools that load when needed,
// but for those the session loaded before, and answers their names. Pi loads
// every name of --tools, deferred ones too, so this runs at each start.
// before is what was loaded before bash was registered again.
function loadLater(pi: any, ctx: any, later: Set<string>, before: string[]): Set<string> {
	const all: any[] = pi.getAllTools?.() ?? [];
	let active: string[] = pi.getActiveTools?.() ?? [];
	const out = new Set<string>();
	// Registering bash again made Pi load all of --tools, also the web tools
	// pi-web-access had left out. web_enable loads them only when all are there.
	if (before.includes("web_enable") && WEB.every((n) => all.some((t) => t.name === n))) {
		active = active.filter((n) => !WEB.includes(n) || before.includes(n));
		WEB.forEach((n) => out.add(n));
	}
	// A Pi that does not know "deferred" reports no exposure: it keeps them all
	// loaded, as does one without tool_search.
	const deferred: string[] = all.filter((t) => later.has(t.name) && t.exposure === "deferred").map((t) => t.name);
	if (deferred.length && all.some((t) => t.name === "tool_search")) {
		const had = declared(ctx.sessionManager.getBranch());
		active = [...active.filter((n) => !deferred.includes(n)), ...deferred.filter((n) => had.has(n)), "tool_search"];
		deferred.forEach((n) => out.add(n));
	} else {
		active = [...active, ...deferred];
	}
	if (deferred.length || out.size) pi.setActiveTools([...new Set(active)]);
	return out;
}

// What a description says of the Lead and other members, and what an agent
// alone in its team reads instead (alone.go; named_test.go reads them all).
const ALONE: [string, string][] = [
	["Lead only. ", ""],
	["another member of your rig-roll team", "the Lead of a team linked to yours"],
	["ask a member something", "ask them something"],
	["The member's worker name, e.g. builder (its copy on the task reaches it), or one copy by name, e.g. builder-2, or a linked team's name", "A linked team's name"],
	["the Lead's files also go", "your files also go"],
	["the first member gets the new words", "the new words are what gets built"],
	["(message the member working on it, or stop it)", "(stop it if the change cannot wait)"],
	["stop a member's stage", "stop a running stage"],
	["a member's stage on the task stops", "the stage running on the task stops"],
	["(a member, the Lead, the merge or the owner;", "(your own work, the merge or the owner;"],
	["its member's turn ends", "its running turn ends"],
	["members' questions, merge", "questions, merge"],
	["once no member is working", "once you are not working"],
	["its builder sees this", "whoever builds it sees this"],
];

// plain rewrites every text of a tool's definition by that table.
const plain = (v: any): any => {
	if (typeof v === "string") return ALONE.reduce((s, [a, b]) => s.split(a).join(b), v);
	if (Array.isArray(v)) return v.map(plain);
	if (v && typeof v === "object") return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, plain(x)]));
	return v;
};

export default function (pi: any) {
	// A tool whose description starts with "Lead only." is registered for the
	// Lead alone. The hub refuses it to every other member anyway, and a
	// tool's definition is sent with every request of a member that has it,
	// used or not.
	// An agent alone in its team goes without the tools about others (alone.go).
	const skip = (process.env.RIGROLL_SKIP || "").split(",");
	// The tools a Lead rarely uses load when needed (later.go): Pi declares a
	// "deferred" tool only once its tool_search has loaded it.
	const later = new Set((LEAD ? process.env.RIGROLL_LATER || "" : "").split(",").filter(Boolean));
	const registerTool = (tool: any) => {
		if (!LEAD && String(tool.description).startsWith("Lead only.")) return;
		if (skip.includes(tool.name)) return;
		if (later.has(tool.name)) tool = { ...tool, exposure: "deferred" };
		// item_update goes only when the agent is alone.
		pi.registerTool(skip.includes("item_update") ? plain(tool) : tool);
	};
	// A restart of rig-roll cuts no running command (restarthold.go): while
	// one waits, a member stops here before its next tool call and its next
	// model call. Once told to wait, only "go" releases it: the server it
	// asks is gone while it restarts. An abort ends the wait, and Pi then
	// runs nothing.
	const held = async (signal?: AbortSignal) => {
		let waiting = false;
		while (!signal?.aborted) {
			try {
				if ((await call("hold", {})) !== "wait") return;
				waiting = true;
			} catch {
				if (!waiting) return;
			}
			await new Promise((r) => setTimeout(r, 500));
		}
	};
	pi.on("context", async (_event: any, ctx: any) => {
		await held(ctx?.signal);
	});
	// The owner's checkout changes only by a merge: rig-roll judges every
	// edit, write and shell command before it runs (guard.go). When it
	// cannot be asked, the call does not run.
	pi.on("tool_call", async (event: any, ctx: any) => {
		// A call another tool makes is part of the command under way.
		if (!event.parentToolCallId) await held(ctx?.signal);
		// A research team's searches open no browser window of their own.
		if (process.env.RIGROLL_REPORT === "1" && event.toolName === "web_search") event.input.workflow = "none";
		if (!["edit", "write", "bash", "powershell"].includes(event.toolName)) return;
		const reason = await call("guard", { tool: event.toolName, path: event.input?.path, command: event.input?.command });
		if (reason) return { block: true, reason };
	});
	registerTool({
		name: "message_member",
		label: "Message a team member",
		description:
			"Send a message to another member of your rig-roll team. It reaches them at once: as a steer while they work, as a new request when they are idle. Use it to ask a member something or hand them information; they answer with message_member too." +
			(LEAD ? " To write to the Lead of a team you share handed work with, give that team's name as to and your task as about." : ""),
		promptSnippet: "Send a message to another member of the team",
		parameters: {
			type: "object",
			properties: {
				to: str("The member's worker name, e.g. builder (its copy on the task reaches it), or one copy by name, e.g. builder-2" + (LEAD ? ", or a linked team's name" : "")),
				text: str("The message"),
				about: opt("The task or item it is about, e.g. T-3 (optional; defaults to the one you work on)"),
				...(LEAD
					? {
							end_command: {
								type: "boolean",
								description:
									"Off by default: the message waits until the command the member runs has ended. true ends every command it is running, with the processes it started, so it reads the message at once. That can leave work half done: use it only for a wait (a sleep, polling) or a run whose result no longer matters. An edit or another tool that is not a command is left to finish.",
							},
						}
					: {}),
			},
			required: ["to", "text"],
		},
		async execute(_id: string, p: any) {
			return text(await call("message_member", p));
		},
	});

	registerTool({
		name: "ask_owner",
		label: "Ask the owner",
		description:
			"Ask the person who owns the project a question that only they can decide. It becomes a decision card with Yes, No and a free answer, read on a phone by someone who knows nothing of your task: use plain words. With several options, the question names the one you recommend, and no says what is done instead. A missing or too long part is refused, and you are told what to change. The answer is sent back to you as a message. Do not poll for it. If what you do next depends on the answer, end your turn: the answer will start your next one. Asked in a stage, the stage then waits for it, and that turn's last message is the hand-over.",
		promptSnippet: "Ask the owner to decide something",
		parameters: {
			type: "object",
			properties: {
				question: str("One line that yes and no both answer, at most 120 characters"),
				why: str("Why the owner is asked, one or two sentences, at most 200 characters"),
				yes: str("What happens on yes, with cost and anything that cannot be undone, at most 150 characters"),
				no: str("What happens on no, at most 150 characters"),
				evidence: list("Up to five short facts the owner needs to decide"),
				about: opt("The task or item it is about, e.g. T-3 (optional)"),
			},
			required: ["question", "why", "yes", "no"],
		},
		// So that a missing part gets rig-roll's sentence, not Pi's error.
		prepareArguments: (args: any) => ({ question: "", why: "", yes: "", no: "", ...args }),
		async execute(_id: string, p: any) {
			return text(await call("ask_owner", p));
		},
	});

	registerTool({
		name: "note_add",
		label: "Keep a note",
		description:
			"Keep a short note for later sessions: facts about the project, how to run things. Each new task starts a fresh session, so notes are your memory across tasks. Do not note where a task stands. Name files instead of pasting them.",
		promptSnippet: "Keep a note for later sessions",
		parameters: {
			type: "object",
			properties: {
				text: str("The note, at most a few lines"),
				until: str("Optional: a task, e.g. T-9. The note holds only until that task is merged; rig-roll removes it then"),
			},
			required: ["text"],
		},
		async execute(_id: string, p: any) {
			return text(await call("note_add", p));
		},
	});

	registerTool({
		name: "note_list",
		label: "List my notes",
		description: "List the notes you keep, with their ids. They are not in your prompt: read them when a task starts.",
		parameters: { type: "object", properties: {} },
		async execute() {
			return text(await call("note_list", {}));
		},
	});

	registerTool({
		name: "note_search",
		label: "Search my notes",
		description: "Find the notes you keep that hold any of the words you give, best first: add other words that may have been used. Your notes are not in your prompt.",
		parameters: { type: "object", properties: { words: str("Words to look for, e.g. T-9 or merge check") }, required: ["words"] },
		async execute(_id: string, p: any) {
			return text(await call("note_search", p));
		},
	});

	registerTool({
		name: "note_remove",
		label: "Remove a note",
		description: "Remove one of your notes that is wrong or no longer needed.",
		parameters: { type: "object", properties: { id: str("The note's id, e.g. N-3") }, required: ["id"] },
		async execute(_id: string, p: any) {
			return text(await call("note_remove", p));
		},
	});

	registerTool({
		name: "send_file",
		label: "Show the owner a file",
		description:
			"Show the owner a file in the project: a screenshot, a report, a changed file. It appears on their page with a button to open its folder. The path must be inside the project. When a phone is paired, the Lead's files also go there through Telegram, which can read them: send nothing secret. The answer says whether the file goes to the phone.",
		promptSnippet: "Show the owner a file",
		parameters: {
			type: "object",
			properties: {
				path: str("Path of the file, absolute or relative to your working folder"),
				caption: opt("One line about it"),
				about: opt("The task or item it is about, e.g. T-3 (optional)"),
			},
			required: ["path"],
		},
		// So that an ask_owner in the same reply cannot reach the owner first.
		executionMode: "sequential",
		async execute(_id: string, p: any) {
			return text(await call("send_file", p));
		},
	});

	registerTool({
		name: "item_update",
		label: "Update an item",
		description: "Change the summary line of one of your items (e.g. T-2), or mark one of your work items open or done.",
		parameters: {
			type: "object",
			properties: { id: str("The item, e.g. T-2"), state: opt("open or done (optional)"), summary: opt("A new one-line summary (optional)") },
			required: ["id"],
		},
		async execute(_id: string, p: any) {
			return text(await call("item_update", p));
		},
	});

	registerTool({
		name: "wake_me",
		label: "Call me back",
		description:
			"Lead only. Be called back when a command ends, so that the owner and the rest do not wait behind it. Start the command in the background, call this, and end your turn. The call is a turn of its own: it comes when the file is there, or after the minutes, whichever is first. In a turn whose answer rig-roll reads (size, route, gate, report and the like), nothing you write after this is taken for the answer: the turn waits and the call asks for it again.",
		promptSnippet: "Be called back when a command ends",
		parameters: {
			type: "object",
			properties: {
				minutes: { type: "number", description: "1 to 60: call after this even if the file has not appeared (required)" },
				file: opt("The file that appears when the command has ended (optional)"),
				command: str("What runs"),
				about: str("What you need it for, one line"),
			},
			required: ["command", "about"],
		},
		async execute(_id: string, p: any, _signal: any, _onUpdate: any, ctx: any) {
			return text(await call("wake_me", { ...p, file: p.file ? resolve(ctx.cwd, p.file) : "" }));
		},
	});

	registerTool({
		name: "task_create",
		label: "Create a task",
		description: "Lead only. Start a new task for the team. Use it when the owner asked for several separate things in one message: make one task per thing, each with a full, self-contained description, and say in your reply which tasks you made. Agreed work goes to waiting (the default), or waits for the tasks it needs: name them in needs, never only in the text (words in the text hold nothing back), and it sits in Blocked and goes to waiting by itself once they are all merged. Lane backlog is only for an idea still to be decided (file it there as a task, not as a note; it costs nothing): it is not in line and never starts by itself; you decide it later (task_move), and in auto mode rig-roll asks you about it when nothing waits to start.",
		parameters: {
			type: "object",
			properties: {
				text: str("What the task is, with all the context it needs"),
				title: opt("A short title (optional)"),
				about: opt("The task this one is split from, e.g. T-14 (optional)"),
				lane: { type: "string", enum: ["waiting", "backlog"], description: "waiting (the default) puts it in line; or backlog" },
				needs: list("The tasks that must be merged before it starts, e.g. [\"T-9\"] (optional)"),
				noMerge: { type: "boolean", description: "Not for merging: for a study, an audit or a trial, something to read. It runs as usual, but has no merge card; it ends Done with its work kept on its branch (optional)" },
			},
			required: ["text"],
		},
		async execute(_id: string, p: any) {
			return text(await call("task_create", p));
		},
	});

	// A team that works on code (junk.go). The guide is a skill's, so it loads
	// only when a clean-up runs.
	if (process.env.RIGROLL_JUNK === "1") registerTool({
		name: "junk_list",
		label: "Clean-up list",
		description: "The list of a clean-up of junk code; use it only as clean-up.md of your slop-check skill says.",
		parameters: {
			type: "object",
			properties: {
				action: { type: "string", enum: ["size", "show", "add", "check", "keep", "file"] },
				list: opt("The clean-up's name"),
				paths: list("size, show: only these files or folders"),
				since: opt("size: only files changed since, as git reads a date"),
				findings: { type: "array", items: { type: "object" }, description: "add" },
				verdicts: { type: "array", items: { type: "object" }, description: "check; keep: [{id, why}]" },
				groups: { type: "array", items: { type: "object" }, description: "file: [{title, ids}]" },
				card: opt("file: the owner's Yes; keep: his No"),
			},
			required: ["action"],
		},
		async execute(_id: string, p: any) {
			return text(await call("junk_list", p));
		},
	});

	// Only a team whose blueprint asks for goals has this one.
	if (process.env.RIGROLL_GOALS === "1") registerTool({
		name: "goal_split",
		label: "Split a goal",
		description: "Lead only. File all the pieces of a goal in one call; a new call replaces the old split. Each piece: key (p1, p2 ...), title, what it is (its builder sees this and the goal's words), done (how to tell it is done), files (the files or folders it owns, from the project's root) and needs (the keys of the pieces that must be merged first). noCheck: true marks a piece that changes nothing the check could test, such as notes, findings or a report: it goes onto the goal's branch without the check, so the pieces that need it start at once (the goal's end still checks everything). Never mark code, or docs, prompts or templates that tests read. Two pieces that could run together, neither needing the other also through others, must not own the same file or a folder that holds it (where two parts must edit one file, also for a one-line edit, make them one piece or have one need the other), and needs must not go in a circle. A split with a narrow place is filed only with a reason: a step in which fewer than half of the workers have a piece while as many pieces as workers, or more, wait behind it (one piece that gathers everything at the end is none). Keep clear of one: write what every piece needs into the pieces themselves when it is short; cut the other shared things (types, interfaces, registration points, test helpers) so that each part holds up only the pieces that use it; or let the others start on a first draft and bring their results in line at the end. The plan then goes on one card, which you cannot answer: in auto mode the pieces start by themselves unless another team gave the goal, else no piece starts before a Yes. They go to free workers without a turn of yours. Stopping the goal stops its pieces. At a goal's end a call adds small pieces for what must still be fixed.",
		parameters: {
			type: "object",
			properties: {
				task: opt("The goal, e.g. T-4; left out, the goal of the split turn you are on"),
				pieces: {
					type: "array",
					items: {
						type: "object",
						properties: {
							key: str("A short name, e.g. p1"),
							title: str("A short title"),
							what: str("What the piece is"),
							done: str("How to tell it is done"),
							files: list("The files or folders it owns"),
							needs: list("The keys of the pieces it needs first (optional)"),
							noCheck: flag("Changes nothing the check could test (optional)"),
						},
						required: ["key", "title", "what", "done", "files"],
					},
					description: "Every piece of the goal",
				},
				workers: {
					type: "object",
					properties: { number: { type: "integer", description: "Workers at once" }, words: str("The words of the goal that name it, copied exactly, e.g. 10 workers; rig-roll refuses words the goal does not have") },
					required: ["number", "words"],
					description: "Only when the goal names a number of workers (optional)",
				},
				cap: {
					type: "object",
					properties: { number: { type: "number", description: "Dollars; 0 for no cap" }, words: str("The words of the goal that name it, copied exactly, e.g. no cap; rig-roll refuses words the goal does not have") },
					required: ["number", "words"],
					description: "Only when the goal names a spending cap (optional)",
				},
				reason: opt("Why one thing really has to come first; only for a split with a narrow place that cannot be cut wider"),
			},
			required: ["pieces"],
		},
		async execute(_id: string, p: any) {
			return text(await call("goal_split", p));
		},
	});

	if (process.env.RIGROLL_GOALS === "1") registerTool({
		name: "goal_change",
		label: "Settle a piece in trouble",
		description: "Lead only. Settle a goal's pieces in trouble in one call; all of it happens or nothing. Finished pieces cannot change; noCheck, needs and the files of unfinished pieces follow the rules of goal_split.",
		parameters: {
			type: "object",
			properties: {
				task: opt("The goal, e.g. T-4; left out, the goal of the turn you are on"),
				retry: list("Keys of pieces in trouble to try again as they are, keeping their branch and work (optional)"),
				drop: list("Keys of unfinished pieces to leave out; pieces that need one wait until you replace it or take it out of their needs (optional)"),
				change: {
					type: "array",
					items: {
						type: "object",
						properties: {
							key: str("The piece to change"),
							title: opt("A new title (optional)"),
							what: opt("What the piece is now (optional)"),
							done: opt("How to tell it is done now (optional)"),
							files: list("The files or folders it owns now (optional)"),
							needs: list("The keys of the pieces it needs now; an empty list for none (optional)"),
							noCheck: flag("Sets or clears: changes nothing the check could test (optional)"),
						},
						required: ["key"],
					},
					description: "Unfinished pieces to change; a changed piece in trouble is tried again (optional)",
				},
				add: {
					type: "array",
					items: {
						type: "object",
						properties: {
							key: str("A key not used before"),
							title: str("A short title"),
							what: str("What the piece is"),
							done: str("How to tell it is done"),
							files: list("The files or folders it owns"),
							needs: list("The keys of the pieces it needs first (optional)"),
							replaces: opt("The piece this one stands in for; pieces that needed it need this one (optional)"),
							noCheck: flag("Changes nothing the check could test (optional)"),
						},
						required: ["key", "title", "what", "done", "files"],
					},
					description: "New pieces, to split a piece again (optional)",
				},
			},
		},
		async execute(_id: string, p: any) {
			return text(await call("goal_change", p));
		},
	});

	registerTool({
		name: "task_edit",
		label: "Edit a task",
		description:
			"Lead only. Change a task. One that waits in line or in Blocked and has not started yet takes a new title, a new whole request (text), or a short correction added to the request with today's date (add). It keeps its id and its place in line, and the first member gets the new words. A task in the Backlog can be edited the same way. When the owner changes their mind about a task that has not started, edit it; do not stop it and create a new one. A task that has started keeps its text (message the member working on it, or stop it), but its title can still be changed: send id and title only. What counts as done on a started task that has not ended can be replaced: send id, criteria (the whole new list, 1 to 5; the team's standing criteria stay by themselves) and reason, which the owner reads in the task's chat. Do it when the owner cuts or changes what a started task must do, or the work shows a criterion is wrong, never only to get it passed. Whoever works on it is told without being stopped, marks already given go and are judged again, and brief.md, the review, your judging and the merge card use the new list. With auto mode off the owner says Yes on a card first. The title follows the title rule in your prompt. needs replaces the list of tasks it waits for: it sits in Blocked until they are all merged. When a needed task is stopped or closed without a merge, the task stays in Blocked and you are told once: change its needs, or stop it.",
		promptSnippet: "Change a waiting task, or a started task's criteria",
		parameters: {
			type: "object",
			properties: {
				id: str("The task, e.g. T-7"),
				title: opt("A new title (optional)"),
				text: opt("A new text for the whole request (optional)"),
				add: opt("A short correction added to the end of the request, dated (optional)"),
				needs: list("The whole new list of tasks that must be merged before it starts; [] drops them (optional)"),
				noMerge: { type: "boolean", description: "Set (true) or take off (false) \"not for merging\", for a study, an audit or a trial: no merge card, the task ends Done with its work kept on its branch. Works on a started task too, until it ends (optional)" },
				criteria: list("The whole new list of what counts as done, for a started task; send it with reason and nothing else (optional)"),
				reason: opt("Why the criteria change; the owner reads it (with criteria only)"),
			},
			required: ["id"],
		},
		async execute(_id: string, p: any) {
			return text(await call("task_edit", p));
		},
	});

	registerTool({
		name: "task_stop",
		label: "Stop a task",
		description: "Lead only. Stop a running or queued task (e.g. T-3): its member's turn ends, it leaves the queue, and the next task starts. On an open task that is not in line (task_list shows it as stuck) it closes the task. Nothing is merged; the work stays on its branch, and the owner can reopen it. Stop a task only when the owner asks, or when the work is clearly pointless; give a reason, the owner sees it.",
		parameters: {
			type: "object",
			properties: { id: str("The task, e.g. T-3"), reason: opt("Why, in a few plain words; the owner sees it (optional)") },
			required: ["id"],
		},
		async execute(_id: string, p: any) {
			return text(await call("task_stop", p));
		},
	});

	registerTool({
		name: "scale_role",
		label: "Scale a member",
		description:
			"Lead only. Fix a member (a role such as builder) at a number of copies within its lowest and highest, or give it back to automatic scaling with count \"auto\". rig-roll starts and stops copies by itself as work waits; fix a number only when you know more work is coming. With Scaling off, fix one, here or with team_seat, only when the owner asks. To go past the bounds or change a number the owner fixed, use team_seat (action scale, anyway true); the Lead always runs as one. A number you fix ends by itself once nothing has waited for that member for the idle wait. Say why: it is kept in the Scaling log.",
		promptSnippet: "Fix a member at a number of copies",
		parameters: {
			type: "object",
			properties: {
				role: str("The member, e.g. builder"),
				count: { anyOf: [{ type: "integer", minimum: 0 }, { type: "string", enum: ["auto"] }], description: "How many copies, or \"auto\"" },
				why: str("Why, in a few plain words; the owner reads it"),
			},
			required: ["role", "count", "why"],
		},
		async execute(_id: string, p: any) {
			return text(await call("scale_role", p));
		},
	});

	registerTool({
		name: "seat_remove",
		label: "Remove a seat",
		description:
			"Lead only. Take a seat (a member such as builder2) out of the team, only when the owner asks. Its copies stop, its tab goes away, and its files move to .rig-roll/retired/<name>/ and nothing is deleted; when it is a near-copy of another seat, its notes join that seat's. rig-roll refuses the Lead, a seat a stage of the blueprint names (team_seat remove_stage takes the stage out first), and a seat with a copy at work. team_seat put_back brings it back. Say why: the owner reads it.",
		promptSnippet: "Remove a seat from the team",
		parameters: {
			type: "object",
			properties: {
				role: str("The seat, e.g. builder2"),
				why: str("Why, in a few plain words; the owner reads it"),
				team: opt("A crew made for your team (name or id), to remove its seat; leave out for your own team"),
			},
			required: ["role", "why"],
		},
		async execute(_id: string, p: any) {
			return text(await call("seat_remove", p));
		},
	});

	registerTool({
		name: "task_move",
		label: "Move a task in line",
		description:
			"Lead only. Change the order of tasks that have not started yet: put one first, last, or before or after another such task. A task that has started is never in line: it goes on before every task that has not started. Use it when the owner asks for something sooner. A place in line does not make a task wait for a merge: use needs for that (task_edit). The answer shows the line in its new order. With lane instead of where, move a task to another lane by hand (backlog, waiting, blocked, the name of a stage of the blueprint such as build, lead, owner, merging, done, stopped): say the lane you saw it in as seen; a move that would stop a member's stage is refused until you add sure true; blocked needs need, the task it waits for. Into backlog goes only a task in waiting that has not started, or a stopped one (its branch is kept); from backlog a task goes to waiting, or to done to close it. A task the owner put in the Backlog is started or closed only on the owner's word: put it to them with ask_owner. rig-roll refuses a move the lanes do not allow.",
		promptSnippet: "Change the order of waiting tasks",
		parameters: {
			type: "object",
			properties: {
				id: str("The task to move, e.g. T-7"),
				where: { type: "string", enum: ["first", "last", "before", "after"], description: "Where it goes in line (or give lane)" },
				ref: opt("The other task, with before or after, e.g. T-5"),
				lane: opt("Move the task to this lane by hand instead: backlog, waiting, blocked, a stage's name such as build, lead, owner, merging, done or stopped"),
				seen: opt("With lane: the lane you saw the task in; a task that moved meanwhile is not moved"),
				need: opt("With lane blocked: the task it waits for, e.g. T-5"),
				sure: { type: "boolean", description: "With lane: go on although a member's stage on the task stops" },
			},
			required: ["id"],
		},
		async execute(_id: string, p: any) {
			return text(await call("task_move", p));
		},
	});

	registerTool({
		name: "task_list",
		label: "See the line of tasks",
		description: "Lead only. See the tasks running now, the started tasks and what each waits for (a member, the Lead, the merge or the owner; they go before any new task), and the tasks not started yet, in the order they start; the open tasks that are not in line (stopped or stuck); and every open card with who it waits on, the owner or you. Check it before you say nothing is waiting. The Backlog (work kept for later) is one line with its count and the age of the oldest; backlog true names its tasks. Tasks done more than 30 days ago are in the archive and not in this list: archived true lists them instead, words finds one; it can be read, not started again.",
		promptSnippet: "See the line of tasks",
		parameters: { type: "object", properties: { backlog: { type: "boolean", description: "Name every task in the Backlog too (optional)" }, archived: { type: "boolean", description: "List the archived tasks instead: those done more than 30 days ago (optional)" }, words: { type: "string", description: "With archived: only tasks whose id, title or messages hold every one of these words (optional)" } } },
		async execute(_id: string, p: any) {
			return text(await call("task_list", p));
		},
	});

	registerTool({
		name: "card_answer",
		label: "Answer a member's question",
		description:
			"Lead only. In auto mode, a member's ask_owner question comes to you first, as a message naming its card (D-n). Answer it for the owner: yes, no, or other with your own words in text; a message_member reply does not answer a card. The member gets your answer as if the owner gave it. Pass it on to the owner with answer owner only when it truly needs them.",
		promptSnippet: "Answer a member's question card",
		parameters: {
			type: "object",
			properties: {
				card: str("The card's id, e.g. D-12"),
				answer: { type: "string", enum: ["yes", "no", "other", "owner"], description: "yes, no, other (your own words in text), or owner to pass it on" },
				text: opt("Your own words, with answer other"),
			},
			required: ["card", "answer"],
		},
		async execute(_id: string, p: any) {
			return text(await call("card_answer", p));
		},
	});

	// The Lead's grouped tools: whatever the owner can do to the team on the
	// page, the Lead can do with one of these (the table is
	// internal/web/actions.go). Each change needs a reason, which the owner
	// reads in the team's activity.
	const reason = str("Why, in a few plain words; the owner reads it in the team's activity");
	const num = (description: string) => ({ type: "number", description });
	const bool = (description: string) => ({ type: "boolean", description });
	const group = (name: string, label: string, description: string, actions: string[], properties: any, needReason = true) =>
		registerTool({
			name,
			label,
			description,
			promptSnippet: label,
			parameters: {
				type: "object",
				properties: { action: { type: "string", enum: actions, description: "What to do" }, ...properties, ...(needReason ? { reason } : {}) },
				required: needReason ? ["action", "reason"] : ["action"],
			},
			async execute(_id: string, p: any) {
				return text(await call(name, p));
			},
		});

	group(
		"team_seat",
		"Change a seat",
		"Lead only. Do to a seat (a member such as builder, or one copy such as builder-2) what the owner can on its tab and in Settings, Members. set: its model and other settings. order: the order of the tabs. stop: end its turn (a working copy needs anyway true). fresh: a fresh session with a handover note. compact: compact its context. scale: fix its copies, or give them back. bounds: its lowest and highest. send_now: give a waiting message to a copy now. add_stage: a new stage. remove_stage: take a stage out, only when the owner asks; what led to it goes where it went. It is refused while a task stands at the stage, for the only stage, and where a stage chooses by condition. put_back: bring a removed seat back as it was, only when the owner asks; it gets no stage. You cannot stop, fresh-start, compact or scale yourself, nor fix a seat a stage needs at 0.",
		["set", "order", "stop", "fresh", "compact", "scale", "bounds", "send_now", "add_stage", "remove_stage", "put_back"],
		{
			team: opt("A crew made for your team (name or id): do it to the crew's seats instead, its Lead's included, and only set (model, thinking, toolsOff, sections), scale, bounds and remove_stage; leave out for your own team"),
			member: opt("The seat, e.g. builder, or a copy, e.g. builder-2; put_back: the removed seat's folder, as team_read lists it under removed"),
			model: opt("set: provider/id, or latest/opus, sonnet, astra, sol, carbon, neon or grok to stay on the newest"),
			thinking: opt("set: off, minimal, low, medium, high, xhigh or max"),
			handoverTokens: num("set: context tokens before the member starts fresh, 0 for never, your own too; all its copies share it"),
			displayName: opt("set: the name shown"),
			toolsOff: list("set: everything to switch off, the whole list: tool names, skill:<name>, and extra:web or extra:design for a whole package (web search, or mock pages with impeccable). ext:<id> alone switches off one of the owner's own Pi extensions, listed under own in team_read, and keeps the rest; only the owner switches one on"),
			sections: { type: "object", additionalProperties: { type: "string" }, description: "set: the prompt sections to change, name → new text. By key (heading), either one in any case: role (Role), does (What it does), never (What it must not do), report (How it reports), done (When the work counts as done), facts (Project facts). The sections you do not send are kept; empty text removes a section; any other name is refused. The section rules (Rules) is the owner's: a change to it is refused" },
			order: list("order: the members in tab order"),
			count: { anyOf: [{ type: "integer", minimum: 0 }, { type: "string", enum: ["auto"] }], description: "scale: copies, or \"auto\"" },
			lowest: num("bounds: lowest copies"),
			highest: num("bounds: highest copies"),
			anyway: bool("Go ahead although it stops work under way, goes past the lowest and highest, or changes a number the owner fixed"),
			instructions: opt("compact: what to keep"),
			wait: opt("send_now: the waiting message, e.g. W-2"),
			copy: opt("send_now: the copy, e.g. builder-1"),
			stage: opt("add_stage: the new stage's name; remove_stage: the stage to remove"),
			after: opt("add_stage: the stage it comes after"),
			worker: opt("add_stage: the member who works it"),
			prompt: opt("add_stage: what the stage does"),
		},
	);

	group(
		"team_task",
		"Change a task",
		"Lead only. Do to a task what the owner can on the page. create (title, text, about, needs, lane: waiting or backlog), edit a task that has not started (id, title, text or add, needs), or only the title of a started one, close any task or item (a running one stops; nothing is merged), reopen (back in line), stop, continue a stopped one, move in line (where first, last, before or after, ref), recheck (run the check again), hand (team, then ids for tasks that have not started, or title and text for a new goal: a linked team does the work and it comes back here for review and merge; only when the owner asked you to), take_back (id: a task another team has comes back to Waiting and that team stops).",
		["create", "edit", "close", "reopen", "stop", "continue", "move", "recheck", "hand", "take_back"],
		{
			id: opt("The task, e.g. T-7"),
			title: opt("create, edit: the title"),
			text: opt("create, edit: the whole request"),
			add: opt("edit: a small dated correction"),
			needs: list("create, edit: the tasks that must be merged before it starts; on edit the whole new list, [] drops them"),
			noMerge: bool("create, edit (until it ends), hand: \"not for merging\", for a study, an audit or a trial: no merge card, its work stays on its branch; false takes it off"),
			about: opt("create: the task it comes from"),
			lane: { type: "string", enum: ["waiting", "backlog"], description: "create: waiting (the default) puts it in line; or backlog" },
			where: opt("move: first, last, before or after"),
			ref: opt("move: the other task"),
			team: opt("hand: the linked team, by name or id"),
			ids: list("hand: the tasks, e.g. [\"T-5\", \"T-8\"]"),
		},
	);

	group(
		"team_card",
		"Answer a card",
		"Lead only. Answer any open card as the owner could, whoever raised it: members' questions, merge, gate, team change (fold) and conflict cards (answer yes, no or other with text; confirm true merges although the check failed). pass hands a card you hold to the owner, with reason saying why only the owner can decide it. A card of a team you gave work to is yours to answer for the owner; with Yes on its plan or cap card, workers and cap change the numbers. Cards asking the owner to approve something you asked for, your retro's proposals, and the card about unmerged branches are theirs alone; spend and link cards need the owner's leave in Settings.",
		["answer", "pass"],
		{
			card: str("The card, e.g. D-12"),
			answer: { type: "string", enum: ["yes", "no", "other"], description: "answer: yes, no or other" },
			text: opt("answer: your own words, with other"),
			confirm: bool("answer: merge although the check failed"),
			workers: { type: "integer", description: "answer: the number of workers on a plan card" },
			cap: { type: "number", description: "answer: the cap in USD on a plan or cap card" },
		},
	);

	group(
		"team_settings",
		"Change the team's settings",
		"Lead only. Change the team's settings. set: change them. retro: ask for a retro now, when the owner wants one; it comes to you as a turn of its own. export: write the team's definition to a folder. definition_preview: what updating the team's definition from its source folder would change, file by file; definition_update does it (the owner's bounds are kept; members get new tools at their next start) and asks the owner first unless they let you; definition_undo puts the files of the last update back. tidy_preview: what the next tidy-up removes (folders, merged branches, sessions and files that no open task needs) and what it keeps, and why; tidy does it now, which rig-roll also does by itself at start, once a day and when a task ends. Branches that were never merged go only by the owner's answer on a card. model_fallback: when an Anthropic model with a usage limit of its own, such as Fable, reaches percent of that limit, its members run on the fallback model until it resets. These ask the owner first on a card, unless they let you in Settings: money, auto, delete_team. These always ask: lead_free, and send_to (main and master only the owner picks, in Settings).",
		["set", "retro", "money", "auto", "send_to", "lead_free", "model_fallback", "export", "definition_preview", "definition_update", "definition_undo", "tidy_preview", "tidy", "delete_team"],
		{
			team: opt("A crew made for your team (name or id), yours to set up: only set (check, teamCap, tasksAtOnce, scaling), money, auto, send_to and delete_team. It is done at once, the daily limit and switching auto on too, the crew's activity shows it with your reason and its Lead is told what concerns its work; auto off, send_to and delete_team always ask the owner. Leave out for your own team"),
			name: opt("set: the team's name"),
			teamCap: num("set: the most copies the team runs, the Lead included"),
			idleMinutes: num("set: minutes before an idle copy stops"),
			check: opt("set: the check command, empty for none"),
			route: bool("set: the small route on or off"),
			retroEvery: num("set: how many merged tasks your retro comes after, 0 for never by itself"),
			tasksAtOnce: {
				anyOf: [{ type: "integer", minimum: 1 }, { type: "string", enum: ["auto"] }],
				description: 'set: how many tasks may be started at once, or "auto" for rig-roll to decide; lowering it stops nothing, new tasks wait',
			},
			scaling: bool("set: Scaling on or off, only when the owner asks; on, rig-roll adds copies while work waits"),
			spendLimit: num("money: USD a day, 0 for none"),
			slowAtPercent: num("money: percent of the daily limit to slow down at"),
			pauseAtPercent: num("money: percent of the account's 5-hour or weekly limit at which the team pauses until it resets, 0 for off"),
			auto: bool("auto: auto mode on or off"),
			sendTo: opt('send_to: the branch at the project\'s git address that rig-roll sends merged work to after each merge, "" for off'),
			leadFree: { type: "object", additionalProperties: { type: "boolean" }, description: "lead_free: action → true to do it without asking" },
			modelFallback: {
				type: "object",
				description: "model_fallback: the rule for one model",
				properties: {
					model: opt("the Anthropic model, provider/id, e.g. anthropic/claude-fable-5-2"),
					fallback: opt("the model to run on meanwhile, provider/id"),
					percent: num("the percent of the model's own limit to switch at, 1 to 100 (95 by default)"),
					on: bool("the rule on or off"),
				},
			},
			dir: opt("export: the folder; definition_*: the source folder (empty for the project's factory/)"),
			prompts: bool("definition_preview, definition_update: take the source's prompt text too (by default each member's own is kept)"),
		},
	);

	group(
		"team_pause",
		"Pause or resume all work",
		"Lead only. Only on the owner's word, never by your own choice: when the owner says to pause or hold all work for now, use it. pause: the team and the crews made for it start nothing new, and whoever is working stops before the next model call; a command under way may finish, and you still answer the owner. Stop no task by hand for it. resume: everything the pause held goes on where it was. until: \"5h\" ends the pause at the reset of the 5-hour limit, or give a time; leave it out to wait for the owner's word. team: a crew made for your team, for it alone.",
		["pause", "resume"],
		{
			team: opt("A crew made for your team (name or id), to pause or resume it alone; leave out for your own team and its crews"),
			until: opt("pause: \"5h\", a time such as 18:00 or 2006-01-02 15:04 in the owner's zone, or nothing"),
		},
	);

	group(
		"team_links",
		"Change links to other teams",
		"Lead only. Links pass a team's finished work on to another team. A link with when \"hand\" passes only what you hand over (team_task hand), to a team on this computer that works on a clone of this repository. add (to, from, prompt, ask, into, when): the prompt is the owner's instruction in plain words, what the other team's Lead should do with work that comes in. ask (link, ask true or false), prompt (link, prompt), into (link, into: waiting, the default, or backlog, where the other team keeps the work for later), remove (link). One end may be a team on a connected server, written server~team (both ids). These reach past this team, so they ask the owner first on a card unless they let you in Settings. A crew made for your team is linked like any team, its id in from or to.",
		["add", "ask", "prompt", "into", "remove"],
		{
			link: opt("ask, prompt, remove: the link's id"),
			from: opt("add: the team it passes from (this one by default)"),
			to: opt("add: the team it passes to"),
			prompt: opt("add, prompt: what should happen with the work passed on, in plain words"),
			ask: bool("add, ask: ask the owner before passing work on"),
			into: { type: "string", enum: ["waiting", "backlog"], description: "add, into: the other team's lane the work goes into" },
			when: { type: "string", enum: ["done", "hand"], description: "add: done (the default) passes finished work on; hand passes only what you hand over" },
		},
	);

	group(
		"team_schedule",
		"Schedules",
		"Lead only. The tasks the team opens by itself. When the owner asks for something every morning, every few hours or again and again, make a schedule of it (add) instead of doing it once. list; add; change; switch: on or off, or sending its results; remove; run: opens its task now. \"always\" starts the next task a pause after the last ended and needs a daily spend limit. No card is raised: do it on the owner's word.",
		["list", "add", "change", "switch", "remove", "run"],
		{
			id: opt("change, switch, remove, run: the schedule, e.g. SC-1"),
			text: opt("add, change: the task's text, as the owner would write it"),
			kind: { type: "string", enum: ["daily", "weekdays", "every", "always", "cron"], description: "add, change: when it runs" },
			at: opt("daily, weekdays: the time of day, e.g. 08:00"),
			every: num("every: hours between two runs"),
			pause: num("always: minutes after the last task ended"),
			cron: opt("cron: five fields, @daily or @every 90m"),
			zone: opt("A time zone such as Europe/Berlin. Times are in the owner's; give it only when the owner names one"),
			enabled: bool("switch: on or off"),
			send: bool("add, change, switch: \"Send me the result\": each task's whole result goes to the owner's phone, when he asks for that and has one paired"),
		},
	);

	group(
		"team_notes",
		"Any member's notes",
		"Lead only. list, add (text) or remove (id) the notes of any member, as the owner can on its tab.",
		["list", "add", "remove"],
		{ member: str("The member, e.g. builder"), text: opt("add: the note"), id: opt("remove: the note, e.g. N-3") },
	);

	registerTool({
		name: "skill_propose",
		label: "Propose a skill",
		description:
			"Lead only. Propose a skill from the internet for a member. rig-roll fetches it from its public GitHub repository, and the owner decides on a card where he can read every file; only his Yes adds it, at the commit he saw. When the repository has several skills you get their folders: call again with one as path. A skill that was added can be switched off with team_seat set, toolsOff skill:<name>. A skill for a crew's member is the owner's, on the crew's page.",
		promptSnippet: "Propose a skill from the internet for a member",
		parameters: {
			type: "object",
			properties: {
				member: str("The member who gets it, e.g. builder"),
				address: str("A skills.sh page, owner/repo/skill, or a GitHub link to the skill's folder or its SKILL.md"),
				path: opt("The skill's folder in the repository, when it has several"),
				reason: str("Why this member needs it, in a few plain words; the owner reads it on the card"),
			},
			required: ["member", "address", "reason"],
		},
		async execute(_id: string, p: any) {
			return text(await call("skill_propose", p));
		},
	});

	registerTool({
		name: "extra_install",
		label: "Ask to install a package",
		description:
			"Lead only. Ask to install on this computer the package an extra needs: web (web search) or design (mock pages), when a member's extra needs it and it is not installed. The owner decides on a card; only his Yes installs it, and every member with the extra has it at its next start.",
		promptSnippet: "Ask to install web search or mock pages",
		parameters: {
			type: "object",
			properties: {
				extra: str("web or design"),
				reason: str("Why the team needs it, in a few plain words; the owner reads it on the card"),
			},
			required: ["extra", "reason"],
		},
		async execute(_id: string, p: any) {
			return text(await call("extra_install", p));
		},
	});

	registerTool({
		name: "team_read",
		label: "See the team as the owner does",
		description:
			"Lead only. The team as the owner's page shows it: every seat with its copies and what each is doing, the tasks and the line, every open card with who it waits on, holds, the Scaling list, today's spend and the limits, the settings, the Analytics page's flow figures (time per lane, tasks sent back, cost by seat and the tasks standing longest), and your actions (one with no how is done at once; the others say how they ask the owner). Read this instead of the files in .rig-roll. Every part is short and safe to call at any time: seats without their prompts and tools, and the newest 10 lines of the Scaling log.",
		promptSnippet: "See the team as the owner does",
		parameters: {
			type: "object",
			properties: {
				what: opt("all (the default), team, tasks, cards, scale, money, settings, flow, usage or actions; all leaves out flow and usage. usage: what was spent by seat, day, task and tool, and how much was read from the cache"),
				team: opt("A crew made for your team (name or id), shown the same way; no other team, a linked one neither. Leave out for your own team"),
				member: opt("with what team: that one seat (or a copy's seat) in full, e.g. builder: its prompt sections, its tools and the ones switched off, and how many notes it has"),
				limit: num("with what scale: how many Scaling lines (10 by default)"),
				period: opt("with what flow or usage: today, 7d or all (the default)"),
			},
		},
		async execute(_id: string, p: any) {
			return text(await call("team_read", p));
		},
	});

	// The decisions log (.rig-roll/decisions.jsonl): every member searches
	// it; the Lead adds and imports.
	registerTool({
		name: "log_search",
		label: "Search the decisions log",
		description:
			"Search the team's decisions log: the decisions and findings the team has recorded. words: any may match, best first, any case, in the id, title, reason and task, so add other words and names that may have been used; no words lists the latest. kind: decision, finding or retro. task: e.g. T-12. id: one entry, e.g. E-7, in full. limit: how many (20, at most 100). An entry a later one replaced is left out; id still finds it.",
		promptSnippet: "Search the team's decisions log",
		parameters: {
			type: "object",
			properties: {
				words: opt("Words to search for (optional)"),
				kind: opt("decision, finding or retro (optional)"),
				task: opt("Only entries from this task, e.g. T-12 (optional)"),
				id: opt("One entry, e.g. E-7 (optional)"),
				limit: { type: "integer", description: "How many entries, 20 by default, at most 100" },
			},
		},
		async execute(_id: string, p: any) {
			return text(await call("log_search", p));
		},
	});

	registerTool({
		name: "log_add",
		label: "Add to the decisions log",
		description:
			"Lead only. Add an entry to the team's decisions log. Entries are never changed; to change an earlier decision, add a new one with replaces naming it (e.g. E-4), and the earlier one shows as replaced.",
		promptSnippet: "Add a decision or finding to the log",
		parameters: {
			type: "object",
			properties: {
				kind: { type: "string", enum: ["decision", "finding"], description: "decision or finding" },
				title: str("One line: what was decided or found (at most 160 characters)"),
				why: str("The reason or the evidence, in plain words (at most 4,000 characters)"),
				task: opt("The task it came from, e.g. T-12 (optional)"),
				replaces: opt("The earlier entry this one replaces, e.g. E-4 (optional)"),
			},
			required: ["kind", "title", "why"],
		},
		async execute(_id: string, p: any) {
			return text(await call("log_add", p));
		},
	});

	// Only the Lead of the team that works on rig-roll itself gets this one.
	if (process.env.RIGROLL_CAN_REBUILD === "1") {
		registerTool({
			name: "hub_rebuild",
			label: "Rebuild rig-roll",
			description:
				"Lead only. Rebuild rig-roll from its checkout and restart it, as the owner's Rebuild button does. Use it only after merged work that changes rig-roll itself, never in the middle of a task. It does not build at once: from the moment you call it no new stage starts in any team, the running stages finish, and once no member is working (your own turn counts, so finish your reply) it builds and restarts once; the line then goes on by itself. You get one line when rig-roll runs on the new build, or the build error if it fails. Call it with cancel true to stop a rebuild set for later; the line goes on at once.",
			promptSnippet: "Rebuild and restart rig-roll when the team is idle",
			parameters: {
				type: "object",
				properties: { cancel: { type: "boolean", description: "true to cancel a rebuild set for later (optional)" } },
			},
			async execute(_id: string, p: any) {
				return text(await call("hub_rebuild", p));
			},
		});
	}

	// Only the Lead of the team that works on rig-roll itself gets this one too.
	if (process.env.RIGROLL_MAKES_TEAMS === "1") {
		registerTool({
			name: "team_new",
			label: "New team",
			description:
				"Lead only. Make a new team (action team) or a crew for this team (action crew), only when the owner asks for one. A team takes a name, a template and one of: folder (a full path, or one that starts with ~), git (an https or ssh address that needs no key, with branch if not its default one), or neither, for a new folder under rig-roll's projects folder. A crew takes a name, a template and, if you like, prompt (what this team hands it): it works on its own clone of this team's project and is linked to this team. Templates: starter (a Lead, Analyst, Builder and Reviewer; taken when you name none), workers, swarm, debug, solo, research (finds things out; needs no code; never a crew), rig-roll. Never ask for or take a key, token or password in the chat: the owner makes a team that needs one in the New factory window. In a turn the owner's own message started it is done at once; in any other turn it goes to him on an approve card. When his message asks, make it in that same turn. Then tell him its name, its folder and its address on the page, as the answer gives them.",
			promptSnippet: "Make a new team, or a crew for this one",
			parameters: {
				type: "object",
				properties: {
					action: { type: "string", enum: ["team", "crew"] },
					name: str("the new team's name"),
					template: opt("the template's id, e.g. research (optional; starter)"),
					folder: opt("team: the project folder (optional)"),
					git: opt("team: a git address that needs no key (optional)"),
					branch: opt("team, with git: the branch (optional)"),
					prompt: opt("crew: the words on the link, what this team hands the crew (optional)"),
					reason: str("why, in a few plain words; the owner reads it"),
				},
				required: ["action", "name", "reason"],
			},
			async execute(_id: string, p: any) {
				return text(await call("team_new", p));
			},
		});
	}

	// The extra tools: only those the role's spec asks for (x-rig-roll extras).
	const EXTRAS = new Set((process.env.RIGROLL_EXTRAS ?? "").split(",").filter(Boolean));
	const int = (description: string) => ({ type: "integer", description });
	if (EXTRAS.has("browser")) {
		registerTool({
			name: "testhub",
			label: "Test hub",
			description:
				"Start, stop or check your test hub: a copy of rig-roll built from your task's worktree, on its own free port, with its own data folder and a fake Pi, never the owner's hub or data. start builds and starts it (up to a few minutes) and answers with its address; then use the browser tool on it. It stops with stop, and when your Pi ends.",
			promptSnippet: "Start or stop a test copy of rig-roll to look at in the browser",
			parameters: { type: "object", properties: { action: str("start, stop or status") }, required: ["action"] },
			async execute(_id: string, p: any) {
				return text(await call("testhub", p));
			},
		});
		// One call's fields; a steps call takes a list of them.
		const one = {
			url: opt("open, goto: an address of the test hub"),
			target: opt("an element ref from the snapshot, e.g. e15, or a selector"),
			text: opt("fill, select, type: the text"),
			key: opt("press: the key"),
			name: opt("screenshot: a file name without .png, e.g. settings-window"),
			code: opt("eval: a function that reads the page"),
			width: int("resize: width in pixels"),
			height: int("resize: height in pixels"),
			full: { type: "boolean", description: "screenshot: the whole page, not only what shows" },
		};
		const actions = "open, goto, snapshot, click, fill, type, press, hover, select, check, uncheck, screenshot, eval, resize, reload, back, console or close";
		registerTool({
			name: "browser",
			label: "Browser",
			description:
				'A browser on your test hub\'s page (Playwright, no window, a fresh profile). It opens only the test hub and addresses on this computer the owner allowed. Actions: open (url optional: the test hub), goto (url), snapshot (the page as text with element refs such as e15), click, hover, check, uncheck (target: a ref or a selector), fill and select (target, text), type (text), press (key, e.g. Enter, Escape), screenshot (name; target for one element; full for the whole page), eval (code: a function that reads the page, e.g. () => document.title), resize (width, height), reload, back, console, close, steps (a list of these calls, at most 30, run in order in one call). A screenshot waits until the page has drawn, is saved in your task\'s folder and, asked for alone, comes back as a picture: look at it. For a set of screenshots use steps: it answers a line per step with each screenshot\'s path and no pictures, so open those you want with read; the first failing step ends it. Example, two sizes and two states: {"action":"steps","steps":[{"action":"resize","width":1440,"height":900},{"action":"screenshot","name":"list-1440"},{"action":"resize","width":400,"height":900},{"action":"screenshot","name":"list-400"},{"action":"click","target":"e15"},{"action":"screenshot","name":"open-400"},{"action":"resize","width":1440,"height":900},{"action":"screenshot","name":"open-1440"}]}',
			promptSnippet: "Click through the test hub's page and take screenshots",
			// Calls sent in one block run in the order sent, not side by side.
			executionMode: "sequential",
			parameters: {
				type: "object",
				properties: {
					action: str(actions + ", or steps"),
					...one,
					steps: {
						type: "array",
						description: "steps: the calls to run in order, at most 30",
						items: { type: "object", properties: { action: str(actions), ...one }, required: ["action"] },
					},
				},
				required: ["action"],
			},
			async execute(_id: string, p: any) {
				const answer = await call("browser", p);
				return p?.action === "screenshot" ? shot(answer) : text(answer);
			},
		});
	}
	if (EXTRAS.has("git")) {
		registerTool({
			name: "git_view",
			label: "Git, read only",
			description:
				"Read git in your folder without changing anything. log: your branch's commits since the base it started from; diff: the branch's changes against that base; stat: the same as a list of files; status: files changed and not committed; show: one commit (commit). path limits log, diff, stat and show to one file or folder.",
			promptSnippet: "See the branch's commits and diff, read only",
			parameters: {
				type: "object",
				properties: { action: str("log, diff, stat, status or show"), path: opt("a file or folder, relative to your folder (optional)"), commit: opt("show: the commit, e.g. a1b2c3d") },
				required: ["action"],
			},
			async execute(_id: string, p: any) {
				return text(await call("git_view", p));
			},
		});
	}
	if (EXTRAS.has("checks")) {
		// It runs here, in this Pi's own folder, as the tests may take minutes.
		// pi.exec signals only go, which leaves the test program behind and loses
		// what it says when stopped. So go gets a process group of its own. The
		// group first gets SIGUSR1, which ends a test program that waits or runs
		// (waited.go in pitest) and which go ignores, so go shows what each said.
		// What still runs after 3 seconds is interrupted, then killed.
		const running = new Set<() => void>();
		pi.on("session_shutdown", async () => running.forEach((stop) => stop()));
		const go = (args: string[], signal: any, ms: number) =>
			new Promise<{ code: number | null; said: string; stopped: boolean }>((done) => {
				const child = spawn("go", args, { cwd: process.cwd(), detached: true, stdio: ["ignore", "pipe", "pipe"] });
				let said = "";
				let stopped = false;
				let again: any;
				let interrupt: any;
				let hard: any;
				const kill = (sig: string) => {
					try {
						process.kill(-child.pid!, sig);
					} catch {} // it has ended
				};
				const stop = () => {
					if (stopped) return;
					stopped = true;
					kill("SIGUSR1");
					// go may start the next package's test program meanwhile.
					again = setInterval(() => kill("SIGUSR1"), 200);
					interrupt = setTimeout(() => {
						clearInterval(again);
						kill("SIGINT");
					}, 3000);
					hard = setTimeout(() => kill("SIGKILL"), 8000);
				};
				const limit = setTimeout(stop, ms);
				const end = (code: number | null) => {
					clearTimeout(limit);
					clearInterval(again);
					clearTimeout(interrupt);
					clearTimeout(hard);
					if (stopped) kill("SIGKILL"); // what a test program left behind
					signal?.removeEventListener("abort", stop);
					running.delete(stop);
					done({ code, said, stopped });
				};
				for (const out of [child.stdout, child.stderr]) out.setEncoding("utf8").on("data", (d: string) => (said = (said + d).slice(-20000)));
				child.on("error", (e: Error) => {
					said += e.message;
					end(1);
				});
				child.on("close", end);
				// A process that left the group may still hold go's output open.
				child.on("exit", () => setTimeout(() => (child.stdout.destroy(), child.stderr.destroy()), 2000).unref());
				running.add(stop);
				if (signal?.aborted) stop();
				else signal?.addEventListener("abort", stop, { once: true });
			});
		registerTool({
			name: "run_checks",
			label: "Run the checks",
			description:
				"Run the project's checks in your folder and get the end of their output: vet (go vet ./...), test (go test, all packages or one), or all (vet, then test). It runs only these fixed commands and changes no files. The whole test run takes a few minutes; give package (e.g. ./internal/web/...) and run (a test name pattern) to run fewer.",
			promptSnippet: "Run go vet and go test in your folder",
			parameters: {
				type: "object",
				properties: { which: str("all, vet or test"), package: opt("test: a package, e.g. ./internal/web/... (default ./...)"), run: opt("test: only tests whose name matches, e.g. TestThePage") },
				required: ["which"],
			},
			async execute(_id: string, p: any, signal: any) {
				const which = String(p.which ?? "all");
				const pkg = String(p.package ?? "") || "./...";
				const run = String(p.run ?? "");
				if (!/^\.\/[A-Za-z0-9_\/.-]*$/.test(pkg) || pkg.split("/").includes("..")) throw new Error("Give the package as a path inside your folder, e.g. ./internal/web/...");
				if (run.startsWith("-") || run.length > 200) throw new Error("Give run as a test name pattern, e.g. TestThePage.");
				const steps: string[][] = [];
				if (which === "vet" || which === "all") steps.push(["vet", "./..."]);
				if (which === "test" || which === "all") steps.push(run ? ["test", pkg, "-run", run] : ["test", pkg]);
				if (!steps.length) throw new Error("which is all, vet or test.");
				const out: string[] = [];
				// With the long -timeout rig-roll gives a member (testtime.go), a run
				// may wait an hour for a test place.
				const minutes = process.env.GOFLAGS?.includes("-timeout=1h0m0s") ? 70 : 15;
				for (const args of steps) {
					const r = await go(args, signal, minutes * 60 * 1000);
					const said = r.said.trim();
					const cut = said.length > 12000 ? "…" + said.slice(-12000) : said;
					const how = r.stopped ? (signal?.aborted ? "was stopped" : "was stopped (too long)") : r.code === 0 ? "passed" : "failed";
					out.push(`go ${args.join(" ")} ${how}.${cut ? "\n" + cut : ""}`);
					if (signal?.aborted) break;
				}
				return text(out.join("\n\n"));
			},
		});
	}
	if (EXTRAS.has("design")) {
		registerTool({
			name: "design",
			label: "Design mocks (impeccable)",
			description:
				"Mocks with the owner's impeccable skill, in the team's mocks folder only (.rig-roll/mocks). write: write a page file there (path, text; .html, .css, .js, .svg, .json or .md). start: show a page (path, default index.html): starts impeccable's live mode and opens the page in a new tab of the owner's browser at an address on this computer (in Docker no tab can open). open: open that page again. run: run impeccable with args [verb, arguments...], e.g. [\"live-poll\"] to wait up to four minutes for the owner's pick, or [\"live-poll\", \"--reply\", \"ID\", \"done\", \"--file\", \"index.html\"]. status, stop: see or stop the mock.",
			promptSnippet: "Make mock pages with impeccable and let the owner pick a variant",
			parameters: {
				type: "object",
				properties: {
					action: str("write, start, open, run, status or stop"),
					path: opt("write, start, open: a file in the mocks folder, e.g. index.html"),
					text: opt("write: the file's whole text"),
					args: list("run: impeccable's verb and arguments, one per item"),
				},
				required: ["action"],
			},
			async execute(_id: string, p: any) {
				return text(await call("design", p));
			},
		});
	}

	// Tell rig-roll how much of the owner's limits is used, from the
	// rate-limit headers of each response (the model fallback, and the top
	// bar's plan limits). Only those headers are sent, and the turn never
	// waits.
	const LIMIT_HEADERS: Record<string, RegExp> = {
		anthropic: /^anthropic-ratelimit-unified-/,
		"openai-codex": /^x-codex(-[a-z0-9_-]+)?-((primary|secondary)-(used-percent|window-minutes|reset-at)|limit-name)$/,
	};
	const limitSeen = (provider: string, model: string, headers: Record<string, string>) => {
		if (!Object.keys(headers).length) return;
		call("limit_seen", { provider, model, headers }).catch(() => {});
	};
	pi.on("after_provider_response", (event: any, ctx: any) => {
		const model = ctx?.model;
		const want = LIMIT_HEADERS[model?.provider];
		if (!want) return;
		const headers: Record<string, string> = {};
		for (const [k, v] of Object.entries(event?.headers ?? {})) {
			if (want.test(k.toLowerCase())) headers[k] = String(v);
		}
		limitSeen(model.provider, model.id, headers);
	});
	// ChatGPT over a WebSocket sends no headers: its limits come as an event,
	// passed on in the headers' names. Pi waits for this handler, so it
	// returns nothing at once.
	pi.on("provider_stream_event", (event: any) => {
		const data = event?.data;
		if (event?.provider !== "openai-codex" || data?.type !== "codex.rate_limits") return;
		const named = String(data.metered_limit_name ?? data.limit_name ?? "").toLowerCase().replace(/[^a-z0-9]+/g, "-");
		const base = named && named !== "codex" ? `x-codex-${named}` : "x-codex";
		const headers: Record<string, string> = {};
		if (base !== "x-codex" && data.limit_name) headers[`${base}-limit-name`] = String(data.limit_name);
		for (const which of ["primary", "secondary"]) {
			const w = data.rate_limits?.[which];
			if (typeof w?.used_percent !== "number") continue;
			headers[`${base}-${which}-used-percent`] = String(w.used_percent);
			headers[`${base}-${which}-window-minutes`] = String(Number(w.window_minutes) || 0);
			const reset = Number(w.reset_at) || (w.reset_after_seconds > 0 ? Math.round(Date.now() / 1000 + Number(w.reset_after_seconds)) : 0);
			headers[`${base}-${which}-reset-at`] = String(reset);
		}
		limitSeen(event.provider, String(event.model ?? ""), headers);
	});

	// With extensions of the owner's own (ownext.go), none of them may put
	// the member on another session: rig-roll keeps it by its id.
	if (process.env.RIGROLL_OWN_EXTENSIONS === "1") {
		for (const event of ["session_before_switch", "session_before_fork", "session_before_tree"]) {
			pi.on(event, async (_event: any, ctx: any) => {
				ctx?.ui?.notify?.("rig-roll kept this member's session: an extension tried to replace or branch it.", "warning");
				return { cancel: true };
			});
		}
	}

	const ends = ender();
	pi.registerCommand?.("rigroll-end", {
		description: "rig-roll: end running commands (used by rig-roll itself)",
		handler: async (args: string) => ends.end(args.split(/\s+/).filter(Boolean)),
	});

	// Tell rig-roll every tool this Pi has, so its Tools page lists them truthfully.
	pi.on("session_start", async (_event: any, ctx: any) => {
		const before: string[] = pi.getActiveTools?.() ?? [];
		let waiting = new Set<string>(); // the tools that load when needed
		try {
			await endableShells(pi, ctx, ends);
		} catch (err: any) {
			// The commands run as Pi's own; a message then waits for them.
			console.error(`rig-roll: a running command cannot be ended: ${err?.message ?? err}`);
		}
		try {
			if (LEAD) waiting = loadLater(pi, ctx, later, before);
		} catch (err: any) {
			console.error(`rig-roll: every tool stays loaded: ${err?.message ?? err}`);
		}
		try {
			const active = new Set<string>(pi.getActiveTools?.() ?? []);
			const all = (pi.getAllTools?.() ?? []).map((t: any) => ({
				active: active.has(String(t.name ?? "")),
				later: waiting.has(String(t.name ?? "")),
				name: String(t.name ?? ""),
				description: String(t.description ?? ""),
				parameters: t.parameters ? JSON.stringify(t.parameters) : "",
				// "rigroll" is the page's Team group, not an extension's.
				// bash and powershell are Pi's, only run so that they can be ended.
				source: String(t.sourceInfo?.path ?? "").endsWith("rigroll-tools.ts")
					? ["bash", "powershell"].includes(t.name)
						? "builtin"
						: "rigroll"
					: String(t.sourceInfo?.source ?? ""),
			}));
			await call("tools", { tools: all });
		} catch {
			// The page falls back to the tools Pi has built in.
		}
	});
}
