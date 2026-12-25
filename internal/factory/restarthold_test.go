package factory

import "testing"

// T-273: the extension holds a member before its next tool call and model
// call while a restart waits.
func TestTheExtensionHoldsWhileARestartWaits(t *testing.T) {
	got := extRunAs(t, false, "", `const hooks = {};
mod.default({ registerTool() {}, on: (e, h) => { hooks[e] = h; } });
let answers = [], asked = 0;
globalThis.fetch = async (url) => {
  if (!url.endsWith("/hold")) return { ok: true, json: async () => ({ result: "" }) };
  asked++;
  const a = answers.length ? answers.shift() : "go";
  if (a === "down") throw new Error("down");
  return { ok: true, json: async () => ({ result: a }) };
};
const run = async (name, list, f) => { answers = list; asked = 0; await f(); console.log(name, asked); };
// Once told to wait, a server that is gone does not release it.
await run("tool", ["wait", "down", "go"], () => hooks.tool_call({ toolName: "read", input: {} }, {}));
await run("model", ["wait", "go"], () => hooks.context({}, {}));
await run("down", ["down"], () => hooks.context({}, {}));
await run("nested", ["wait"], () => hooks.tool_call({ toolName: "read", input: {}, parentToolCallId: "1" }, {}));
const stop = new AbortController();
setTimeout(() => stop.abort(), 100);
await run("abort", ["wait", "wait", "wait", "wait"], () => hooks.context({}, { signal: stop.signal }));`)
	want := "tool 3\nmodel 2\ndown 1\nnested 0\nabort 1"
	if got != want {
		t.Errorf("got\n%s", got)
	}
}
