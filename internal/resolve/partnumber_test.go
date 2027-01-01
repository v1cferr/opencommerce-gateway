package resolve

import (
	"testing"

	"github.com/v1cferr/opencommerce-gateway/internal/commerce"
)

func TestPartNumberConstraint(t *testing.T) {
	title := func(s string) commerce.Offer {
		f := commerce.Known(commerce.StatusVerified, s, "e1")
		return commerce.Offer{Title: &f}
	}
	field := func(s, mpn string) commerce.Offer {
		o := title(s)
		f := commerce.Known(commerce.StatusVerified, mpn, "e1")
		o.MPN = &f
		return o
	}
	for name, c := range map[string]struct {
		offer commerce.Offer
		mpn   string
		want  Verdict
	}{
		"same, in the title":         {title("Mouse Exemplo M3, Preto - AB01-04640100"), "AB01-04640100", Match},
		"regional suffix":            {title("Mouse Exemplo M3 (AB01-04640100-R3M1)"), "AB01-04640100", Match},
		"written without separators": {title("Mouse Exemplo M3 AB0104640100R3M"), "ab01-04640100", Match},
		"no separators, no region":   {title("Mouse Exemplo M3 AB0104640100"), "ab01-04640100", Match},
		// One more letter is another model: the 12400F is not the 12400.
		"goes on with letters":        {title("Processador Exemplo BX8071512400F"), "BX8071512400", Unverified},
		"goes on, in the field":       {field("Processador Exemplo", "BX8071512400F"), "BX8071512400", Unverified},
		"goes on with two letters":    {title("Processador Exemplo BX8071512600KF"), "BX8071512600", Unverified},
		"a longer region, and more":   {title("Mouse Exemplo M3 AB0104640100R3M1XX preto"), "AB01-04640100", Match},
		"goes on with a text":         {title("Processador Exemplo BX8071512400KF12GERACAO"), "BX8071512400", Unverified},
		"goes on here, not there":     {field("Processador BX8071512400", "BX8071512400F"), "BX8071512400", Match},
		"another number, longer":      {title("Mouse Exemplo M3 AB01-046401001"), "AB01-04640100", Unverified},
		"another colour":              {title("Mouse Exemplo M3 AB01-04640200"), "AB01-04640100", Unverified},
		"inside another code":         {title("Mouse Exemplo M3 XAB01-04640100"), "AB01-04640100", Unverified},
		"not stated":                  {title("Mouse Exemplo M3"), "AB01-04640100", Unverified},
		"no title":                    {commerce.Offer{}, "AB01-04640100", Unverified},
		"in the part number field":    {field("Mouse Exemplo M3", "AB01-04640100-R3M1"), "AB01-04640100", Match},
		"field names another product": {field("Mouse Exemplo M3", "AB01-04630100"), "AB01-04640100", Unverified},
		"asked region is not stated":  {title("Mouse Exemplo M3 AB01-04640100"), "AB01-04640100-R3M1", Unverified},
	} {
		if got := Check(c.offer, Constraints{MPN: c.mpn}); got.Verdict != c.want {
			t.Errorf("%s: %+v, want %s", name, got, c.want)
		}
	}
	for _, bad := range []string{"V3", "ABCDE", "-----", "AB01-04640100-AB01-04640100-AB01-04640100-AB01-04640100-AB01-0464"} {
		if (Constraints{MPN: bad}).Validate() == nil {
			t.Errorf("part number %q accepted", bad)
		}
	}
}

func TestNewOnlyConstraint(t *testing.T) {
	with := func(c commerce.Condition) commerce.Offer {
		f := commerce.Known(commerce.StatusVerified, c, "e1")
		return commerce.Offer{Condition: &f}
	}
	for want, o := range map[Verdict]commerce.Offer{Match: with(commerce.ConditionNew), Reject: with(commerce.ConditionUsed)} {
		if got := Check(o, Constraints{NewOnly: true}); got.Verdict != want {
			t.Errorf("%+v, want %s", got, want)
		}
	}
	disputed := func(cs ...commerce.Condition) commerce.Offer {
		f := commerce.Field[commerce.Condition]{Status: commerce.StatusConflicting}
		for _, c := range cs {
			f.Candidates = append(f.Candidates, commerce.Candidate[commerce.Condition]{Value: c, Evidence: []string{"e1"}})
		}
		return commerce.Offer{Condition: &f}
	}
	if got := Check(disputed(commerce.ConditionNew, commerce.ConditionUsed), Constraints{NewOnly: true}); got.Verdict != Unverified {
		t.Errorf("sources disagree: %+v", got)
	}
	if got := Check(disputed(commerce.ConditionRefurbished, commerce.ConditionUsed), Constraints{NewOnly: true}); got.Verdict != Reject {
		t.Errorf("none says new: %+v", got)
	}
	if got := Check(with(commerce.ConditionRefurbished), Constraints{NewOnly: true}); got.Verdict != Reject {
		t.Errorf("refurbished: %+v", got)
	}
	// Most shops state nothing about new products. The service says so in
	// the recommendation instead of hiding the offer.
	if got := Check(commerce.Offer{}, Constraints{NewOnly: true}); got.Verdict != Match {
		t.Errorf("not stated: %+v", got)
	}
}

// A Pix price that may fit is a reason to look, not to leave out.
func TestAPixPriceThatMayFitTheBudget(t *testing.T) {
	budget := brl(30000)
	list := commerce.Known(commerce.StatusVerified, brl(32000), "e1")
	for name, c := range map[string]struct {
		pix  commerce.Field[commerce.Money]
		want Verdict
	}{
		"inferred within": {commerce.Known(commerce.StatusInferred, brl(29000), "e1"), Unverified},
		"inferred above":  {commerce.Known(commerce.StatusInferred, brl(31000), "e1"), Reject},
		"one of two is within": {commerce.Field[commerce.Money]{Status: commerce.StatusConflicting, Candidates: []commerce.Candidate[commerce.Money]{
			{Value: brl(29000), Evidence: []string{"e1"}}, {Value: brl(30500), Evidence: []string{"e1"}}}}, Unverified},
		"unknown": {commerce.Unknown[commerce.Money](), Reject},
	} {
		if got := Check(commerce.Offer{ListPrice: list, PixPrice: c.pix}, Constraints{MaxPrice: &budget}); got.Verdict != c.want {
			t.Errorf("%s: %+v, want %s", name, got, c.want)
		}
	}
}

// Shops that sell cheaper by Pix publish that price alone.
func TestBudgetCountsThePixPrice(t *testing.T) {
	max := brl(30000)
	known := func(m int64) commerce.Field[commerce.Money] {
		return commerce.Known(commerce.StatusVerified, brl(m), "e1")
	}
	none := commerce.Unknown[commerce.Money]()
	for name, c := range map[string]struct {
		list, pix commerce.Field[commerce.Money]
		want      Verdict
	}{
		"only pix, within":       {none, known(29999), Match},
		"only pix, above":        {none, known(30001), Reject},
		"list above, pix within": {known(33000), known(29900), Match},
		"list above, no pix":     {known(33000), none, Reject},
		"nothing":                {none, none, Unverified},
	} {
		if got := Check(commerce.Offer{ListPrice: c.list, PixPrice: c.pix}, Constraints{MaxPrice: &max}); got.Verdict != c.want {
			t.Errorf("%s: %+v, want %s", name, got, c.want)
		}
	}
}
