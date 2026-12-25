package ofs

// Cron automations, which rig-roll makes schedules of: read from a folder,
// carried through a conversion, and written back by an export.

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Cron is one cron time of an automation. Zone, Kind, At, Every and Pause
// are what rig-roll wrote itself (x-rig-roll); they are empty in a folder of
// another maker, whose cron is read as UTC.
type Cron struct {
	Automation string
	Text       string // the automation's prompt
	Line       string
	Zone       string
	Kind       string
	At         string
	Every      int // hours
	Pause      int // minutes
}

func cronsOf(file string, d document) []Cron {
	var out []Cron
	for _, trigger := range array(d.raw["triggers"]) {
		t := object(trigger)
		s := object(t["schedule"])
		if text(t["provider"]) != "schedule" || text(s["cron"]) == "" {
			continue
		}
		own := object(s[ownKey])
		number := func(v any) int { n, _ := strconv.Atoi(fmt.Sprint(v)); return n }
		out = append(out, Cron{Automation: path.Base(path.Dir(file)), Text: strings.TrimSpace(d.body), Line: text(s["cron"]),
			Zone: text(own["zone"]), Kind: text(own["kind"]), At: text(own["at"]), Every: number(own["every"]), Pause: number(own["pause"])})
	}
	return out
}

// cronPattern is the pattern of the spec's cron field.
var cronPattern = regexp.MustCompile(`^\s*(@(annually|yearly|monthly|weekly|daily|midnight|hourly)|@every\s+\S+|(\S+\s+){4}\S+)\s*$`)

// automations carries the cron times of the source's automations into a
// converted folder, with their prompts; the rest of an automation is left out.
func (im *importer) automations(files map[string][]byte) {
	entries, err := fs.ReadDir(im.root.FS(), "automations")
	if err != nil {
		return
	}
	for _, e := range entries {
		file := path.Join("automations", e.Name(), "automation.md")
		data, err := importRead(im.root, file)
		if err != nil {
			continue
		}
		front, body, err := splitFrontMatter(data)
		if err != nil || strings.TrimSpace(body) == "" {
			continue
		}
		list := &yaml.Node{Kind: yaml.SequenceNode}
		all := items(get(front, "triggers"))
		for i, t := range all {
			provider, _ := scalar(get(t, "provider"))
			event, _ := scalar(get(t, "event"))
			schedule := get(t, "schedule")
			line, _ := scalar(get(schedule, "cron"))
			if provider != "schedule" || event != "cron_fired" || !cronPattern.MatchString(line) {
				continue
			}
			s := &yaml.Node{Kind: yaml.MappingNode}
			name, _ := scalar(get(schedule, "name"))
			if strings.TrimSpace(name) == "" {
				name = fmt.Sprintf("time-%d", i+1)
			}
			put(s, "name", str(name))
			put(s, "cron", str(line))
			if own := im.own(file, get(schedule, ownKey)); own != nil {
				put(s, ownKey, own)
			}
			m := &yaml.Node{Kind: yaml.MappingNode}
			put(m, "provider", str(provider))
			put(m, "event", str(event))
			put(m, "schedule", s)
			list.Content = append(list.Content, m)
		}
		if len(list.Content) == 0 {
			continue
		}
		out := &yaml.Node{Kind: yaml.MappingNode}
		put(out, "enabled", &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: "false"})
		put(out, "triggers", list)
		fm, err := marshal(out)
		if err != nil {
			continue
		}
		files[file] = []byte("---\n" + string(fm) + "---\n" + body)
		im.used[file] = true
		rest := len(list.Content) < len(all)
		for _, kv := range pairs(front) {
			rest = rest || kv.key != "triggers" && kv.key != "enabled"
		}
		if rest {
			im.drop("Automation %q: only its cron times and its prompt were kept.", e.Name())
		}
	}
}

type cronFront struct {
	Enabled  bool          `yaml:"enabled"`
	Triggers []cronTrigger `yaml:"triggers"`
}

type cronTrigger struct {
	Provider string `yaml:"provider"`
	Event    string `yaml:"event"`
	Schedule struct {
		Name string  `yaml:"name"`
		Cron string  `yaml:"cron"`
		Own  cronOwn `yaml:"x-rig-roll"`
	} `yaml:"schedule"`
}

type cronOwn struct {
	Zone  string `yaml:"zone,omitempty"`
	Kind  string `yaml:"kind,omitempty"`
	At    string `yaml:"at,omitempty"`
	Every int    `yaml:"every,omitempty"`
	Pause int    `yaml:"pause,omitempty"`
}

// WriteCrons puts crons into the folder dir in place of its schedule
// triggers, each as an automation of its own, switched off. Other triggers
// stay. The folder must still load afterwards.
func WriteCrons(dir string, crons []Cron) error {
	old, err := filepath.Glob(filepath.Join(dir, "automations", "*", "automation.md"))
	if err != nil {
		return err
	}
	for _, file := range old {
		if err := dropSchedules(file); err != nil {
			return err
		}
	}
	for _, c := range crons {
		name := c.Automation
		for n := 2; ; n++ {
			if _, err := os.Lstat(filepath.Join(dir, "automations", name)); os.IsNotExist(err) {
				break
			}
			name = fmt.Sprintf("%s-%d", c.Automation, n)
		}
		t := cronTrigger{Provider: "schedule", Event: "cron_fired"}
		t.Schedule.Name, t.Schedule.Cron = name, c.Line
		t.Schedule.Own = cronOwn{c.Zone, c.Kind, c.At, c.Every, c.Pause}
		fm, err := yaml.Marshal(cronFront{Triggers: []cronTrigger{t}})
		if err != nil {
			return err
		}
		folder := filepath.Join(dir, "automations", name)
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(folder, "automation.md"), []byte("---\n"+string(fm)+"---\n"+c.Text+"\n"), 0o600); err != nil {
			return err
		}
	}
	if _, err := Load(dir); err != nil {
		return fmt.Errorf("The exported folder with its schedules does not pass the checks: %w", err)
	}
	return nil
}

// dropSchedules takes the schedule triggers out of one automation, and the
// automation away when nothing else starts it.
func dropSchedules(file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	front, body, err := splitFrontMatter(data)
	if err != nil {
		return nil // Load says what is wrong with it
	}
	list := get(front, "triggers")
	var keep []*yaml.Node
	for _, t := range items(list) {
		if provider, _ := scalar(get(t, "provider")); provider != "schedule" {
			keep = append(keep, t)
		}
	}
	switch {
	case len(keep) == len(items(list)):
		return nil
	case len(keep) == 0:
		if err := os.Remove(file); err != nil {
			return err
		}
		os.Remove(filepath.Dir(file)) // stays when it holds other files
		return nil
	}
	list.Content = keep
	fm, err := marshal(front)
	if err != nil {
		return err
	}
	return os.WriteFile(file, []byte("---\n"+string(fm)+"---\n"+body), 0o600)
}
