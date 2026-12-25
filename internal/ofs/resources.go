package ofs

import (
	"path"
	"regexp"
	"strings"
)

func (l *loader) validateResources() {
	for _, file := range l.paths("runner") {
		l.f.Runners = append(l.f.Runners, slug(file))
		l.advise(file, "Runner")
	}
	for _, file := range l.paths("automation") {
		l.f.Automations = append(l.f.Automations, path.Base(path.Dir(file)))
		l.advise(file, "Automation")
		l.checkAutomation(file, l.docs[file].raw)
		l.f.Crons = append(l.f.Crons, cronsOf(file, l.docs[file])...)
	}
	for _, file := range l.paths("webhook") {
		l.f.Webhooks = append(l.f.Webhooks, slug(file))
		l.advise(file, "Webhook")
		l.checkWebhook(file, l.docs[file].raw)
	}
	seenScorers := make(map[string]string)
	for _, file := range l.paths("scorer") {
		l.advise(file, "Scorer")
		l.checkScorer(file, l.docs[file].raw, seenScorers)
	}

	tasks := make(map[string][]string)
	for _, file := range l.paths("benchmark-task") {
		dir := path.Dir(path.Dir(file))
		tasks[dir] = append(tasks[dir], file)
		if l.files[dir+"/suite.yaml"] == nil {
			l.problem(file, "Add a suite.yaml manifest for this benchmark task.")
		}
	}
	seenSuites := make(map[string]string)
	for _, file := range l.paths("benchmark-suite") {
		l.advise(file, "Benchmark suite")
		l.checkBenchmark(file, l.docs[file].raw, tasks[path.Dir(file)], seenSuites)
	}
}

func slug(file string) string { return strings.TrimSuffix(path.Base(file), ".yaml") }

func (l *loader) checkAutomation(file string, m map[string]any) {
	l.checkWorker(file, "worker", text(m["worker"]))
	l.checkStage(file, "stage", text(m["stage"]))
	l.checkRunner(file, "runner", m["runner"])
	if _, ok := m["stage"]; ok {
		for _, key := range []string{"worker", "model", "harness", "runner", "secrets", "mcpServers", "requiredRepos"} {
			if _, ok := m[key]; ok {
				l.problem(file, "Remove %s when the automation targets a stage.", key)
			}
		}
	}
	unnamed := 0
	for _, trigger := range array(m["triggers"]) {
		if s := object(object(trigger)["schedule"]); s != nil && strings.TrimSpace(text(s["name"])) == "" {
			unnamed++
		}
	}
	if unnamed > 1 {
		l.problem(file, "Name the inline schedules; at most one schedule may omit its name.")
	}
}

// HTTP field names are tokens, not arbitrary strings.
var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

func (l *loader) checkWebhook(file string, m map[string]any) {
	_, signature := m["signatureScheme"]
	if text(m["authMode"]) == "signature" && !signature {
		l.problem(file, "Set signatureScheme when authMode is signature.")
	} else if text(m["authMode"]) != "signature" && signature {
		l.problem(file, "Remove signatureScheme unless authMode is signature.")
	}
	if v, ok := m["deliveryIdHeader"]; ok {
		name := text(v)
		if !headerName.MatchString(name) {
			l.problem(file, "Set deliveryIdHeader to a valid HTTP header name.")
		}
		switch strings.ToLower(name) {
		case "authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "api-key", "x-auth-token", "x-gitlab-token",
			"x-hub-signature", "x-hub-signature-256", "stripe-signature", "x-slack-signature", "sentry-hook-signature", "x-shopify-hmac-sha256":
			l.problem(file, "deliveryIdHeader must not use a credential-bearing header such as %q.", name)
		}
	}
}

func (l *loader) checkScorer(file string, m map[string]any, names map[string]string) {
	if name := text(m["name"]); name != "" {
		l.uniqueName(file, "scorer", name, names)
		l.f.Scorers = append(l.f.Scorers, name)
	}
	for _, w := range stringsIn(m["workers"]) {
		l.checkWorker(file, "workers", w)
	}
	for _, s := range stringsIn(m["stages"]) {
		l.checkStage(file, "stages", s)
	}
	l.checkRunner(file, "runner", m["runner"])
	passing, valid := score(m["passingScore"])
	above, below := false, false
	labels := make(map[string]bool)
	for _, v := range array(m["labels"]) {
		label := object(v)
		if name := text(label["value"]); name != "" {
			if labels[name] {
				l.problem(file, "Duplicate scorer label value %q; give every label a different value.", name)
			}
			labels[name] = true
		}
		if n, ok := score(label["score"]); ok {
			above = above || n >= passing
			below = below || n < passing
		}
	}
	if valid && (!above || !below) {
		l.problem(file, "Set labels so at least one score meets passingScore and at least one is below it.")
	}
}

func score(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case uint64:
		return float64(n), true
	case float64:
		return n, true
	default:
		return 0, false
	}
}

func (l *loader) checkBenchmark(file string, m map[string]any, files []string, names map[string]string) {
	if m == nil {
		return
	}
	if name := text(m["name"]); name != "" {
		l.uniqueName(file, "benchmark suite", name, names)
		l.f.Benchmarks = append(l.f.Benchmarks, name)
	}
	l.checkWorker(file, "worker", text(m["worker"]))
	l.checkStage(file, "stage", text(m["stage"]))
	l.checkRunner(file, "correctnessScorer.runner", object(m["correctnessScorer"])["runner"])
	expected := make(map[string]bool)
	for _, name := range stringsIn(m["tasks"]) {
		taskFile := path.Dir(file) + "/tasks/" + name + ".yaml"
		if strings.Contains(name, "/") || l.files[taskFile] == nil {
			l.problem(file, "Benchmark task %q is listed in tasks but its task file is missing.", name)
		}
		expected[taskFile] = true
	}
	for _, taskFile := range files {
		if !expected[taskFile] {
			l.problem(taskFile, "List benchmark task %q in suite.yaml's tasks.", slug(taskFile))
		}
	}
	configs := make(map[string]bool)
	for _, v := range array(m["configurations"]) {
		c := object(v)
		name := text(c["name"])
		if name != "" && configs[name] {
			l.problem(file, "Duplicate benchmark configuration name %q; give each configuration a different name.", name)
		}
		configs[name] = true
		for _, w := range array(c["workers"]) {
			l.checkWorker(file, "configuration "+name, text(object(w)["worker"]))
		}
	}
}

func (l *loader) uniqueName(file, kind, name string, seen map[string]string) {
	if earlier := seen[name]; earlier != "" {
		l.problem(file, "Duplicate %s name %q; it is already used in %s.", kind, name, earlier)
	} else {
		seen[name] = file
	}
}
