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
