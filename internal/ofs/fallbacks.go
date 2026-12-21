package ofs

import "strings"

// ModelFallback is one rule of x-rig-roll.modelFallbacks in factory.yaml:
// when Model, an Anthropic model with a usage limit of its own, reaches
// Percent of that limit, its members run on Fallback until the limit
// resets. Percent 0 means DefaultFallbackPercent.
type ModelFallback struct {
	Model    string
	Fallback string
	Percent  int
}

// DefaultFallbackPercent is the share of a model's limit at which its
// members move to the fallback unless a rule says otherwise.
const DefaultFallbackPercent = 95

// CheckFallback says in plain words what is wrong with a rule, or "".
// Only Anthropic sets a usage limit on one model, so only Anthropic models
// get a rule.
func CheckFallback(model, fallback string, percent int) string {
	prov, id, ok := strings.Cut(model, "/")
	switch {
	case !ok || prov == "" || id == "":
		return "Name the model as provider/id, for example anthropic/claude-fable-5-2."
	case prov != "anthropic":
		return "A fallback is only for Anthropic models: only Anthropic sets a usage limit on one model. " + model + " is not one."
	}
	if p, i, ok := strings.Cut(fallback, "/"); !ok || p == "" || i == "" {
		return "Name the fallback model as provider/id, for example anthropic/claude-opus-5-5."
	}
	if fallback == model {
		return "The fallback must be another model than " + model + "."
	}
	if percent < 0 || percent > 100 {
		return "The percent is from 1 to 100."
	}
	return ""
}

// loadFallbacks reads x-rig-roll.modelFallbacks.
func (l *loader) loadFallbacks(f *Factory) {
	v, ok := object(f.Raw["x-rig-roll"])["modelFallbacks"]
	if !ok {
		return
	}
	list, isList := v.([]any)
	if !isList {
		l.problem(manifest, "Set x-rig-roll.modelFallbacks to a list of rules, each with model, fallback and percent.")
		return
	}
	for _, x := range list {
		o := object(x)
		if o == nil {
			l.problem(manifest, "Each rule in x-rig-roll.modelFallbacks has model, fallback and percent.")
			continue
		}
		r := ModelFallback{Model: strings.TrimSpace(text(o["model"])), Fallback: strings.TrimSpace(text(o["fallback"]))}
		switch n := o["percent"].(type) {
		case nil:
		case int:
			r.Percent = n
		case float64:
			r.Percent = int(n)
		default:
			l.problem(manifest, "In x-rig-roll.modelFallbacks, percent is a number from 1 to 100.")
			continue
		}
		if why := CheckFallback(r.Model, r.Fallback, r.Percent); why != "" {
			l.problem(manifest, "In x-rig-roll.modelFallbacks: %s", why)
			continue
		}
		f.ModelFallbacks = append(f.ModelFallbacks, r)
	}
}
