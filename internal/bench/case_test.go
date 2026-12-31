package bench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const casesDir = "../../benchmarks/commercebench-br/cases"

func TestLoadRefusesCasesThatCannotFail(t *testing.T) {
	good, err := os.ReadFile(reference)
	if err != nil {
		t.Fatal(err)
	}
	for name, edit := range map[string][2]string{
		"a misspelled field":                   {"alerts: [below_target]", "alert: [below_target]"},
		"an alert that does not exist":         {"alerts: [below_target]", "alerts: [bellow_target]"},
		"a pick that is not on sale":           {"pick: www.loja-norte.example/p/1/", "pick: www.loja-norte.example/p/9/"},
		"a price that is not a price":          {`price: "279.00"`, `price: "279,00"`},
		"a price that lost its text":           {`price: "279.00"`, `price: 279.00`},
		"a real store in an invented market":   {`page: "www.loja-norte.example`, `page: "www.kabum.com.br`},
		"a criterion on an unknown scenario":   {"      - 279 + 15 of delivery\n", "      - 279 + 16 of delivery\n"},
		"a scenario that no criterion needs":   {"      - 279 + 15 of delivery\n", ""},
		"a ready case without a split":         {"split: development\n", ""},
		"an unknown version of the format":     {"commercebench/v1", "commercebench/v2"},
		"a domain that is not supported yet":   {"domain: goods", "domain: travel"},
		"a backlog case with expected answers": {"status: ready", "status: backlog"},
		"a key that is there twice":            {"domain: goods", "domain: goods\ndomain: goods"},
		"another id than the name of its file": {"id: OCB-BR-HW-001", "id: OCB-BR-HW-999"},
		"two scenarios with one name":          {`name: "279 + 30 of delivery"`, `name: "279 + 21 of delivery"`},
		"a store that is down and not there":   {"      - offers:\n", "      - down: [www.loja-nrote.example]\n        offers:\n"},
		"a pick that is sold out":              {"            price: \"279.00\"\n", "            price: \"279.00\"\n            sold_out: true\n"},
		"a pick whose store is down":           {"      - offers:\n", "      - down: [www.loja-norte.example]\n        offers:\n"},
		"more than one document":               {"scenarios:\n", "scenarios:\n---\n"},
	} {
		p := filepath.Join(t.TempDir(), filepath.Base(reference))
		bad := strings.Replace(string(good), edit[0], edit[1], 1)
		if bad == string(good) {
			t.Fatalf("%s: nothing was changed", name)
		}
		if err := os.WriteFile(p, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(p); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// Every case in the repository is valid, and those that are ready say how to
// tell success from failure.
func TestRepositoryCases(t *testing.T) {
	cases, err := LoadAll(casesDir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.IsSortedFunc(cases, func(a, b Case) int { return strings.Compare(a.ID, b.ID) }) {
		t.Error("cases are not in order")
	}
	if i := slices.IndexFunc(cases, func(c Case) bool { return c.ID == "OCB-BR-HW-001" }); i < 0 || !cases[i].Ready() || len(cases[i].Acceptance) < 8 {
		t.Errorf("the first case is not there, or not ready: %d", i)
	}
}

func TestCriteria(t *testing.T) {
	c := Case{Acceptance: []Criterion{
		{ID: "a", Scenarios: []string{"one", "two"}}, {ID: "b", Scenarios: []string{"two"}},
		{ID: "c", Needs: "human"}, {ID: "d", Scenarios: []string{"three"}},
	}}
	got := c.criteria([]Verdict{{Scenario: "one", Pass: true}, {Scenario: "one", Step: 2}, {Scenario: "two", Pass: true}})
	want := []string{"not met", "met", "needs human", "not measured"}
	for i, g := range got {
		if g.State != want[i] {
			t.Errorf("%s: %s, want %s", g.ID, g.State, want[i])
		}
	}
}
