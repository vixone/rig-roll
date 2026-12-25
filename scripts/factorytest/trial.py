#!/usr/bin/env python3
"""Trial of the New factory chat on a real Pi, old against new (T-233).

It costs money: at most $20 at list prices over all its runs, kept in
ledger.json beside it. Each run has a rig-roll of its own in a temporary home,
signed in by a link to your Pi's auth.json.

  python3 scripts/factorytest/trial.py --base feb5020 --out DIR [--jobs a,b] [--arms old,new]
  python3 scripts/factorytest/trial.py --base feb5020 --out DIR --task newsletter   # the new team does a real task
"""
import argparse, glob, json, os, shutil, signal, subprocess, sys, tempfile, time, urllib.error, urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(HERE))
LEDGER = os.path.join(HERE, "ledger.json")
CAP = 20.0

# name: (what the owner types, what he answers to a question, files of the folder)
ISSUE = """# Garden News, %s

Hello from the shop. %s

This week's pick: %s.

See you among the pots,
Rosa
"""
JOBS = {
    "workers": ("I want a lead and 10 workers.", "They build and fix the shop's code.",
                {"go.mod": "module shop\n\ngo 1.22\n", "shop.go": "package shop\n\n// Total adds the prices, in cents.\nfunc Total(prices []int) (t int) {\n\tfor _, p := range prices {\n\t\tt += p\n\t}\n\treturn t\n}\n",
                 "shop_test.go": "package shop\n\nimport \"testing\"\n\nfunc TestTotal(t *testing.T) {\n\tif Total([]int{1, 2}) != 3 {\n\t\tt.Fatal(\"total\")\n\t}\n}\n", "README.md": "A small shop. Test with `go test ./...`.\n"}),
    "vacuum": ("Every morning, find me the best offers for a cordless vacuum cleaner.", "Germany, at most 300 euros, suction and battery matter most, at 07:00, the top 3.", {}),
    "newsletter": ("I need a weekly newsletter for my garden shop. The past issues and the product list are in this folder.", "Every Friday, about 250 words, in the voice of the past issues. I send it myself.",
                   {"issues/2026-12-04.md": ISSUE % ("4 December", "The first frost came early, so wrap your olive in fleece.", "bulb fibre, 4.50 euros a bag"),
                    "issues/2026-12-11.md": ISSUE % ("11 December", "Short days, long evenings: a good time to clean and oil your tools.", "linseed oil, 7.90 euros"),
                    "products.csv": "name,price_eur,in_stock\nbulb fibre,4.50,yes\nlinseed oil,7.90,yes\nfrost fleece 2x5 m,11.20,yes\nbird feeder,14.00,yes\nsuet balls (10),5.60,yes\nhyacinth in a glass,6.80,no\ncopper plant labels (12),9.40,yes\n"}),
    "phone-app": ("Make me a phone app from nothing: a habit tracker.", "It should run on Android and iPhone, with the data kept on the phone. You choose the rest.", {}),
    "spreadsheets": ("This folder of spreadsheets is a mess. Clean it up.", "One clean file for customers and one for orders, the originals left as they are, dates as YYYY-MM-DD.",
                     {"customers_2025.csv": "id,name,email,joined\n1,Anna Weber,anna@example.com,03/02/2025\n2,Ben Kurz,ben@example.com,2025-03-11\n3, carla  MEYER ,carla@example.com,11.04.2025\n",
                      "customers new (2).csv": "Name;E-Mail;Customer No;Since\nAnna Weber;ANNA@example.com;1;2025-02-03\nDavid Roth;david@example.com;4;7 May 2025\nCarla Meyer;carla@example.com;3;2025-04-11\n",
                      "orders.csv": "order,customer,date,total\nA-1,1,2025-05-02,\"12,50\"\nA-2,3,02.05.2025,8.00\nA-2,3,2025-05-02,8.00\nA-3,9,2025-05-09,21.00\n",
                      "orders_june.csv": "order,customer,date,total\nA-4,4,6/1/2025,EUR 14\nA-5,2,2025-06-03,\n"}),
    "book": ("Translate this book into French.", "French of France, names stay, the same file names in a fr folder.",
             {"book/01-the-lighthouse.md": "# The lighthouse\n\nMara Quill kept the light at Sallow Point, as her father had before her. The lamp was older than both of them, and it did not care who wound it.\n",
              "book/02-the-letter.md": "# The letter\n\nThe letter came with the herring boat. \"We are closing the Point,\" said the Harbour Board, in the politest words it had.\n",
              "book/03-the-storm.md": "# The storm\n\nThat night the glass fell faster than Mara had ever seen it fall. She wound the lamp, and wound it again, and waited.\n"}),
}
TASKS = {
    "newsletter": "Write this week's issue, for 18 December 2026. Topic: looking after garden birds in winter.",
    "spreadsheets": "Clean up the spreadsheets: one clean customers file and one clean orders file in a clean folder. Leave the originals as they are.",
}


def spent():
    try:
        with open(LEDGER) as f:
            return sum(e["cost"] for e in json.load(f))
    except FileNotFoundError:
        return 0.0


def record(entry):
    try:
        with open(LEDGER) as f:
            all_ = json.load(f)
    except FileNotFoundError:
        all_ = []
    all_.append(entry)
    with open(LEDGER, "w") as f:
        json.dump(all_, f, indent=1)


def messages(dir_):
    """Every message of every session under dir."""
    for path in glob.glob(dir_ + "/**/*.jsonl", recursive=True, include_hidden=True):
        with open(path, errors="replace") as f:
            for line in f:
                try:
                    m = json.loads(line).get("message")
                except (ValueError, AttributeError):
                    continue
                if isinstance(m, dict):
                    yield path, m


def cost_of(dir_):
    return sum(((m.get("usage") or {}).get("cost") or {}).get("total", 0) for _, m in messages(dir_) if m.get("role") == "assistant")


def environ(dir_):
    owner = os.path.expanduser("~/.pi/agent")  # your own Pi: its sign-in and packages
    env = {k: v for k, v in os.environ.items() if not (k.endswith("_API_KEY") or "TOKEN" in k or k.startswith(("RIGROLL_", "PI_", "ANTHROPIC_", "OPENAI_", "CLAUDE")))}
    env.update(HOME=dir_ + "/home", RIGROLL_HOME=dir_ + "/rig-roll", TMPDIR=dir_ + "/tmp", PI_CODING_AGENT_DIR=owner, RIGROLL_OWNER_PI=owner,
               PATH=os.path.expanduser("~/.local/bin") + os.pathsep + os.environ["PATH"],
               GIT_AUTHOR_NAME="trial", GIT_AUTHOR_EMAIL="trial@example.invalid", GIT_COMMITTER_NAME="trial", GIT_COMMITTER_EMAIL="trial@example.invalid")
    return env


class Server:
    def __init__(self, binary, dir_):
        self.dir, env = dir_, environ(dir_)
        for d in ("home", "tmp", "rig-roll"):
            os.makedirs(dir_ + "/" + d, exist_ok=True)
        with open(dir_ + "/server.log", "w") as log:
            self.proc = subprocess.Popen([binary, "serve", "--port", "0"], env=env, cwd=dir_, stdout=log, stderr=log, start_new_session=True)
        for _ in range(300):
            try:
                with open(dir_ + "/rig-roll/server.json") as f:
                    info = json.load(f)
                self.addr, self.token = info["addr"], info["token"]
                return
            except (OSError, ValueError, KeyError):
                time.sleep(0.1)
        raise RuntimeError("rig-roll did not start: see " + dir_ + "/server.log")

    def call(self, method, path, body=None):
        req = urllib.request.Request("http://" + self.addr + path, None if body is None else json.dumps(body).encode(), method=method,
                                     headers={"Origin": "http://" + self.addr, "Content-Type": "application/json", "X-Rigroll-Token": self.token})
        try:
            with urllib.request.urlopen(req, timeout=180) as r:
                return json.load(r)
        except urllib.error.HTTPError as e:
            raise RuntimeError("%s %s: %s %s" % (method, path, e.code, e.read().decode()))

    def close(self):
        try:
            self.call("POST", "/api/shutdown", {})
            self.proc.wait(20)
        except Exception:
            pass
        if self.proc.poll() is None:
            os.killpg(self.proc.pid, signal.SIGKILL)
        for pid in subprocess.run(["pgrep", "-f", os.path.basename(self.dir)], capture_output=True, text=True).stdout.split():
            if int(pid) != os.getpid():
                try:
                    os.kill(int(pid), signal.SIGKILL)
                except ProcessLookupError:
                    pass


def folder(dir_, job):
    project = dir_ + "/project"
    os.makedirs(project)
    files = JOBS[job][2]
    for name, text in files.items():
        os.makedirs(os.path.dirname(project + "/" + name), exist_ok=True)
        with open(project + "/" + name, "w") as f:
            f.write(text)
    if files:
        for args in (["init", "-q", "-b", "main"], ["add", "-A"], ["commit", "-qm", "what was there"]):
            subprocess.run(["git"] + args, cwd=project, env=environ(dir_), check=True)
    return project


def chat(server, project, job):
    """Says the request, answers up to two questions and returns the dialog."""
    ask, answer, _ = JOBS[job]
    cid = server.call("POST", "/api/builder/chats", {"kind": "factory"})["id"]
    text = ask
    for _ in range(3):
        server.call("POST", "/api/builder/chats/%s/say" % cid, {"text": text, "folder": project})
        while True:
            time.sleep(5)
            c = server.call("GET", "/api/builder/chats/" + cid)
            if not c["thinking"]:
                break
        if c.get("proposal") or c["messages"][-1]["who"] == "error":
            break
        text = answer
    return cid, c


def work(server, fid, ask, limit):
    """Gives the team the task and waits until it is done; says how it ended."""
    server.call("PATCH", "/api/f/%s/config" % fid, {"auto": True, "spendLimit": limit})
    team = server.call("GET", "/api/f/" + fid)
    lead = next((m["name"] for m in team["members"] if m.get("lead")), "lead")
    server.call("POST", "/api/f/%s/say" % fid, {"member": lead, "text": ask, "new": True})
    start, stuck, quiet = time.time(), time.time(), 0
    while time.time() - start < 1500:
        time.sleep(5)
        v = server.call("GET", "/api/f/" + fid)
        open_ = any(i["kind"] == "conversation" and i["state"] != "done" for i in v.get("items") or [])
        cards = 0
        for w in v.get("waiting") or []:
            kind = w["kind"]
            if kind in ("Spend limit", "Merge failed"):
                return "ended on a %s card" % kind
            answer = {"answer": "other", "text": "You decide, and say what you assumed."}
            if kind == "Merge" or kind.startswith("Decision from"):
                answer = {"answer": "yes"}
            elif kind in ("Team change", "Retro proposal"):
                answer = {"answer": "no"}
            cards += 1
            print("    card %s answered %s" % (kind, answer["answer"]), flush=True)
            try:
                server.call("POST", "/api/f/%s/decisions/%s" % (fid, w["decision"]), answer)
            except RuntimeError as e:
                print("   ", e)
        if any(m.get("status") == "working" for m in v["members"]) or v.get("leadQueue") or cards:
            stuck, quiet = time.time(), 0
            continue
        quiet += 1
        if not open_ and quiet >= 4:
            return "done"
        if time.time() - stuck > 300:
            return "nobody worked for 5 minutes, the task not done: " + str(v.get("error"))
    return "not finished in 25 minutes"


def run(binary, job, arm, out, task):
    limit = 3.5
    reserve = limit + 1.5 if task else 1.5
    if spent() + reserve > CAP:
        sys.exit("Stopped at the limit: $%.2f of $%.2f spent." % (spent(), CAP))
    name = job + "-" + arm + ("-task" if task else "")
    dir_ = tempfile.mkdtemp(prefix="factorytest-")
    keep = os.path.join(out, name)
    shutil.rmtree(keep, ignore_errors=True)
    os.makedirs(keep)
    entry = {"job": job, "arm": arm, "task": task, "cost": reserve}
    server = None
    try:
        project = folder(dir_, job)
        server = Server(binary, dir_)
        server.call("POST", "/api/setup/login", {})
        if not os.path.islink(dir_ + "/rig-roll/pi-agent/auth.json"):
            raise RuntimeError("the sign-in was not linked")
        cid, c = chat(server, project, job)
        with open(keep + "/chat.json", "w") as f:
            json.dump(c, f, indent=1)
        msgs = [m for _, m in messages(dir_)]
        entry["model"] = sorted({m["model"] for m in msgs if m.get("role") == "assistant" and m.get("model")})
        refusals = [x["text"] for m in msgs if m.get("role") == "toolResult" and m.get("isError") for x in m.get("content", []) if x.get("type") == "text"]
        entry["refused"] = len(refusals)
        with open(keep + "/refusals.txt", "w") as f:
            f.write("\n\n".join(refusals))
        entry["chat_cost"] = round(cost_of(dir_), 3)
        p = c.get("proposal")
        if p:
            made = server.call("POST", "/api/builder/chats/%s/confirm" % cid, {"name": p.get("name") or job, "folder": project, "provider": "anthropic"})
            entry["launched"] = made["result"]
            shutil.copytree(project + "/.rig-roll/factory", keep + "/team")
            if task:
                entry["end"] = work(server, made["result"], TASKS[job], limit)
    except Exception as e:
        entry["error"] = str(e)
    finally:
        if server:
            server.close()
        entry["cost"] = round(cost_of(dir_), 3)
        record(entry)
        # The whole run, sessions and all; never the link to the sign-in.
        shutil.rmtree(dir_ + "/rig-roll/pi-agent", ignore_errors=True)
        if os.path.isdir(dir_ + "/project"):
            shutil.copytree(dir_ + "/project", keep + "/project", symlinks=True, ignore=shutil.ignore_patterns("worktrees", ".git"))
        for i, path in enumerate(glob.glob(dir_ + "/rig-roll/**/*.jsonl", recursive=True)):
            shutil.copy(path, "%s/chat-session-%d.jsonl" % (keep, i))
        shutil.copy(dir_ + "/server.log", keep) if os.path.exists(dir_ + "/server.log") else None
        shutil.rmtree(dir_, ignore_errors=True)
        print(name, json.dumps(entry), "spent $%.2f" % spent(), flush=True)


def build(base, tmp, arm):
    src, binary = ROOT, tmp + "/rig-roll-" + arm
    if arm == "old":
        src = tmp + "/old-src"
        os.makedirs(src)
        subprocess.run("git archive %s | tar -xf - -C '%s'" % (base, src), shell=True, cwd=ROOT, check=True)
    subprocess.run(["go", "build", "-o", binary, "."], cwd=src, check=True)
    return binary


def main():
    a = argparse.ArgumentParser(description=__doc__)
    a.add_argument("--base", required=True, help="the commit with the old chat")
    a.add_argument("--out", required=True, help="where each run's chat, team and files are kept")
    a.add_argument("--jobs", default=",".join(JOBS))
    a.add_argument("--arms", default="old,new")
    a.add_argument("--task", help="the new chat's team for this job does a real task")
    o = a.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        if o.task:
            run(build(o.base, tmp, "new"), o.task, "new", o.out, True)
            return
        for arm in o.arms.split(","):
            binary = build(o.base, tmp, arm)
            for job in o.jobs.split(","):
                run(binary, job, arm, o.out, False)


if __name__ == "__main__":
    main()
