package ofs

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Unsupported describes a feature this Workmill build cannot honor.
type Unsupported struct {
	Where   string
	Feature string
}

// Step is one worker launch in a command plan.
type Step struct {
	Stage  string
	Worker string
	Prompt string
}

// Harness resolves the coding harness and model without substituting a
// different runtime for a required one. Commands don't require an agent.
func (f *Factory) Harness(w *Worker) (kind, model string, err error) {
	defaults := object(f.Raw["workerDefaults"])
	kind = "pi"
	explicit := false
	for _, src := range []map[string]any{defaults, w.Front} {
		h := object(src["harness"])
		if name := text(h["type"]); name != "" {
			kind = name
			explicit = true
		}
		if h["auth"] != nil || h["reasoningLevel"] != nil {
			return "", "", fmt.Errorf("agent harness settings cannot be enforced")
		}
		if id, ok := h["model"].(string); ok {
			model = id
		}
		if id := text(src["model"]); id != "" {
			model = id
		}
	}
	if len(w.Ext.Command) > 0 && !explicit {
		return "command", "", nil
	}
	if len(w.Ext.Command) == 0 && ((kind == "pi" && len(w.Ext.RPCCommand) == 0) || (kind == "rpc" && len(w.Ext.RPCCommand) > 0)) && model != "" {
		return kind, model, nil
	}
	return "", "", fmt.Errorf("required agent harness %q and its model cannot run with these settings", kind)
}

// Plan returns an executable route or blocking features, plus advisory reports
// for features that are not needed by the route.
func (f *Factory) Plan() (steps []Step, blocking []Unsupported, notEnforced []Unsupported) {
	used := make(map[Unsupported]bool)
	hold := func(where, description string) {
		blocking = append(blocking, Unsupported{where, description})
	}
	checkWorker := func(where, name string) {
		worker := f.Workers[name]
		if worker == nil {
			hold(where, fmt.Sprintf("Unknown worker %q.", name))
			return
		}
		if _, _, err := f.Harness(worker); err != nil {
			hold(where, fmt.Sprintf("Worker %q: %v.", name, err))
		}
		defaults := object(f.Raw["workerDefaults"])
		file := workerFile(name)
		if len(array(worker.Front["requiredRepos"])) != 0 {
			used[advisory(file, "requiredRepos")] = true
			hold(where, fmt.Sprintf("Worker %q declares requiredRepos, which this build cannot prepare.", name))
		}
		if runner := text(worker.Front["runner"]); runner != "" {
			used[advisory("runners/"+runner+".yaml", "Runner")] = true
			hold(where, fmt.Sprintf("Worker %q needs runner %q, which this build cannot run.", name, runner))
		} else if runner := text(defaults["runner"]); runner != "" {
			used[advisory("runners/"+runner+".yaml", "Runner")] = true
			hold(where, fmt.Sprintf("Worker %q inherits runner %q, which this build cannot run.", name, runner))
		}
		for _, key := range []string{"mcpServers", "secrets", "networkPolicy"} {
			value, source := worker.Front[key], file
			if value == nil && key != "networkPolicy" {
				value, source = defaults[key], manifest+" workerDefaults"
			}
			// Root secrets declare what is available, not what is passed to the worker.
			if value == nil && key != "secrets" {
				value, source = f.Raw[key], manifest
			}
			if len(object(value)) != 0 || len(array(value)) != 0 || (key == "networkPolicy" && value != nil) {
				used[advisory(source, key)] = true
				hold(where, fmt.Sprintf("Worker %q needs %s from %s, which this build cannot enforce.", name, key, source))
			}
		}
	}

	if f.Blueprint == nil {
		where := "worker " + f.Foreman
		checkWorker(where, f.Foreman)
		if worker := f.Workers[f.Foreman]; worker != nil {
			steps = append(steps, Step{"foreman", f.Foreman, worker.Prompt})
		}
	} else {
		var walk func(*Scope, string, bool)
		walk = func(scope *Scope, where string, root bool) {
			stages := make(map[string]*Stage, len(scope.Stages))
			for _, stage := range scope.Stages {
				stages[stage.Name] = stage
			}
			seen := make(map[string]bool)
			var follow func([]Edge, string)
			follow = func(edges []Edge, from string) {
				if len(edges) != 1 {
					hold(from, "This build needs exactly one unconditional outgoing edge.")
				}
				for _, edge := range edges {
					if edge.When != "" {
						hold(from, fmt.Sprintf("Conditional edge to %q needs an agent to evaluate %q.", edge.Stage, edge.When))
					}
				}
				for _, edge := range edges {
					stage := stages[edge.Stage]
					if edge.Stage == "end" || stage == nil || seen[stage.Name] {
						continue
					}
					seen[stage.Name] = true
					at := "blueprint stage " + stage.Name
					if stage.Nested != nil {
						hold(at, "Nested scopes cannot run in this build.")
					}
					for _, gate := range stage.Gates {
						hold(at, fmt.Sprintf("Human gate %q cannot run in this build.", gate.Name))
					}
					checkWorker(at, stage.Worker)
					if stage.Nested != nil {
						walk(stage.Nested, at, false)
					} else if root {
						steps = append(steps, Step{stage.Name, stage.Worker, stage.Prompt})
					}
					follow(stage.To, at)
				}
			}
			follow(scope.Start, where+" start")
		}
		walk(f.Blueprint.Root, "blueprint", true)
	}
	if len(blocking) != 0 {
		steps = nil
	}
	for _, report := range f.advisories {
		if !used[report] {
			notEnforced = append(notEnforced, report)
		}
	}
	return steps, blocking, notEnforced
}

// PlanFor applies an exact action allowlist to a structurally supported plan.
// A draft-only mission may opt out of the final merge step at a declared stop.
func (f *Factory) PlanFor(permissions []string) ([]Step, []Unsupported, []Unsupported) {
	steps, blocking, notEnforced := f.Plan()
	if len(blocking) != 0 {
		return nil, blocking, notEnforced
	}

	if raw, declared := object(f.Raw["x-workmill"])["stopAfter"]; declared {
		stop, ok := raw.(string)
		if !ok || strings.TrimSpace(stop) == "" {
			return nil, []Unsupported{{manifest, "Use a nonblank string for x-workmill.stopAfter."}}, notEnforced
		}
		if slices.Contains(permissions, "draft") && !slices.Contains(permissions, "merge") {
			// Only omit a single, dedicated merge step. The declared stop
			// must be its immediate predecessor in execution order.
			n := len(steps)
			if n < 2 || steps[n-2].Stage != stop || !slices.Equal(f.Workers[steps[n-1].Worker].Ext.Actions, []string{"merge"}) {
				return nil, []Unsupported{{manifest, fmt.Sprintf("x-workmill.stopAfter %q must name the stage immediately before a final merge-only step.", stop)}}, notEnforced
			}
			steps = steps[:n-1]
		}
	}

	seen := make(map[string]bool)
	for _, step := range steps {
		if seen[step.Worker] {
			continue
		}
		seen[step.Worker] = true
		for _, action := range f.Workers[step.Worker].Ext.Actions {
			if !slices.Contains(permissions, action) {
				blocking = append(blocking, Unsupported{"requested actions", fmt.Sprintf("worker %s wants to %s", step.Worker, action)})
			}
		}
	}
	if len(blocking) != 0 {
		sort.Slice(blocking, func(i, j int) bool { return blocking[i].Feature < blocking[j].Feature })
		return nil, blocking, notEnforced
	}
	return steps, nil, notEnforced
}

// RequestedActions returns the declarations of workers in an executable plan.
func (f *Factory) RequestedActions() map[string][]string {
	steps, _, _ := f.Plan()
	out := make(map[string][]string)
	for _, step := range steps {
		if actions := f.Workers[step.Worker].Ext.Actions; len(actions) != 0 {
			out[step.Worker] = append([]string(nil), actions...)
		}
	}
	return out
}

func advisory(where, feature string) Unsupported {
	return Unsupported{where, feature + " is read and validated but not enforced or executed by this build."}
}

func (l *loader) advise(where, feature string) {
	l.f.advisories = append(l.f.advisories, advisory(where, feature))
}

func (l *loader) collectAdvisories() {
	collect := func(where string, values map[string]any, keys ...string) {
		for _, key := range keys {
			if values[key] != nil {
				l.advise(where, key)
			}
		}
	}
	collect(manifest, l.f.Raw, "mcpServers", "secrets", "networkPolicy", "cloudProviders", "integrations")
	for _, name := range []string{"workerDefaults", "scorerDefaults"} {
		collect(manifest+" "+name, object(l.f.Raw[name]), "mcpServers", "secrets")
	}
	for _, kind := range []string{"worker", "automation", "scorer"} {
		for _, file := range l.paths(kind) {
			collect(file, l.docs[file].raw, "mcpServers", "secrets", "networkPolicy", "requiredRepos")
		}
	}
	sort.Slice(l.f.advisories, func(i, j int) bool {
		a, b := l.f.advisories[i], l.f.advisories[j]
		if a.Where != b.Where {
			return a.Where < b.Where
		}
		return a.Feature < b.Feature
	})
}
