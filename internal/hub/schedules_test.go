package hub

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"rigroll/internal/factory"
	"rigroll/internal/pirun/pitest"
)

// times are the schedules of a team, without what differs between two teams.
func times(f *factory.Factory) []string {
	var out []string
	for _, s := range f.Schedules() {
		out = append(out, fmt.Sprintf("%s|%s|%s|%s|%d|%d|%s|%v", s.Text, s.Kind, s.At, s.Zone, s.Every, s.Pause, s.Cron, s.Enabled))
	}
	sort.Strings(out)
	return out
}

func ptr[T any](v T) *T { return &v }

// A folder's cron automations come in as schedules that are switched off,
// and an export and import again gives the same schedules.
func TestCronAutomationsBecomeSchedulesAndComeBack(t *testing.T) {
	pitest.Use(t)
	src := filepath.Join(t.TempDir(), "team")
	if err := os.CopyFS(src, os.DirFS("../../templates/starter")); err != nil {
		t.Fatal(err)
	}
	auto := filepath.Join(src, "automations", "nightly", "automation.md")
	os.MkdirAll(filepath.Dir(auto), 0o755)
	os.WriteFile(auto, []byte("---\ntriggers:\n  - {provider: slack, event: message_dm}\n  - {provider: schedule, event: cron_fired, schedule: {cron: \"0 8 * * 1\"}}\n---\nSweep the repository.\n"), 0o644)

	h, err := New(Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.Close)
	made, err := h.Create(CreateRequest{Name: "One", Project: t.TempDir(), SpecDir: src})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(made.Notes, " "), "1 schedule came with the folder, switched off") {
		t.Fatalf("notes: %q", made.Notes)
	}
	one := h.Factory(made.ID)
	if got := times(one); !slices.Equal(got, []string{"Sweep the repository.|cron||UTC|0|0|0 8 * * 1|false"}) {
		t.Fatalf("imported: %q", got)
	}

	for _, in := range []factory.ScheduleChange{
		{Kind: ptr(factory.EveryDay), At: ptr("07:30"), Zone: ptr("Europe/Berlin")},
		{Kind: ptr(factory.Weekdays), At: ptr("18:00"), Zone: ptr("Asia/Tokyo")},
		{Kind: ptr(factory.EveryHours), Every: ptr(2), Zone: ptr("UTC")},
		{Kind: ptr(factory.AllTheTime), Pause: ptr(45), Zone: ptr("UTC")},
	} {
		in.Text = ptr("Find the offers\nand list the top 3")
		if _, err := one.AddSchedule(in); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(t.TempDir(), "out")
	if err := Export(one.Project, out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(out, "automations", "nightly", "automation.md"))
	if err != nil || strings.Contains(string(data), "cron_fired") || !strings.Contains(string(data), "message_dm") {
		t.Fatalf("the automation's other trigger: %v\n%s", err, data)
	}
	again, err := h.Create(CreateRequest{Name: "Two", Project: t.TempDir(), SpecDir: out})
	if err != nil {
		t.Fatal(err)
	}
	want := times(one)
	for i := range want { // they come back switched off
		want[i] = strings.TrimSuffix(want[i], "true")
		if strings.HasSuffix(want[i], "|") {
			want[i] += "false"
		}
	}
	got := times(h.Factory(again.ID))
	// A kind that does not use a cron line keeps none.
	if !slices.Equal(got, want) {
		t.Fatalf("after export and import:\n%q\nwant\n%q", got, want)
	}
}
