package main

import (
	"fmt"
	"strings"
)

// plans is the part of plan_basket's result shown here.
type plans struct {
	Approval   string   `json:"approval"`
	Needs      []string `json:"needs"`
	Best       *plan    `json:"best"`
	Markets    []plan   `json:"markets"`
	IfApproved *plan    `json:"if_approved"`
	ToApprove  []struct {
		Need string `json:"need"`
		Why  string `json:"why"`
	} `json:"to_approve"`
	Offers  map[string]offer `json:"offers"`
	ToCheck []struct {
		Need   string `json:"need"`
		Offer  offer  `json:"offer"`
		Reason string `json:"reason"`
	} `json:"to_check"`
	Caveats    []string `json:"caveats"`
	Incomplete []string `json:"incomplete"`
}

type plan struct {
	Orders []struct {
		Market string `json:"market"`
		Lines  []struct {
			Picks []struct {
				ID    string `json:"id"`
				Price money  `json:"price"`
				Count int    `json:"count"`
			} `json:"picks"`
			Substitute string `json:"substitute"`
		} `json:"lines"`
		Items money `json:"items"`
	} `json:"orders"`
	Total    *money   `json:"total"`
	Problems []string `json:"problems"`
	Missing  []int    `json:"missing"`
}

// showPlans prints what a person needs to decide: the plan, why it may have no
// total, and what they are asked. An agent has to wait for the answer before it
// sets approved on a substitute.
func showPlans(p plans) {
	switch {
	case p.Best != nil:
		p.show("BEST PLAN", *p.Best)
	case len(p.Markets) == 0:
		fmt.Println("\nNo plan: no offer with a confirmed price, stock and size fills anything on the list.")
	default:
		for _, m := range p.Markets {
			p.show("WITHOUT A TOTAL", m)
		}
	}
	if p.IfApproved != nil {
		p.show("IF YOU AGREE TO ALL OF THE QUESTIONS", *p.IfApproved)
	}
	fmt.Println()
	for _, a := range p.ToApprove {
		fmt.Printf("ask   %s: would this do? %s\n", a.Need, a.Why)
	}
	for _, c := range p.ToCheck {
		fmt.Printf("check %s: %s (%s)\n      %s\n", c.Need, c.Offer.name(), c.Reason, c.Offer.URL)
	}
	if len(p.Incomplete) > 0 {
		fmt.Println("not fully searched for:", strings.Join(p.Incomplete, ", "))
	}
	for _, c := range p.Caveats {
		fmt.Println("note:", c)
	}
	fmt.Println(p.Approval)
}

func (p plans) show(title string, x plan) {
	fmt.Printf("\n%s\n", title)
	for _, o := range x.Orders {
		fmt.Printf("  %s\n", o.Market)
		for _, l := range o.Lines {
			for _, k := range l.Picks {
				fmt.Printf("    %d x %s at %s each\n", k.Count, p.Offers[k.ID].name(), k.Price)
			}
			if l.Substitute != "" {
				fmt.Printf("      instead of what was asked: %s\n", l.Substitute)
			}
		}
		fmt.Printf("    the items alone: %s\n", o.Items)
	}
	if x.Total != nil {
		fmt.Printf("  total with delivery and service: %s\n", *x.Total)
	}
	for _, why := range x.Problems {
		fmt.Printf("  no total: %s\n", why)
	}
	for _, n := range x.Missing {
		if n < len(p.Needs) {
			fmt.Printf("  missing: %s\n", p.Needs[n])
		}
	}
}
