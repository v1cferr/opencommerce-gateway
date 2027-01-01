package reviewui

import (
	"encoding/json"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testSheet() Sheet {
	return Sheet{ID: "sheet-1", Queries: []Query{
		{ID: "gpu", Request: "placa de vídeo até 3 mil", Rules: []string{"16 GB de memória"}, Items: []Item{
			{ID: "a", Title: "Placa A 16 GB", URL: "https://loja.example/a", Seller: "Loja Um", Facts: []Fact{{"Pix", "R$ 2.899,00"}}},
			{ID: "b", Title: "Placa B 8 GB", URL: "https://loja.example/b"},
		}},
		{ID: "list", Request: "lista do sorvetão", Items: []Item{
			{ID: "c", Need: "395 g de leite condensado", Title: "Leite condensado 395 g", URL: "https://mercado.example/c"},
		}},
		{ID: "none", Request: "algo que ninguém vende"},
	}}
}

func TestLoadAnswers(t *testing.T) {
	for name, tc := range map[string]struct {
		file string // "" is no file
		want string // part of the error
	}{
		"no file":         {"", ""},
		"same sheet":      {`{"sheet":"sheet-1","items":{"a":{"matches":"yes"}}}`, ""},
		"only the sheet":  {`{"sheet":"sheet-1"}`, ""},
		"another sheet":   {`{"sheet":"sheet-0","items":{}}`, "sheet-0"},
		"no sheet":        {`{}`, "sheet"},
		"cut short":       {`{"sheet":"sheet-1","items":{"a"`, "read"},
		"unknown item":    {`{"sheet":"sheet-1","items":{"z":{"matches":"yes"}}}`, `"z"`},
		"unknown query":   {`{"sheet":"sheet-1","queries":{"z":{"clear":"yes"}}}`, `"z"`},
		"another value":   {`{"sheet":"sheet-1","items":{"a":{"matches":"maybe"}}}`, `"maybe"`},
		"value of query":  {`{"sheet":"sheet-1","queries":{"gpu":{"missing_better":"perhaps"}}}`, `"perhaps"`},
		"value of buying": {`{"sheet":"sheet-1","items":{"a":{"matches":"","would_buy":"x"}}}`, `"x"`},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "answers.json")
			if tc.file != "" {
				if err := os.WriteFile(path, []byte(tc.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			a, err := LoadAnswers(path, testSheet())
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want) {
					t.Fatalf("error %v, want one with %s", err, tc.want)
				}
				return
			}
			if err != nil || a.Sheet != "sheet-1" || a.Items == nil || a.Queries == nil {
				t.Fatalf("%+v, %v", a, err)
			}
		})
	}
}

func TestProgress(t *testing.T) {
	s := testSheet()
	a := Answers{Items: map[string]ItemAnswer{}, Queries: map[string]QueryAnswer{}}
	// Three offers, and whether each of the three requests is clear.
	if done, of := a.Progress(s); done != 0 || of != 6 {
		t.Errorf("empty: %d of %d", done, of)
	}
	a.Items["a"] = ItemAnswer{Matches: Unsure}
	a.Items["b"] = ItemAnswer{WouldBuy: No, Note: "only the optional ones"}
	a.Queries["none"] = QueryAnswer{Clear: Yes}
	a.Queries["gpu"] = QueryAnswer{MissingBetter: No}
	if done, of := a.Progress(s); done != 2 || of != 6 {
		t.Errorf("%d of %d, want 2 of 6", done, of)
	}
}

func TestSaveIsPrivateAndLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "answers.json")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := Answers{Sheet: "sheet-1", Items: map[string]ItemAnswer{"a": {Matches: Yes, Note: "ção <b>"}}, Queries: map[string]QueryAnswer{}}
	if err := want.save(path); err != nil {
		t.Fatal(err)
	}
	got, err := LoadAnswers(path, testSheet())
	if err != nil || !maps.Equal(got.Items, want.Items) {
		t.Errorf("%+v, %v", got, err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 1 {
		t.Errorf("files left behind: %v", files)
	}

	// A failed save says so and keeps what was there.
	if err := want.save(filepath.Join(dir, "missing", "answers.json")); err == nil {
		t.Error("saved into a folder that does not exist")
	}
}

func TestMerge(t *testing.T) {
	q := testSheet().Queries[0]
	before := Answers{
		Sheet:   "sheet-1",
		Items:   map[string]ItemAnswer{"a": {Matches: Yes, WouldBuy: No, Note: "caro"}, "c": {Matches: No}},
		Queries: map[string]QueryAnswer{"gpu": {Clear: Yes}},
	}
	for name, tc := range map[string]struct {
		form  string
		item  ItemAnswer
		query QueryAnswer
	}{
		"change":       {"matches.a=no&was.matches.a=yes", ItemAnswer{No, No, "caro"}, QueryAnswer{Clear: Yes}},
		"clear":        {"matches.a=&was.matches.a=yes", ItemAnswer{"", No, "caro"}, QueryAnswer{Clear: Yes}},
		"clear all":    {"was.matches.a=yes&was.would_buy.a=no&note.a=&was.note.a=caro&was.clear=yes", ItemAnswer{}, QueryAnswer{}},
		"old page":     {"matches.a=&was.matches.a=&note.a=&was.note.a=", ItemAnswer{Yes, No, "caro"}, QueryAnswer{Clear: Yes}},
		"query":        {"missing_better=unsure&note=+vi+outra%0D%0Aloja+", ItemAnswer{Yes, No, "caro"}, QueryAnswer{Yes, Unsure, "vi outra\nloja"}},
		"other system": {"note.a=ca%FFro&was.note.a=caro", ItemAnswer{Yes, No, "ca\uFFFDro"}, QueryAnswer{Clear: Yes}},
	} {
		form, err := url.ParseQuery(tc.form)
		if err != nil {
			t.Fatal(err)
		}
		after, err := before.merge(q, form)
		if err != nil || after.Items["a"] != tc.item || after.Queries["gpu"] != tc.query || after.Items["c"].Matches != No {
			t.Errorf("%s: %+v, %v", name, after, err)
		}
		if _, ok := after.Items["a"]; !ok != (tc.item == ItemAnswer{}) {
			t.Errorf("%s: an empty answer was kept", name)
		}
		if _, ok := after.Items["b"]; ok {
			t.Errorf("%s: an offer nobody judged got an answer", name)
		}
	}
	if before.Items["a"].Matches != Yes || before.Queries["gpu"].Clear != Yes {
		t.Error("merge changed the answers it was given")
	}

	for name, form := range map[string]url.Values{
		"unknown item":          {"matches.z": {"yes"}},
		"item of another query": {"matches.c": {"yes"}},
		"unknown field":         {"rank.a": {"1"}},
		"unknown old field":     {"was.rank.a": {"1"}},
		"unknown value":         {"matches.a": {"maybe"}},
		"value of the query":    {"clear": {"YES"}},
		"said twice":            {"matches.a": {"yes", "no"}},
		"long note":             {"note.a": {strings.Repeat("ã", maxNote+1)}},
	} {
		if _, err := before.merge(q, form); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := before.merge(q, url.Values{"note.a": {strings.Repeat("ã", maxNote)}}); err != nil {
		t.Errorf("the longest note: %v", err)
	}
}

func TestSheetIsChecked(t *testing.T) {
	for name, s := range map[string]Sheet{
		"no id":             {Queries: testSheet().Queries},
		"no queries":        {ID: "s"},
		"query without id":  {ID: "s", Queries: []Query{{}}},
		"same query twice":  {ID: "s", Queries: []Query{{ID: "q"}, {ID: "q"}}},
		"item without id":   {ID: "s", Queries: []Query{{ID: "q", Items: []Item{{}}}}},
		"item in two lists": {ID: "s", Queries: []Query{{ID: "q", Items: []Item{{ID: "i"}}}, {ID: "r", Items: []Item{{ID: "i"}}}}},
	} {
		if s.check() == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := testSheet().check(); err != nil {
		t.Error(err)
	}
}

func TestContractNames(t *testing.T) {
	b, err := json.Marshal(struct {
		S Sheet
		A Answers
	}{testSheet(), Answers{Items: map[string]ItemAnswer{"a": {Yes, No, "n"}}, Queries: map[string]QueryAnswer{"q": {Yes, No, "n"}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"facts":[{"label":"Pix","value":`, `"matches":"yes","would_buy":"no","note":"n"`, `"clear":"yes","missing_better":"no","note":"n"`, `"need":`, `"updated":`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in %s", want, b)
		}
	}
}
