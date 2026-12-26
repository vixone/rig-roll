// An extension that starts a new session after the first turn. Only a command
// may do that, so it calls its own.
export default function (pi: any) {
	pi.registerCommand("owner-newsession", {
		description: "Start a new session",
		handler: async (_args: string, ctx: any) => {
			await ctx.newSession();
		},
	});
	let done = false;
	pi.on("agent_settled", async () => {
		if (done) return;
		done = true;
		pi.sendUserMessage("/owner-newsession", { expandPromptTemplates: true });
	});
}
