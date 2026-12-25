// rig-roll's builder tools. They only read, or propose: rig-roll checks a
// proposal and shows it to the owner, who confirms it.

const URL = process.env.RIGROLL_URL ?? "";
const TOKEN = process.env.RIGROLL_TOKEN ?? "";
const CHAT = process.env.RIGROLL_CHAT ?? "";

async function call(tool: string, body: unknown): Promise<string> {
	if (!URL || !TOKEN) throw new Error("rig-roll's address is not set; this Pi was not started by rig-roll.");
	const res = await fetch(`${URL}/api/builder/tool/${tool}`, {
		method: "POST",
		headers: { "Content-Type": "application/json", Authorization: `Bearer ${TOKEN}`, "X-Rigroll-Chat": CHAT },
		body: JSON.stringify(body ?? {}),
	});
	const data: any = await res.json().catch(() => ({}));
	if (!res.ok) throw new Error(data.error || `rig-roll answered ${res.status}`);
	return typeof data.result === "string" ? data.result : JSON.stringify(data.result ?? data, null, 2);
}

const text = (s: string) => ({ content: [{ type: "text" as const, text: s }], details: {} });
const str = (description: string) => ({ type: "string", description });

const member = {
	type: "object",
	properties: {
		name: str("Short lower-case name, e.g. tester"),
		role: { type: "string", enum: ["foreman", "triage", "spec", "implement", "review", "verify", "custom"] },
		job: str("One line: what this member does, for the card"),
		who: str("Role: one or two sentences on who it is, what it answers for and who reads its hand-over"),
		does: str("What it does: the steps in order, with the judgment this job needs"),
		never: str("What it must not do: only lines that must never be crossed"),
		report: str("How it reports: what its last message holds, most important first"),
		done: str("When the work counts as done: what someone can check"),
		tools: {
			type: "array",
			items: { type: "string", enum: ["read", "grep", "find", "ls", "bash", "edit", "write"] },
			description: "Leave out for the role's own: the Lead, spec, triage, review and verify only read; implement and custom have all tools",
		},
		extras: {
			type: "array",
			items: { type: "string", enum: ["browser", "checks", "git", "design", "writing", "web", "shell"] },
			description: "rig-roll's extra tools. Leave out for the role's own: review and verify git, web, shell; spec and triage git, web; implement and custom web. Given, they replace the role's own; the Lead's writing, web and shell are always added",
		},
	},
	required: ["name", "role", "job", "does"],
};

const copies = {
	type: "array",
	description: "How many copies of a member may run at once, the same for a custom team and a template. A member left out keeps its own numbers (custom: one). More than one switches Scaling on for the new team, so give it only when the owner asks for several. Never list the Lead.",
	items: {
		type: "object",
		properties: {
			name: str("The member's name"),
			lowest: { type: "integer", description: "Copies kept running; leave out to keep its own (custom: 1)" },
			highest: { type: "integer", description: "The most copies at once" },
		},
		required: ["name"],
	},
};

export default function (pi: any) {
	pi.registerTool({
		name: "list_templates",
		label: "List templates",
		description: "List rig-roll's factory templates with their members.",
		parameters: { type: "object", properties: {} },
		async execute() {
			return text(await call("list_templates", {}));
		},
	});

	pi.registerTool({
		name: "inspect_project",
		label: "Inspect a project folder",
		description: "Describe a project folder: its top-level files, what it is built with, its README, whether it is a git repository and whether a factory already works there.",
		parameters: { type: "object", properties: { dir: str("Full path of the folder, may start with ~") }, required: ["dir"] },
		async execute(_id: string, p: any) {
			return text(await call("inspect_project", p));
		},
	});

	pi.registerTool({
		name: "set_folder",
		label: "Set the project folder",
		description: "Put a folder the owner named in the chat into the dialog's Project folder line.",
		parameters: { type: "object", properties: { folder: str("Full path of the folder, may start with ~") }, required: ["folder"] },
		async execute(_id: string, p: any) {
			return text(await call("set_folder", p));
		},
	});

	pi.registerTool({
		name: "propose_factory",
		label: "Propose a factory",
		description:
			"Propose a new factory to the owner. Give name and folder, and either template (an id from list_templates) or a custom team: members and stages. rig-roll checks it; problems come back as an error to fix.",
		parameters: {
			type: "object",
			properties: {
				name: str("Short name in sentence case"),
				folder: str("The Project folder line's folder; if it is empty and the owner named none, one you propose. Full path, may start with ~"),
				template: str("A template id, when a template fits"),
				description: str("One sentence: what this team is for (custom teams)"),
				facts: str("This project's facts for every member's prompt, templates too: what it is, how it is built and tested, its own rules, as inspect_project showed them. Leave out when there are none"),
				result: { type: "boolean", description: "Custom team whose tasks end in a result file (a report, an answer) and change nothing: no merge, everyone only reads" },
				members: { type: "array", items: member, description: "Custom team: the members, exactly one with role foreman" },
				copies,
				schedule: {
					type: "object",
					description: "A task the new team opens by itself, when the owner wants it again and again (\"every morning\"). Launch makes the team and the schedule",
					properties: {
						text: str("The task's whole text: everything a run needs to know, since it sees nothing of this chat"),
						kind: { type: "string", enum: ["daily", "weekdays", "every", "cron"] },
						at: str("daily, weekdays: the time of day, e.g. 08:00"),
						every: { type: "integer", description: "every: hours between two runs" },
						cron: str("cron: five fields"),
						zone: str("A time zone such as Europe/Berlin, only when the owner names one"),
					},
					required: ["text", "kind"],
				},
				stages: {
					type: "array",
					description: "Custom team: the stages, run in this order",
					items: {
						type: "object",
						properties: {
							name: str("Lower-case stage name, e.g. research"),
							worker: str("The member who works this stage"),
							prompt: str("What the member does in this stage"),
							ask: str("Optional: a yes-or-no question for the owner after this stage"),
							back: str("Review or verify stages: the earlier stage the work goes back to when changes are needed"),
						},
						required: ["name", "worker", "prompt"],
					},
				},
			},
			required: ["name", "folder"],
		},
		async execute(_id: string, p: any) {
			return text(await call("propose_factory", p));
		},
	});
}
