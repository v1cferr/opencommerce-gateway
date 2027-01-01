package commerce

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// SchemaVersion is the version of the JSON contract in api/schemas.
const SchemaVersion = "v1"

// Product is the canonical identity that entity resolution groups variants
// under. It holds no price: prices belong to offers.
type Product struct {
	SchemaVersion string        `json:"schema_version"`
	ID            string        `json:"id"`
	Title         string        `json:"title"`
	Brand         Field[string] `json:"brand"`
	Variants      []Variant     `json:"variants"`
	Evidence      []Evidence    `json:"evidence"`
}

// Validate checks evidence references, status rules, unique variant IDs and
// GTIN check digits.
func (p Product) Validate() error {
	var errs []error
	if p.SchemaVersion != SchemaVersion {
		errs = append(errs, fmt.Errorf("schema_version %q, want %q", p.SchemaVersion, SchemaVersion))
	}
	if p.ID == "" || strings.TrimSpace(p.Title) == "" {
		errs = append(errs, errors.New("id and title are required"))
	}
	if len(p.Variants) == 0 {
		errs = append(errs, errors.New("a product needs at least one variant"))
	}
	idx, err := indexEvidence(p.Evidence)
	errs = append(errs, err, validateField("brand", p.Brand, idx, nil))

	gtin := func(s string) error {
		if !ValidGTIN(s) {
			return fmt.Errorf("%q is not a valid GTIN", s)
		}
		return nil
	}
	seen := map[string]bool{}
	for i, v := range p.Variants {
		name := fmt.Sprintf("variants[%d]", i)
		if v.ID == "" || seen[v.ID] {
			errs = append(errs, fmt.Errorf("%s: id is empty or duplicated", name))
		}
		seen[v.ID] = true
		errs = append(errs,
			validateField(name+".gtin", v.GTIN, idx, gtin),
			validateField(name+".mpn", v.MPN, idx, nil),
		)
		for k, f := range v.Attributes {
			errs = append(errs, validateField(name+".attributes."+k, f, idx, nil))
		}
	}
	return errors.Join(errs...)
}

// Variant is one purchasable configuration (color, capacity, voltage...).
type Variant struct {
	ID         string                   `json:"id"`
	GTIN       Field[string]            `json:"gtin"`
	MPN        Field[string]            `json:"mpn"`
	Attributes map[string]Field[string] `json:"attributes,omitempty"`
}

// MaxWarrantyMonths bounds a plausible warranty.
const MaxWarrantyMonths = 600

// Merchant sells offers. Domain identifies its storefront.
type Merchant struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Domain string `json:"domain"`
}

// StockState is what the merchant reports, never a guess.
type StockState string

const (
	StockInStock    StockState = "in_stock"
	StockLimited    StockState = "limited"
	StockOutOfStock StockState = "out_of_stock"
	StockPreorder   StockState = "preorder"
)

// Condition is the state of the item, as the source states it.
type Condition string

const (
	ConditionNew         Condition = "new"
	ConditionUsed        Condition = "used"
	ConditionRefurbished Condition = "refurbished"
)

func (c Condition) validate() error {
	switch c {
	case ConditionNew, ConditionUsed, ConditionRefurbished:
		return nil
	}
	return fmt.Errorf("condition %q is not supported", c)
}

// InstallmentPlan is "N x R$ X" as advertised. Total can differ from the
// cash price when the plan has interest.
type InstallmentPlan struct {
	Count        int   `json:"count"`
	Installment  Money `json:"installment"`
	Total        Money `json:"total"`
	InterestFree bool  `json:"interest_free"`
}

// DayRange is a delivery estimate in business days, as quoted.
type DayRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

// ShippingQuote is a delivery quote for one destination CEP.
type ShippingQuote struct {
	DestinationCEP CEP             `json:"destination_cep"`
	Service        string          `json:"service"`
	Cost           Field[Money]    `json:"cost"`
	DeliveryDays   Field[DayRange] `json:"delivery_days"`
}

// Offer is one merchant selling one variant, as observed at ObservedAt.
// Every observed field points at Evidence attached to the offer.
type Offer struct {
	SchemaVersion string   `json:"schema_version"`
	ID            string   `json:"id"`
	VariantID     string   `json:"variant_id"`
	Merchant      Merchant `json:"merchant"`
	URL           string   `json:"url"`
	// Title is the product name as the source states it: third-party text
	// for display, never used to identify the item. Absent when the
	// source gives none.
	Title *Field[string] `json:"title,omitempty"`
	// MPN is the manufacturer's part number, Condition whether the item is
	// new, WarrantyMonths the warranty. Absent when the source is silent.
	MPN *Field[string] `json:"mpn,omitempty"`
	// Brand is who makes the item, and SKU the store's own code for it: it
	// means nothing in another store.
	Brand          *Field[string]    `json:"brand,omitempty"`
	SKU            *Field[string]    `json:"sku,omitempty"`
	Condition      *Field[Condition] `json:"condition,omitempty"`
	WarrantyMonths *Field[int]       `json:"warranty_months,omitempty"`

	ObservedAt   time.Time              `json:"observed_at"`
	ListPrice    Field[Money]           `json:"list_price"`
	PixPrice     Field[Money]           `json:"pix_price"`
	Installments Field[InstallmentPlan] `json:"installments"`
	Stock        Field[StockState]      `json:"stock"`
	Shipping     []ShippingQuote        `json:"shipping,omitempty"`
	// Overruled has what another source states of a field and a clearly newer
	// observation does not confirm. Absent when no source disagrees.
	Overruled *Overruled `json:"overruled,omitempty"`
	Evidence  []Evidence `json:"evidence"`
}

// Overruled are the older values of sources that disagree with an offer.
type Overruled struct {
	ListPrice    []Older[Money]           `json:"list_price,omitempty"`
	PixPrice     []Older[Money]           `json:"pix_price,omitempty"`
	Installments []Older[InstallmentPlan] `json:"installments,omitempty"`
	Stock        []Older[StockState]      `json:"stock,omitempty"`
}

// Older is a value and when it was seen.
type Older[T any] struct {
	Value      T         `json:"value"`
	ObservedAt time.Time `json:"observed_at"`
	Evidence   []string  `json:"evidence"`
}

func validateOlder[T any](name string, older []Older[T], idx evidenceIndex, check func(T) error) error {
	var errs []error
	for _, x := range older {
		f := Known(StatusVerified, x.Value, x.Evidence...)
		if x.ObservedAt.IsZero() {
			errs = append(errs, fmt.Errorf("overruled.%s: observed_at is required", name))
		}
		errs = append(errs, validateField("overruled."+name, f, idx, check))
	}
	return errors.Join(errs...)
}

// Validate checks the invariants JSON Schema cannot express: evidence
// references, status rules, money currencies, installment arithmetic.
func (o Offer) Validate() error {
	var errs []error
	if o.SchemaVersion != SchemaVersion {
		errs = append(errs, fmt.Errorf("schema_version %q, want %q", o.SchemaVersion, SchemaVersion))
	}
	if o.ID == "" || o.VariantID == "" || o.Merchant.ID == "" {
		errs = append(errs, errors.New("id, variant_id and merchant.id are required"))
	}
	if o.ObservedAt.IsZero() {
		errs = append(errs, errors.New("observed_at is required"))
	}

	idx, err := indexEvidence(o.Evidence)
	errs = append(errs, err)

	money := func(m Money) error { return m.Validate() }
	for _, t := range []struct {
		name string
		f    *Field[string]
	}{{"title", o.Title}, {"mpn", o.MPN}, {"brand", o.Brand}, {"sku", o.SKU}} {
		if t.f == nil {
			continue
		}
		errs = append(errs, validateField(t.name, *t.f, idx, func(s string) error {
			if strings.TrimSpace(s) == "" {
				return errors.New("empty")
			}
			return nil
		}))
	}
	if o.Condition != nil {
		errs = append(errs, validateField("condition", *o.Condition, idx, Condition.validate))
	}
	if o.WarrantyMonths != nil {
		errs = append(errs, validateField("warranty_months", *o.WarrantyMonths, idx, func(n int) error {
			if n < 1 || n > MaxWarrantyMonths {
				return fmt.Errorf("%d is outside 1..%d", n, MaxWarrantyMonths)
			}
			return nil
		}))
	}
	errs = append(errs,
		validateField("list_price", o.ListPrice, idx, money),
		validateField("pix_price", o.PixPrice, idx, money),
		validateField("installments", o.Installments, idx, InstallmentPlan.validate),
		validateField("stock", o.Stock, idx, StockState.validate),
	)
	if x := o.Overruled; x != nil {
		errs = append(errs,
			validateOlder("list_price", x.ListPrice, idx, money),
			validateOlder("pix_price", x.PixPrice, idx, money),
			validateOlder("installments", x.Installments, idx, InstallmentPlan.validate),
			validateOlder("stock", x.Stock, idx, StockState.validate),
		)
	}
	for i, s := range o.Shipping {
		name := fmt.Sprintf("shipping[%d]", i)
		if err := s.DestinationCEP.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		}
		errs = append(errs,
			validateField(name+".cost", s.Cost, idx, money),
			validateField(name+".delivery_days", s.DeliveryDays, idx, DayRange.validate),
		)
	}
	return errors.Join(errs...)
}

func indexEvidence(evidence []Evidence) (evidenceIndex, error) {
	var errs []error
	idx := evidenceIndex{}
	for _, e := range evidence {
		if err := e.validate(); err != nil {
			errs = append(errs, fmt.Errorf("evidence %q: %w", e.ID, err))
		}
		if _, dup := idx[e.ID]; dup {
			errs = append(errs, fmt.Errorf("evidence %q is duplicated", e.ID))
		}
		idx[e.ID] = e
	}
	return idx, errors.Join(errs...)
}

func (s StockState) validate() error {
	switch s {
	case StockInStock, StockLimited, StockOutOfStock, StockPreorder:
		return nil
	}
	return fmt.Errorf("stock state %q is not supported", s)
}

// validate checks the advertised installment matches the total: the
// installments may differ from an exact split by under one centavo each.
func (p InstallmentPlan) validate() error {
	if p.Count < 1 || p.Count > 48 {
		return fmt.Errorf("installment count %d is outside 1..48", p.Count)
	}
	if err := errors.Join(p.Installment.Validate(), p.Total.Validate()); err != nil {
		return err
	}
	sum, err := p.Installment.Mul(int64(p.Count))
	if err != nil {
		return err
	}
	diff, err := sum.Sub(p.Total)
	if err != nil {
		return err
	}
	if d := diff.AmountMinor; d <= -int64(p.Count) || d >= int64(p.Count) {
		return fmt.Errorf("%d x %s does not add up to %s", p.Count, p.Installment, p.Total)
	}
	return nil
}

func (r DayRange) validate() error {
	if r.Min < 0 || r.Max < r.Min {
		return fmt.Errorf("delivery days %d..%d are not a valid range", r.Min, r.Max)
	}
	return nil
}

// CEP is a Brazilian postal code stored as 8 digits, without the hyphen.
type CEP string

// ParseCEP accepts "01001-000" or "01001000".
func ParseCEP(s string) (CEP, error) {
	c := CEP(strings.Replace(strings.TrimSpace(s), "-", "", 1))
	return c, c.Validate()
}

// Masked is the CEP without what narrows it down to a street.
func (c CEP) Masked() string {
	if c.Validate() != nil {
		return ""
	}
	return string(c[:5]) + "-***"
}

// Validate checks the CEP has exactly 8 digits.
func (c CEP) Validate() error {
	if len(c) != 8 || !isDigits(string(c)) {
		return fmt.Errorf("CEP %q must have 8 digits", string(c))
	}
	return nil
}

// ValidGTIN reports whether s is a GTIN-8, -12, -13 or -14 with a correct
// check digit (GS1 mod-10) that identifies a product globally. All-zero
// placeholders and the ranges GS1 reserves for use inside one company or
// region (in-store labels, variable weight) are refused: the same number
// means unrelated products in different shops.
func ValidGTIN(s string) bool {
	switch len(s) {
	case 8, 12, 13, 14:
	default:
		return false
	}
	if !isDigits(s) {
		return false
	}
	sum := 0
	for i := len(s) - 2; i >= 0; i-- {
		d := int(s[i] - '0')
		if (len(s)-2-i)%2 == 0 {
			d *= 3
		}
		sum += d
	}
	return (10-sum%10)%10 == int(s[len(s)-1]-'0') && !restrictedGTIN(s)
}

// restrictedGTIN reports whether the digits s fall in a GS1 restricted
// circulation range. Shorter GTINs are compared in their 14-digit form.
func restrictedGTIN(s string) bool {
	s = strings.Repeat("0", 14-len(s)) + s
	if strings.HasPrefix(s, "000000") { // a GTIN-8, or all zeros
		return s[6] == '0' || s[6] == '2'
	}
	prefix := s[1:4] // the GS1 prefix, after the packaging indicator
	return prefix[0] == '2' || strings.HasPrefix(prefix, "02") || strings.HasPrefix(prefix, "04")
}
