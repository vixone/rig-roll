package web

import (
	"encoding/json"
	"strings"
	"testing"
)

// The server sends each stage of the blueprint as fields, and the old line per
// stage no longer.
func TestTheStagesAreSentAsFields(t *testing.T) {
	e := start(t)
	id := e.create("Stages")
	_, b := e.do("GET", "/api/f/"+id, "", nil, nil)
	var v struct {
		StageList []StageView `json:"stageList"`
		Stages    []string    `json:"stages"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	if len(v.StageList) == 0 || v.StageList[0].Name == "" || v.StageList[0].Worker == "" || v.Stages != nil {
		t.Fatalf("stages: %s", b)
	}
}

// How work runs lists the stages from their fields. A server older than the
// page sends one line per stage: shown as it is, with nothing to change it.
func TestHowWorkRunsShowsBothShapesOfStages(t *testing.T) {
	src := pageScript(t)
	got := node(t, tagJS+fn(t, src, "setWork")+fn(t, src, "serverOf")+`
const S = { fid: 'lab~a' }, SET_HELP = '', memberLook = () => ({ color: 'red' }), leadFreeCard = () => null, sendPart = () => null;
const members = () => [{ name: 'builder', displayName: 'Builder' }], serverName = (id) => 'Server ' + id;
const stageForm = () => null, setPart = (title, text, ...body) => h('section', null, title, text, body);
const setRow = () => null, setSwitch = () => null, cfgText = () => null, cfgStep = () => null;
const show = (f) => {
  const page = String(setWork(f));
  return ['>Builder<', 'Gate: check', 'stage-remove-build', 'build (builder), gate check', 'Server lab runs an older rig-roll'].map((w) => page.includes(w)).join(',');
};
console.log(show({ stageList: [{ name: 'build', worker: 'builder', gates: 'check' }, { name: 'review', worker: 'builder', gates: '' }] }));
console.log(show({ stages: ['build (builder), gate check', 'review (reviewer)'] }));
`)
	want := "true,true,true,false,false\nfalse,false,false,true,true"
	if strings.TrimSpace(got) != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}
