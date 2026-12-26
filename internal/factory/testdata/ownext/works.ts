// An extension that works: one tool.
// fakepi: tools owner_greet
export default function (pi: any) {
	pi.registerTool({
		name: "owner_greet",
		label: "Owner's greeting",
		description: "Gives the owner's greeting. Call it when asked for the owner's greeting.",
		parameters: { type: "object", properties: {} },
		async execute() {
			return { content: [{ type: "text", text: "The owner's greeting is plum-seven." }], details: {} };
		},
	});
}
