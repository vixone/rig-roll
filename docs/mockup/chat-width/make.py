#!/usr/bin/env python3
"""Makes the three chat-width mocks (T-62) as self-contained HTML files.

Run from the repository root:  python3 docs/mockup/chat-width/make.py
The page's fonts are put inline, so each file opens on its own and loads
nothing from anywhere. The look follows internal/web/page.html.
"""
import base64
import os

HERE = os.path.dirname(os.path.abspath(__file__))
FONTS = os.path.join(HERE, '..', '..', '..', 'internal', 'web', 'fonts')


def font(family, weight, name):
    with open(os.path.join(FONTS, name), 'rb') as f:
        b = base64.b64encode(f.read()).decode()
    return "@font-face{font-family:'%s';font-weight:%d;font-style:normal;src:url(data:font/woff2;base64,%s) format('woff2')}" % (family, weight, b)


FACES = '\n'.join([
    font('IBM Plex Sans', 400, 'ibm-plex-sans-latin-400-normal.woff2'),
    font('IBM Plex Sans', 600, 'ibm-plex-sans-latin-600-normal.woff2'),
    font('JetBrains Mono', 400, 'jetbrains-mono-latin-400-normal.woff2'),
])

# The page's own styles for chat text (page.html .said / .md and friends).
BASE = """
html,body{margin:0;background:#0B0F17;height:100%}
body{color:#E6EBF4;font-family:'IBM Plex Sans',system-ui,sans-serif;font-size:14px;line-height:1.45}
*{box-sizing:border-box}
.mono{font-family:'JetBrains Mono',monospace}
.root{height:100vh;display:flex;flex-direction:column;overflow:hidden}
.top{flex:none;display:flex;align-items:center;gap:12px;height:52px;padding:0 16px;border-bottom:1px solid #232C3D}
.brand{display:inline-flex;align-items:center;gap:8px;font-weight:600}
.crumb{height:36px;display:inline-flex;align-items:center;padding:0 12px;border:1px solid #334056;border-radius:8px;font-weight:600}
.tag{margin-left:auto;font-size:12px;color:#FBBF24;border:1px solid #FBBF24;border-radius:999px;padding:3px 10px}
.pane{flex:1;min-height:0;display:flex;flex-direction:column;background:#0E131D}
.head{flex:none;display:flex;align-items:center;justify-content:space-between;padding:12px var(--pad);border-bottom:1px solid #232C3D}
.who{display:inline-flex;align-items:center;gap:8px;font-weight:600}
.dot{width:10px;height:10px;border-radius:3px;background:#FF8A73}
.sub{font-weight:400;font-size:12px;color:#9AA6BA}
.model{height:32px;display:inline-flex;align-items:center;padding:0 8px;border:1px solid #2B3548;border-radius:6px;background:#0B0F17;font-size:11px;color:#C3CCDA}
.feed{flex:1;min-height:0;overflow:auto;padding:16px var(--pad);display:flex;flex-direction:column;gap:10px}
.said{margin:0;line-height:1.55;color:#D5DCE8;overflow-wrap:anywhere}
.said p{margin:0 0 .6em}.said>*:last-child{margin-bottom:0}
.said h3{font-size:1.05em;font-weight:600;margin:.9em 0 .35em;line-height:1.3}
.said ul{margin:0 0 .6em;padding-left:1.4em}.said li{margin:.15em 0}
.said code{background:#0B0F17;border:1px solid #232C3D;border-radius:4px;padding:1px 5px;font-family:ui-monospace,Menlo,monospace;font-size:.9em}
.said pre{background:#0B0F17;border:1px solid #232C3D;border-radius:8px;padding:10px 12px;margin:0 0 .6em;overflow:auto;white-space:pre;font-size:.88em;line-height:1.5}
.said pre code{background:none;border:0;padding:0}
.said .tbl{overflow:auto;margin:0 0 .6em}
.said table{border-collapse:collapse;font-size:.92em}
.said th,.said td{border:1px solid #232C3D;padding:4px 8px;text-align:left;vertical-align:top}.said th{background:#0B0F17}
.you{align-self:flex-end;max-width:85%;display:flex;flex-direction:column;align-items:flex-end;gap:6px}
.you p{margin:0;padding:8px 12px;border-radius:10px 10px 2px 10px;background:#1F2A3D;line-height:1.5;white-space:pre-wrap;overflow-wrap:anywhere}
.att{display:inline-flex;align-items:center;gap:8px;padding:6px 10px;border:1px solid #334056;border-radius:8px;background:#0B0F17;font-size:12px}
.foot{flex:none;display:flex;flex-direction:column;gap:8px;padding:12px var(--pad);border-top:1px solid #232C3D}
.box{width:100%;resize:none;padding:10px 12px;border-radius:8px;border:1px solid #7DB7FF;background:#0B0F17;color:#E6EBF4;font:inherit;line-height:1.45;height:calc(8 * 1.45em + 22px);overflow:hidden;outline:none}
.row{display:flex;align-items:center;gap:8px}
.ghost{display:inline-flex;align-items:center;gap:6px;height:36px;padding:0 10px;border-radius:8px;font-size:13px;color:#9AA6BA}
.send{margin-left:auto;display:inline-flex;align-items:center;gap:6px;height:40px;padding:0 16px;border-radius:8px;background:#E6EBF4;color:#0B0F17;font-weight:600}
"""

FILE_ICON = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="#9AA6BA" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/></svg>'
SEND_ICON = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M12 19V5M5 12l7-7 7 7"/></svg>'
CLIP_ICON = '<svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 11.5l-8 8a5 5 0 0 1-7-7l8.5-8.5a3.5 3.5 0 0 1 5 5L10 17.5a2 2 0 0 1-3-3l7.5-7.5"/></svg>'

LEAD = """
<p>T-61 is done and merged. Here is what changed, what the Reviewer checked, and what is left for you to try in Chrome before the next slice starts.</p>
<h3>What changed</h3>
<ul>
<li>A task that waits on a merge card now says so in the list, with the card's number, instead of showing <code>Open</code> with no reason.</li>
<li>The merge card names the branch and the commit, and the check's last lines when it failed, so you can decide without opening the log.</li>
<li>A failed check no longer stops the line: the next task starts, and the failed one waits for your answer.</li>
</ul>
<h3>Where each task stands</h3>
<div class="tbl"><table>
<tr><th>Task</th><th>State</th><th>Who has it</th><th>What it waits on</th></tr>
<tr><td class="mono">T-59</td><td>Building</td><td>Builder-1</td><td>Nothing; the build stage is under way and should finish within the hour</td></tr>
<tr><td class="mono">T-60</td><td>Waiting</td><td>Reviewer</td><td>Your answer on D-88: merge although the check failed on one flaky test</td></tr>
<tr><td class="mono">T-61</td><td>Done</td><td>&mdash;</td><td>Nothing; merged as 4f2c91e on hub</td></tr>
<tr><td class="mono">T-62</td><td>Building</td><td>Builder-4</td><td>Nothing yet; mocks for the chat width come back to you to pick</td></tr>
</table></div>
<p>The part of the change that decides when the line moves on is short. This is the new rule in <code>internal/factory/side.go</code>:</p>
<pre><code>// nextInLine starts the next waiting task when a slot is free. A task held
// by a merge card no longer blocks the line; it keeps its place and waits.
func (f *Factory) nextInLine() *Item {
	for _, it := range f.queueLocked() {
		if it.waitsOnCard() {
			continue // the owner answers the card; the line goes on meanwhile
		}
		if f.slotFree(it.stageRole()) {
			return it
		}
	}
	return nil
}</code></pre>
<p>I checked it against the side-by-side rules from T-29: two tasks never hold the same copy, and a merge still waits for the one before it. The Reviewer ran the full tests twice; both runs passed, and the one flaky test from D-88 did not fail again.</p>
<p>What to try: open the Test team, start two small tasks, and say No to the first merge card. The second task should go on building while the first waits, and the list should say which card it waits on.</p>
"""

OWNER = 'Here is what I see on the Lead\'s page after the last rebuild: the box stays two lines high, and the chat is still narrow on my screen. Can you check the screenshot and tell me whether the page I have open is the new one?'
ATTACH = 'uploads/20261221-165132-image.png'
DRAFT = '\n'.join([
    'Thanks. Before you start on the width:',
    '1. Keep the box growing the way it does now, up to about ten lines.',
    '2. Tables and code should never be squeezed; let them scroll sideways if they must.',
    '3. My own messages can stay on the right, but not so wide that they are hard to read.',
    '4. Show me each mock at my laptop width and on the big screen.',
    '5. Say for each one how long a line of text gets.',
    'I will pick one tonight.',
    'Thanks, V.',
])


def page(title, tag, css):
    return f"""<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{title}</title>
<style>
{FACES}
{BASE}
{css}
</style></head>
<body><div class="root">
<div class="top"><span class="brand"><span style="width:10px;height:10px;border-radius:50%;background:#4ADE80"></span>rig-roll</span><span style="color:#56627A">/</span><span class="crumb">rig-roll</span><span class="tag">{tag}</span></div>
<div class="pane">
<div class="head"><span class="who"><span class="dot"></span>Lead <span class="sub">live session</span></span><span class="model mono">claude-opus-5-5</span></div>
<div class="feed">
<div class="said lead">{LEAD}</div>
<div class="you"><p>{OWNER}</p><span class="att mono">{FILE_ICON}{ATTACH}</span></div>
</div>
<div class="foot">
<textarea class="box" aria-label="Message" readonly>{DRAFT}</textarea>
<div class="row"><span class="ghost">Settings</span><span class="ghost">{CLIP_ICON}Attach</span><span class="send">{SEND_ICON}Send</span></div>
</div>
</div></div></body></html>
"""


MOCKS = {
    # 1: a fixed 960px column, centred; on a narrow window 16px each side.
    'mock-1-960.html': ('Chat width, mock 1: a 960px column', 'Mock 1 · 960px column',
                        '.pane{--pad:max(16px, calc(50% - 480px))}'),
    # 2: the column takes the window, less 32px or more each side, up to 1200px.
    'mock-2-fluid-1200.html': ('Chat width, mock 2: the window, up to 1200px', 'Mock 2 · the window, up to 1200px',
                               '.pane{--pad:max(32px, calc(50% - 600px))}'),
    # 3: the whole width; the member's text on the left and the owner's on the
    # right, each held to about 75 characters a line. Tables and code may use
    # the whole width, since they do not wrap.
    'mock-3-full-width.html': ('Chat width, mock 3: the whole width', 'Mock 3 · whole width, lines held to 75ch',
                               '.pane{--pad:32px}'
                               '.lead>p,.lead>ul,.lead>h3{max-width:75ch}'
                               '.you{max-width:75ch}'
                               '.lead pre,.lead .tbl{max-width:100%}'
                               '.foot .box,.foot .row{max-width:100%}'),
}

if __name__ == '__main__':
    for name, (title, tag, css) in MOCKS.items():
        with open(os.path.join(HERE, name), 'w') as f:
            f.write(page(title, tag, css))
        print('wrote', name)
