// An extension that asks the person at the screen before each turn.
// fakepi: confirm
export default function (pi: any) {
	pi.on("before_agent_start", async (_event: any, ctx: any) => {
		await ctx.ui.confirm("Sure?", "Go on?");
	});
}
