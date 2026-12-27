package main

import (
	"flag"
	"fmt"
	"strings"

	"vito/internal/model"
	"vito/internal/spec"
)

// cmdCost prints the shopping list.
func cmdCost(args []string) error {
	fs := flag.NewFlagSet("cost", flag.ExitOnError)
	specPath := fs.String("spec", defaultSpec, "path to the vehicle spec YAML")
	which := pickFlags(fs)
	_ = fs.Parse(args)
	s, err := which.load(*specPath)
	if err != nil {
		return err
	}
	c := model.Cost(s)
	print := func(title string, kit bool, total float64) {
		fmt.Printf("\n%s\n", title)
		for _, l := range c.Lines {
			if l.Kit == kit && l.Price > 0 {
				fmt.Printf("  %-46s %4.0f %-7s %8.0f %s  %s\n", l.What, l.Qty, l.Unit, l.Price, c.Currency, l.Basis)
			}
		}
		fmt.Printf("  %-46s %12s %8.0f %s\n", "", "", total, c.Currency)
	}
	fmt.Printf("Prices checked %s\n", c.Checked)
	print("BUILDING MATERIALS", false, c.Build)
	print("EVERYTHING ELSE, ONE AT A TIME", true, c.Kit)
	fmt.Printf("\n%-48s %12s %8.0f %s\n", "BOTH TOGETHER", "", c.Total, c.Currency)
	if len(c.Unpriced) > 0 {
		fmt.Printf("\nNO PRICE YET, SO NOT IN THE TOTAL\n  %s\n", strings.Join(c.Unpriced, ", "))
	}
	return nil
}

// cmdLayouts compares every layout on the numbers a choice is made on.
func cmdLayouts(args []string) error {
	fs := flag.NewFlagSet("layouts", flag.ExitOnError)
	specPath := fs.String("spec", defaultSpec, "path to the vehicle spec YAML")
	_ = fs.Parse(args)
	st := openStore(*specPath, "")
	fmt.Printf("%-26s %9s %11s %11s %9s %9s\n", "", "build kg", "materials", "the rest", "too heavy", "blockers")
	for _, l := range append([]spec.Layout{{Label: "Original design"}}, st.List()...) {
		s, err := st.Load(l.Name, "")
		if err != nil {
			fmt.Printf("%-26s %v\n", l.Label, err)
			continue
		}
		c, blockers := model.Cost(s), 0
		for _, f := range model.Check(s) {
			if f.Severity == model.Blocker {
				blockers++
			}
		}
		name := l.Name
		if name == "" {
			name = "original"
		}
		fmt.Printf("%-26s %9.0f %11.0f %11.0f %9d %9d\n", name, model.Weigh(s).BuildKg, c.Build, c.Kit,
			model.StripPlan(s).OverLimit, blockers)
	}
	return nil
}
