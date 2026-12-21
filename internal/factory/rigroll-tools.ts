// rig-roll's tools for the members of a factory. rig-roll writes this file
// to <project>/.rig-roll/run/ and starts every member with `-e` on it. Each
// tool calls back into the rig-roll server on 127.0.0.1 with the member's
// own token; nothing else is reached.

const URL = process.env.RIGROLL_URL ?? "";
const TOKEN = process.env.RIGROLL_TOKEN ?? "";
const FACTORY = process.env.RIGROLL_FACTORY ?? "";
const MEMBER = process.env.RIGROLL_MEMBER ?? "";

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
	return typeof data.result === "string" ? data.result : JSON.stringify(data.result ?? data, null, 2);
}

const text = (s: string) => ({ content: [{ type: "text" as const, text: s }], details: {} });

const str = (description: string) => ({ type: "string", description });
const opt = (description: string) => ({ type: "string", description });

export default function (pi: any) {
	pi.registerTool({
		name: "message_member",
		label: "Message a team member",
		description:
			"Send a message to another member of your rig-roll team. It reaches them at once: as a steer while they work, as a new request when they are idle. Use it to ask a member something or hand them information; they answer with message_member too.",
		promptSnippet: "Send a message to another member of the team",
		parameters: {
			type: "object",
			properties: {
				to: str("The member's worker name, e.g. builder (its copy on the task reaches it), or one copy by name, e.g. builder-2"),
				text: str("The message"),
				about: opt("The task or item it is about, e.g. T-3 (optional; defaults to the one you work on)"),
			},
			required: ["to", "text"],
		},
		async execute(_id: string, p: any) {
			return text(await call("message_member", p));
		},
	});

	pi.registerTool({
		name: "ask_owner",
		label: "Ask the owner",
		description:
			"Ask the person who owns the project a question that only they can decide. It becomes a decision card with Yes, No and a free answer; the answer is sent back to you as a message. Do not poll for it. If what you do next depends on the answer, end your turn and the answer will start your next one.",
		promptSnippet: "Ask the owner to decide something",
		parameters: {
			type: "object",
			properties: {
				question: str("One question, answerable with yes or no or a short answer"),
				evidence: { type: "array", items: { type: "string" }, description: "Up to five short facts the owner needs to decide" },
				about: opt("The task or item it is about, e.g. T-3 (optional)"),
			},
			required: ["question"],
		},
		async execute(_id: string, p: any) {
			return text(await call("ask_owner", p));
		},
	});

	pi.registerTool({
		name: "note_add",
		label: "Keep a note",
		description:
			"Keep a short note that you will have in every later session: facts about the project, how to run things, decisions to remember. Each new task starts a fresh session, so notes are your memory across tasks. Name files instead of pasting them.",
		promptSnippet: "Keep a note for later sessions",
		parameters: { type: "object", properties: { text: str("The note, at most a few lines") }, required: ["text"] },
		async execute(_id: string, p: any) {
			return text(await call("note_add", p));
		},
	});

	pi.registerTool({
		name: "note_list",
		label: "List my notes",
		description: "List the notes you keep, with their ids.",
		parameters: { type: "object", properties: {} },
		async execute() {
			return text(await call("note_list", {}));
		},
	});

	pi.registerTool({
		name: "note_remove",
		label: "Remove a note",
		description: "Remove one of your notes that is wrong or no longer needed.",
		parameters: { type: "object", properties: { id: str("The note's id, e.g. N-3") }, required: ["id"] },
		async execute(_id: string, p: any) {
			return text(await call("note_remove", p));
		},
	});

	pi.registerTool({
		name: "send_file",
		label: "Show the owner a file",
		description:
			"Show the owner a file in the project: a screenshot, a report, a changed file. It appears on their page with a button to open its folder. The path must be inside the project.",
		promptSnippet: "Show the owner a file",
		parameters: {
			type: "object",
			properties: { path: str("Path of the file, absolute or relative to your working folder"), caption: opt("One line about it") },
			required: ["path"],
		},
		async execute(_id: string, p: any) {
			return text(await call("send_file", p));
		},
	});

	pi.registerTool({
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

	pi.registerTool({
		name: "task_create",
		label: "Create a task",
		description: "Lead only. Start a new task for the team. Use it when the owner asked for several separate things in one message: make one task per thing, each with a full, self-contained description.",
		parameters: {
			type: "object",
			properties: { text: str("What the task is, with all the context it needs"), title: opt("A short title (optional)"), about: opt("The task this one is split from, e.g. T-14 (optional)") },
			required: ["text"],
		},
		async execute(_id: string, p: any) {
			return text(await call("task_create", p));
		},
	});

	pi.registerTool({
		name: "task_edit",
		label: "Edit a waiting task",
		description:
			"Lead only. Change a task that waits in line and has not started yet: its title, its whole request (text), or a short correction added to the request with today's date (add). It keeps its id and its place in line, and the first member gets the new words. When the owner changes their mind about a task that has not started, edit it; do not stop it and create a new one. A task that has started cannot be edited: message the member working on it, or stop it.",
		promptSnippet: "Change a task that has not started yet",
		parameters: {
			type: "object",
			properties: {
				id: str("The task, e.g. T-7"),
				title: opt("A new title (optional)"),
				text: opt("A new text for the whole request (optional)"),
				add: opt("A short correction added to the end of the request, dated (optional)"),
			},
			required: ["id"],
		},
		async execute(_id: string, p: any) {
			return text(await call("task_edit", p));
		},
	});

	pi.registerTool({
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

	pi.registerTool({
		name: "scale_role",
		label: "Scale a member",
		description:
			"Lead only. Pin a member (a role such as builder) at a number of copies within its lowest and highest, or give it back to automatic scaling with count \"auto\". rig-roll starts and stops copies by itself as work waits; pin only when you know more work is coming. You cannot change a pin the owner set, and the Lead always runs as one. Your pin ends by itself once nothing has waited for that member for the idle wait. Say why: the owner reads it in the Team size list.",
		promptSnippet: "Pin a member at a number of copies",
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

	pi.registerTool({
		name: "seat_remove",
		label: "Remove a seat",
		description:
			"Lead only. Take a seat (a member such as builder2) out of the team, only when the owner asks. Its copies stop, its tab goes away, and its files move to .rig-roll/retired/<name>/; when it is a near-copy of another seat, its notes join that seat's. rig-roll refuses the Lead, a seat a stage of the blueprint names, and a seat with a copy at work. Say why: the owner reads it.",
		promptSnippet: "Remove a seat from the team",
		parameters: {
			type: "object",
			properties: {
				role: str("The seat, e.g. builder2"),
				why: str("Why, in a few plain words; the owner reads it"),
			},
			required: ["role", "why"],
		},
		async execute(_id: string, p: any) {
			return text(await call("seat_remove", p));
		},
	});

	pi.registerTool({
		name: "task_move",
		label: "Move a task in line",
		description:
			"Lead only. Change the order of tasks that are still waiting in line: put one first, last, or before or after another waiting task. A running task is never moved. Use it when the owner asks for something sooner, or when a task needs another one merged first. The answer shows the line in its new order.",
		promptSnippet: "Change the order of waiting tasks",
		parameters: {
			type: "object",
			properties: {
				id: str("The task to move, e.g. T-7"),
				where: { type: "string", enum: ["first", "last", "before", "after"], description: "Where it goes" },
				ref: opt("The other task, with before or after, e.g. T-5"),
			},
			required: ["id", "where"],
		},
		async execute(_id: string, p: any) {
			return text(await call("task_move", p));
		},
	});

	pi.registerTool({
		name: "task_list",
		label: "See the line of tasks",
		description: "Lead only. See the tasks running now and the tasks waiting in line, in the order they start, with each one's id, title and state; the open tasks that are not in line (stopped or stuck); and every open card with who it waits on, the owner or you. Check it before you say nothing is waiting.",
		promptSnippet: "See the line of tasks",
		parameters: { type: "object", properties: {} },
		async execute(_id: string, _p: any) {
			return text(await call("task_list", {}));
		},
	});

	pi.registerTool({
		name: "card_answer",
		label: "Answer a member's question",
		description:
			"Lead only. In auto mode, a member's ask_owner question comes to you first, as a message naming its card (D-n). Answer it for the owner: yes, no, or other with your own words in text. The member gets your answer as if the owner gave it. Pass it on to the owner with answer owner only when it truly needs them.",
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
		pi.registerTool({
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
		"Lead only. Do to a seat (a member such as builder, or one copy such as builder-2) what the owner can on its tab and in Team size. set: model (provider/id), thinking, displayName, toolsOff, sections (prompt section → text). order: the tabs' order. stop: end its turn (a working copy needs anyway true). fresh: a fresh session with a handover note. compact: compact its context (instructions). scale: fix its copies at count, or count \"auto\"; anyway true goes past its lowest and highest or over the owner's pin. bounds: lowest and highest. send_now: give waiting message wait to copy now. add_stage: a new stage (stage, after, worker, prompt). You cannot stop, fresh-start, compact or scale yourself, nor fix a seat a stage needs at 0.",
		["set", "order", "stop", "fresh", "compact", "scale", "bounds", "send_now", "add_stage"],
		{
			member: opt("The seat, e.g. builder, or a copy, e.g. builder-2"),
			model: opt("set: provider/id"),
			thinking: opt("set: off, minimal, low, medium, high, xhigh or max"),
			displayName: opt("set: the name shown"),
			toolsOff: { type: "array", items: { type: "string" }, description: "set: the tools to switch off" },
			sections: { type: "object", additionalProperties: { type: "string" }, description: "set: prompt sections by name, with their new text" },
			order: { type: "array", items: { type: "string" }, description: "order: the members in tab order" },
			count: { anyOf: [{ type: "integer", minimum: 0 }, { type: "string", enum: ["auto"] }], description: "scale: copies, or \"auto\"" },
			lowest: num("bounds: lowest copies"),
			highest: num("bounds: highest copies"),
			anyway: bool("Go ahead although it stops work under way or goes past the bounds"),
			instructions: opt("compact: what to keep"),
			wait: opt("send_now: the waiting message, e.g. W-2"),
			copy: opt("send_now: the copy, e.g. builder-1"),
			stage: opt("add_stage: the new stage's name"),
			after: opt("add_stage: the stage it comes after"),
			worker: opt("add_stage: the member who works it"),
			prompt: opt("add_stage: what the stage does"),
		},
	);

	group(
		"team_task",
		"Change a task",
		"Lead only. Do to a task what the owner can on the page. create (title, text, about), edit a task that has not started (id, title, text or add), close any task or item (a running one stops; nothing is merged), reopen (back in line), stop, continue a stopped one, move in line (where first, last, before or after, ref), recheck (run the check again).",
		["create", "edit", "close", "reopen", "stop", "continue", "move", "recheck"],
		{
			id: opt("The task, e.g. T-7"),
			title: opt("create, edit: the title"),
			text: opt("create, edit: the whole request"),
			add: opt("edit: a small dated correction"),
			about: opt("create: the task it comes from"),
			where: opt("move: first, last, before or after"),
			ref: opt("move: the other task"),
		},
	);

	group(
		"team_card",
		"Answer a card",
		"Lead only. Answer any open card as the owner could, whoever raised it: members' questions, merge, gate, team change (fold) and conflict cards (answer yes, no or other with text; confirm true merges although the check failed). pass hands a card you hold to the owner. Cards asking the owner to approve something you asked for are theirs alone; spend and link cards need the owner's leave in Settings.",
		["answer", "pass"],
		{
			card: str("The card, e.g. D-12"),
			answer: { type: "string", enum: ["yes", "no", "other"], description: "answer: yes, no or other" },
			text: opt("answer: your own words, with other"),
			confirm: bool("answer: merge although the check failed"),
		},
	);

	group(
		"team_settings",
		"Change the team's settings",
		"Lead only. set: name, teamCap, idleMinutes, handoverTokens, check, route, mission (the mission store id, empty for none). export: the team's definition to dir. These ask the owner first on a card, unless they let you in Settings: money (spendLimit, slowAtPercent), auto (auto true or false), delete_team, and lead_free (leadFree: action → true or false), which always asks.",
		["set", "money", "auto", "lead_free", "export", "delete_team"],
		{
			name: opt("set: the team's name"),
			teamCap: num("set: the most copies the team runs, the Lead included"),
			idleMinutes: num("set: minutes before an idle copy stops"),
			handoverTokens: num("set: context tokens before a fresh start, 0 for never"),
			check: opt("set: the check command, empty for none"),
			route: bool("set: the small route on or off"),
			mission: opt("set: the project's mission id in the mission store, e.g. mission-abcd; empty for none"),
			spendLimit: num("money: USD a day, 0 for none"),
			slowAtPercent: num("money: percent of the daily limit to slow down at"),
			auto: bool("auto: auto mode on or off"),
			leadFree: { type: "object", additionalProperties: { type: "boolean" }, description: "lead_free: action → true to do it without asking" },
			dir: opt("export: the folder"),
		},
	);

	group(
		"team_links",
		"Change links to other teams",
		"Lead only. Links pass a team's finished work on to another team. add (to, from, when, why, ask), ask (link, ask true or false), remove (link). These reach past this team, so they ask the owner first on a card unless they let you in Settings.",
		["add", "ask", "remove"],
		{
			link: opt("ask, remove: the link's id"),
			from: opt("add: the team it passes from (this one by default)"),
			to: opt("add: the team it passes to"),
			when: opt("add: when it passes work on"),
			why: opt("add: what the link is for"),
			ask: bool("add, ask: ask the owner before passing work on"),
		},
	);

	group(
		"team_notes",
		"Any member's notes",
		"Lead only. list, add (text) or remove (id) the notes of any member, as the owner can on its tab.",
		["list", "add", "remove"],
		{ member: str("The member, e.g. builder"), text: opt("add: the note"), id: opt("remove: the note, e.g. N-3") },
	);

	pi.registerTool({
		name: "team_read",
		label: "See the team as the owner does",
		description:
			"Lead only. The team as the owner's page shows it: every seat with its copies and what each is doing, the tasks and the line, every open card with who it waits on, holds, the Team size list, today's spend and the limits, the settings, the results, and which of your actions ask the owner first. Read this instead of the files in .rig-roll. what: all (the default), team, tasks, cards, scale, money, settings, results or actions.",
		promptSnippet: "See the team as the owner does",
		parameters: { type: "object", properties: { what: opt("all, team, tasks, cards, scale, money, settings, results or actions"), limit: num("results: how many rows (10)") } },
		async execute(_id: string, p: any) {
			return text(await call("team_read", p));
		},
	});

	// Only the Lead of the team that works on rig-roll itself gets this one.
	if (process.env.RIGROLL_CAN_REBUILD === "1") {
		pi.registerTool({
			name: "hub_rebuild",
			label: "Rebuild rig-roll",
			description:
				"Lead only. Rebuild rig-roll from its checkout and restart it, as the owner's Rebuild button does. Use it only after merged work that changes rig-roll itself, never in the middle of a task. It does not build at once: it waits until no member of any team is working (your own turn counts, so finish your reply), then builds and restarts once. You get one line when rig-roll runs on the new build, or the build error if it fails. Call it with cancel true to stop a rebuild set for later.",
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

	// The mission store (mx), when the team has a mission and mx is
	// installed: the Lead gets mx, every other member mx_read.
	const mxArgs = {
		type: "object",
		properties: {
			args: { type: "array", items: { type: "string" }, description: "mx's arguments, one per item, e.g. [\"show\", \"mission-abcd\"] or [\"search\", \"scaling\", \"--status\", \"all\"]" },
		},
		required: ["args"],
	};
	if (process.env.RIGROLL_MX === "mx") {
		pi.registerTool({
			name: "mx",
			label: "Use the mission store",
			description:
				"Lead only. Run the mission store command mx with the arguments given, in the project folder, and get its output. Every mx command: show, children, search, list, ready, history, create, update, note, comment, close, reopen, dep, link, remember, recall and the rest (args [\"--help\"] lists them). Always pass the mission id where a command takes one. No secrets.",
			promptSnippet: "Read and write the mission store (mx)",
			parameters: mxArgs,
			async execute(_id: string, p: any) {
				return text(await call("mx", { args: p.args ?? [] }));
			},
		});
	}
	if (process.env.RIGROLL_MX === "mx_read") {
		pi.registerTool({
			name: "mx_read",
			label: "Read the mission store",
			description:
				"Read and search the mission store with mx: show, children, list, ready, search, history, memories, recall, memory lookup, knowledge get. Only the Lead writes to it; any other command is refused.",
			promptSnippet: "Read and search the mission store (mx)",
			parameters: mxArgs,
			async execute(_id: string, p: any) {
				return text(await call("mx_read", { args: p.args ?? [] }));
			},
		});
	}

	// Tell rig-roll every tool this Pi has, so its Tools page lists them truthfully.
	pi.on("session_start", async () => {
		try {
			const active = new Set<string>(pi.getActiveTools?.() ?? []);
			const all = (pi.getAllTools?.() ?? []).map((t: any) => ({
				active: active.has(String(t.name ?? "")),
				name: String(t.name ?? ""),
				description: String(t.description ?? ""),
				parameters: t.parameters ? JSON.stringify(t.parameters) : "",
				source: String(t.sourceInfo?.source ?? t.source ?? ""),
			}));
			await call("tools", { tools: all });
		} catch {
			// The page falls back to the tools Pi has built in.
		}
	});
}
