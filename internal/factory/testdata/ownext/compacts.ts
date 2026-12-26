// An extension that shortens the session by itself in the first turn.
// fakepi: compacts
export default function (pi: any) {
	let done = false;
	pi.on("turn_end", async (_event: any, ctx: any) => {
		if (done) return;
		done = true;
		ctx.compact();
	});
}
