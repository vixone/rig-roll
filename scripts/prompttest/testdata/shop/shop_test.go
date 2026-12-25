package shop

import "testing"

func TestTotalAndExport(t *testing.T) {
	o := Order{ID: "A-1"}
	o.Add("lamp", 12.50, 2)
	if got := Money(o.Total()); got != "25.00" {
		t.Fatalf("total %s", got)
	}
	text, err := ExportCSV([]Order{o})
	if err != nil {
		t.Fatal(err)
	}
	back, err := ImportCSV(text)
	if err != nil || len(back) != 1 || back[0].Total() != o.Total() {
		t.Fatalf("import %+v, %v", back, err)
	}
	if len(Find(back, "lamp")) != 1 {
		t.Fatal("not found")
	}
}
