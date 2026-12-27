// Command vito builds, inspects and exports the Vito conversion model.
//
//	vito                       open the planner in the browser
//	vito serve                 the same without opening the browser
//	vito export                write .dae / .obj / .stl
//	vito info                  print the numbers you plan against
//	vito calibrate             print the tape-measure checklist
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	iofs "io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"vito"
	"vito/internal/export"
	"vito/internal/model"
	"vito/internal/server"
	"vito/internal/spec"
	"vito/internal/store"
)

const defaultSpec = "spec/vito_w447_l2_tourer_4x4.yaml"

func main() {
	// Started by a double click there are no arguments, and what the person
	// wants is the planner.
	if len(os.Args) < 2 {
		if err := cmdServe([]string{"-open"}); err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		return
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = cmdServe(os.Args[2:])
	case "export":
		err = cmdExport(os.Args[2:])
	case "info":
		err = cmdInfo(os.Args[2:])
	case "calibrate":
		err = cmdCalibrate(os.Args[2:])
	case "check":
		err = cmdCheck(os.Args[2:])
	case "weight":
		err = cmdWeight(os.Args[2:])
	case "strip":
		err = cmdStrip(os.Args[2:])
	case "cost":
		err = cmdCost(os.Args[2:])
	case "layouts":
		err = cmdLayouts(os.Args[2:])
	case "-h", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `vito — Mercedes Vito W447 conversion planner

  vito                              open the planner in the browser
  vito serve      [-addr 127.0.0.1:8080] [-open] [-web DIR] [-data DIR]
  vito layouts                      every layout side by side: weight, cost, problems
  vito check                        validate modules against the van
  vito weight                       what it weighs and where it sits
  vito cost                         the shopping list, priced
  vito strip                        the STK strip-out, lift by lift, alone
  vito info                         key dimensions and clearances
  vito export     [-out export] [-formats dae,obj,stl] [-solid-only]
  vito calibrate                    what to go and measure

Every command takes -spec FILE, and those about a build take -layout NAME
(light, cheapest, or one you saved; empty is the original design).

All dimensions are millimetres. Coordinates: X rearward from the front axle,
Y right of centreline, Z up from ground level.
`)
}

// pick is which build a command is about.
type pick struct{ variant, layout *string }

func pickFlags(fs *flag.FlagSet) pick {
	return pick{
		variant: fs.String("variant", "", "which skeleton: leave empty for the spec's own `variants.active`"),
		layout:  fs.String("layout", "", "which layout: empty for the original design"),
	}
}

func (p pick) load(specPath string) (*spec.Spec, error) {
	return openStore(specPath, "").Load(*p.layout, *p.variant)
}

func loadSpec(path string) (*spec.Spec, error) { return openStore(path, "").Load("", "") }

// assets is the source folder when the program is run inside it, so an edited
// file shows up without rebuilding, and the copy inside the program otherwise.
func assets() iofs.FS {
	if _, err := os.Stat(defaultSpec); err == nil {
		return os.DirFS(".")
	}
	return vito.Assets
}

// openStore finds the van. The default spec path means "the shipped one",
// wherever that turns out to be.
func openStore(specPath, dataDir string) *store.Store {
	if specPath == defaultSpec {
		specPath = ""
	}
	if dataDir == "" {
		dataDir = store.DefaultUserDir()
	}
	return &store.Store{SpecPath: specPath, Assets: assets(), UserDir: dataDir}
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	specPath := fs.String("spec", defaultSpec, "path to the vehicle spec YAML")
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	webDir := fs.String("web", "", "directory holding the viewer assets, instead of the built-in ones")
	dataDir := fs.String("data", "", "where your own layouts are saved (default ~/VitoPlanner)")
	open := fs.Bool("open", false, "open the browser")
	_ = fs.Parse(args)

	st := openStore(*specPath, *dataDir)
	// Fail fast on a broken spec rather than showing an error page on first load.
	if _, err := st.Load("", ""); err != nil {
		return err
	}
	var web iofs.FS
	if *webDir != "" {
		web = os.DirFS(*webDir)
	} else {
		var err error
		if web, err = iofs.Sub(assets(), "web"); err != nil {
			return err
		}
	}
	c := server.Config{Addr: *addr, Web: web, Store: st}
	if *open {
		c.Ready = openBrowser
	}
	err := server.Serve(c)
	if *open && errors.Is(err, syscall.EADDRINUSE) {
		// Something else has the usual port. Any free one will do.
		c.Addr = "127.0.0.1:0"
		err = server.Serve(c)
	}
	return err
}

func cmdExport(args []string) error {
	fs := flag.NewFlagSet("export", flag.ExitOnError)
	specPath := fs.String("spec", defaultSpec, "path to the vehicle spec YAML")
	outDir := fs.String("out", "export", "output directory")
	formats := fs.String("formats", "dae,obj,stl", "comma-separated: dae, obj, stl")
	solidOnly := fs.Bool("solid-only", false, "STL: export only opaque parts (skip envelopes and ghosts)")
	which := pickFlags(fs)
	_ = fs.Parse(args)

	s, err := which.load(*specPath)
	if err != nil {
		return err
	}
	m := model.Build(s)
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		return err
	}

	base := strings.TrimSuffix(filepath.Base(*specPath), filepath.Ext(*specPath))
	if s.LayoutName != "" {
		base += "_" + s.LayoutName
	}
	stamp := time.Now().UTC().Format(time.RFC3339)
	want := map[string]bool{}
	for _, fmtName := range strings.Split(*formats, ",") {
		want[strings.TrimSpace(strings.ToLower(fmtName))] = true
	}

	written := []string{}

	if want["dae"] {
		p := filepath.Join(*outDir, base+".dae")
		if err := writeFile(p, func(f *os.File) error { return export.DAE(f, m, stamp) }); err != nil {
			return err
		}
		written = append(written, p)
	}

	if want["obj"] {
		objPath := filepath.Join(*outDir, base+".obj")
		mtlPath := filepath.Join(*outDir, base+".mtl")
		objF, err := os.Create(objPath)
		if err != nil {
			return err
		}
		mtlF, err := os.Create(mtlPath)
		if err != nil {
			objF.Close()
			return err
		}
		ow, mw := bufio.NewWriter(objF), bufio.NewWriter(mtlF)
		err = export.OBJ(ow, mw, m, filepath.Base(mtlPath), stamp)
		ow.Flush()
		mw.Flush()
		objF.Close()
		mtlF.Close()
		if err != nil {
			return err
		}
		written = append(written, objPath, mtlPath)
	}

	if want["stl"] {
		parts := m.Parts
		if *solidOnly {
			parts = nil
			for _, p := range m.Parts {
				if p.Opacity >= 0.99 && p.Visible {
					parts = append(parts, p)
				}
			}
		}
		p := filepath.Join(*outDir, base+".stl")
		if err := writeFile(p, func(f *os.File) error { return export.STL(f, parts) }); err != nil {
			return err
		}
		written = append(written, p)
	}

	if len(written) == 0 {
		return fmt.Errorf("no known formats in %q (want dae, obj, stl)", *formats)
	}
	for _, p := range written {
		st, err := os.Stat(p)
		if err != nil {
			return err
		}
		fmt.Printf("wrote %-46s %7.1f kB\n", p, float64(st.Size())/1024)
	}
	fmt.Printf("\nImport the .dae first — it keeps part names, groups and colours.\n")
	return nil
}

func writeFile(path string, fn func(*os.File) error) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := fn(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func cmdInfo(args []string) error {
	fs := flag.NewFlagSet("info", flag.ExitOnError)
	specPath := fs.String("spec", defaultSpec, "path to the vehicle spec YAML")
	which := pickFlags(fs)
	_ = fs.Parse(args)

	s, err := which.load(*specPath)
	if err != nil {
		return err
	}
	m := model.Build(s)
	mt := m.Metrics
	meta := s.Meta

	fmt.Printf("%s %s %s (%s), %s\n", meta.Model, meta.Variant, meta.LengthVariant, meta.LengthVariantName, meta.Drivetrain)
	fmt.Printf("spec: %s\n\n", s.SourcePath)

	fmt.Println("BUILD ENVELOPE (behind row 2)")
	row("  length", mt.BuildLength, "row 2 seatback to rear door inner face")
	row("  width between arches", mt.BuildWidthAtArches, "hard limit below the arch tops")
	row("  width max", mt.BuildWidthMax, "at the widest point, above the arches")
	row("  width at rear doors", mt.BuildWidthAtRear, "the body tapers — this is the narrow end")
	row("  height", mt.BuildHeight, "floor surface to headlining")
	row("  arch top above floor", mt.ArchTopAboveFloor, "at the apex only; the arch is a dome")
	row("  longest flat run", mt.LongestFlatRun, "full-width floor clear of the arches")
	fmt.Printf("  %-26s %8.2f m²\n", "floor area", mt.FloorAreaM2)
	fmt.Printf("  %-26s %8.2f m³\n", "free volume", mt.BuildVolumeM3)
	if mt.UnderRow2VolumeL > 0 {
		fmt.Printf("  %-26s %8.0f L   %s\n", "under the row 2 bench", mt.UnderRow2VolumeL,
			"extra usable volume, often the cheapest in the van")
	}

	if mt.TailgateCoverMM > 0 {
		fmt.Printf("  %-26s %8.0f mm  %s\n", "tailgate covers", mt.TailgateCoverMM,
			"how far the open door reaches behind the rear face")
	}

	// A build that cannot come back out is not a reversible build, and the only
	// honest way to know is to measure the assembled carcass against the hole.
	if f := mt.FixtureSize; f[0] > 0 {
		rd := s.Apertures.RearDoors
		fmt.Println("\nGETTING IT BACK OUT (drawers, bed and crate removed first)")
		fmt.Printf("  %-26s %8.0f mm  %s\n", "carcass length", f[0], "goes through lengthways")
		fmt.Printf("  %-26s %8.0f mm  %s\n", "carcass width", f[1],
			fmt.Sprintf("against a %.0f opening — %.0f to spare", rd.Width.Value, rd.Width.Value-f[1]))
		fmt.Printf("  %-26s %8.0f mm  %s\n", "carcass height", f[2],
			fmt.Sprintf("against a %.0f opening", rd.Height.Value))
	}

	fmt.Println("\nWHEEL ARCH PROFILE (it is a dome, not a box)")
	wa := s.WheelArches
	for _, dx := range []float64{0, 100, 200, 300, 400} {
		h := wa.HeightAt(wa.CentreX.Value + dx)
		fmt.Printf("  %-26s %8.0f mm\n", fmt.Sprintf("%.0fmm from the apex", dx), h)
	}

	fmt.Println("\nHEIGHTS FROM GROUND")
	row("  floor surface", mt.FloorHeightGround, "your loading sill and step-up")
	row("  headlining", mt.FloorHeightGround+mt.BuildHeight, "")

	fmt.Println("\nKEEP CLEAR")
	fmt.Printf("  %-26s X %.0f to %.0f mm\n", "sliding door opening",
		mt.SlidingDoorClearX[0], mt.SlidingDoorClearX[1])
	row("  rear door opening width", s.Apertures.RearDoors.Width.Value, "widest thing you can carry in")
	row("  rear door opening height", s.Apertures.RearDoors.Height.Value, "")
	for _, p := range s.Pillars.Items {
		fmt.Printf("  %-26s X %.0f to %.0f mm\n", p.Name+" pillar", p.X[0], p.X[1])
	}

	if len(s.Modules) > 0 {
		fmt.Printf("\nMODULES (%d)\n", len(s.Modules))
		for _, mod := range s.Modules {
			fmt.Printf("  %-20s X %.0f..%.0f  Y %.0f..%.0f  Z %.0f..%.0f (from floor)\n",
				mod.Name, mod.X[0], mod.X[1], mod.Y[0], mod.Y[1], mod.ZFromFloor[0], mod.ZFromFloor[1])
		}
		fmt.Println("  Run `vito check` to validate them against the van.")
	} else {
		fmt.Println("\nMODULES\n  none yet — add them under `modules:` in the spec")
	}

	printConfidence(s, mt.TotalDims)
	return nil
}

func printConfidence(s *spec.Spec, total int) {
	c := s.Counts()
	fmt.Printf("\nCONFIDENCE  %d measured, %d published, %d derived, %d estimated (of %d)\n",
		c[spec.Measured], c[spec.Published], c[spec.Derived], c[spec.Estimated], total)
	if c[spec.Estimated] > 0 {
		fmt.Printf("Run `vito calibrate` before you cut anything.\n")
	}
}

// cmdStrip prints the strip-out as the job it actually is: a list of things one
// person has to pick up, in the order the day forces, with the ones that are
// too heavy called out. The van goes back to stock every two years and nobody
// is coming to help.
func cmdStrip(args []string) error {
	fs := flag.NewFlagSet("strip", flag.ExitOnError)
	specPath := fs.String("spec", defaultSpec, "path to the vehicle spec YAML")
	which := pickFlags(fs)
	_ = fs.Parse(args)

	s, err := which.load(*specPath)
	if err != nil {
		return err
	}
	st := model.StripPlan(s)

	fmt.Println("PUTTING THE THIRD ROW BACK, ON YOUR OWN")
	stage := 0
	for _, l := range st.Lifts {
		if l.Stage != stage {
			stage = l.Stage
			fmt.Printf("\n%d. %s\n", stage, model.StageName(stage))
		}
		flag := "   "
		if !l.Solo() {
			flag = "!! "
		}
		extra := ""
		if l.Parts > 1 {
			extra = fmt.Sprintf("  %d parts bolted together", l.Parts)
		}
		fmt.Printf("  %s%-28s %6.1f kg  %5.0f mm long  limit %4.1f%s\n",
			flag, l.Name, l.Kg, l.LongMm, l.LimitKg, extra)
	}

	fmt.Printf("\n  %-30s %6.1f kg in %d lifts\n", "carried out in total", st.TotalKg, len(st.Lifts))
	fmt.Printf("  %-30s %6.1f kg\n", "heaviest single lift", st.WorstKg)
	if st.OverLimit > 0 {
		fmt.Printf("  %-30s %6d\n", "lifts one person cannot do", st.OverLimit)
		fmt.Println("\nThe limit falls with length: 25 kg at 700 mm, 16 at 1200, 10 at 1800 —")
		fmt.Println("a long panel cannot be held against the body, and this one goes out over")
		fmt.Println("a sill. Splitting a piece in two halves the weight AND shortens it, so it")
		fmt.Println("buys twice: the limit goes up as the load comes down.")
	} else {
		fmt.Println("\nEvery piece is inside one person's limit for its size.")
	}
	return nil
}

func cmdWeight(args []string) error {
	fs := flag.NewFlagSet("weight", flag.ExitOnError)
	specPath := fs.String("spec", defaultSpec, "path to the vehicle spec YAML")
	which := pickFlags(fs)
	_ = fs.Parse(args)

	s, err := which.load(*specPath)
	if err != nil {
		return err
	}
	w := model.Weigh(s)

	fmt.Println("WHAT IT WEIGHS")
	fmt.Printf("  %-26s %8.0f kg  %s\n", "the build itself", w.BuildKg,
		"everything you cut and bolt in — the number a module kit quotes")
	fmt.Printf("  %-26s %8.0f kg  %s\n", "gear you carry in it", w.GearKg,
		"crate, cooler, power station — lift them out and the van is unchanged")
	fmt.Printf("  %-26s %8.0f kg  %s\n", "what you pack in it", w.PayloadKg,
		"water, food, clothes, tools")
	fmt.Printf("  %-26s %8.0f kg  %s\n", "changes to the van", w.VanKg,
		"roof tent and bars, and turning plates under the front seats")
	fmt.Printf("  %-26s %8.0f kg\n", "total", w.TotalKg)

	fmt.Println("\nBY MATERIAL")
	type mk struct {
		name string
		kg   float64
	}
	var mats []mk
	for k, v := range w.ByMaterial {
		mats = append(mats, mk{k, v})
	}
	sort.Slice(mats, func(i, j int) bool { return mats[i].kg > mats[j].kg })
	for _, m := range mats {
		fmt.Printf("  %-26s %8.1f kg\n", m.name, m.kg)
	}

	// The decision this whole page exists for: which sheet material.
	fmt.Println("\nTHE SAME BUILD IN A DIFFERENT SHEET")
	for _, alt := range s.Materials.Items {
		if !strings.HasPrefix(alt.Name, "ply_") {
			continue
		}
		swapped := *s
		mods := make([]spec.Module, len(s.Modules))
		copy(mods, s.Modules)
		for i := range mods {
			if strings.HasPrefix(mods[i].Material, "ply_") {
				mods[i].Material = alt.Name
			}
		}
		swapped.Modules = mods
		alt2 := model.Weigh(&swapped)
		fmt.Printf("  %-26s %8.0f kg  %s\n", alt.Name, alt2.BuildKg,
			fmt.Sprintf("%+.0f kg against what is specified now", alt2.BuildKg-w.BuildKg))
	}

	fmt.Println("\nWHERE THE WEIGHT ACTUALLY IS")
	byGroup := w.ByGroup()
	for _, g := range []string{"boxes", "bed", "skeleton", "bought and loose", "gear", "the van itself"} {
		if byGroup[g] == 0 {
			continue
		}
		fmt.Printf("  %-26s %8.1f kg\n", g, byGroup[g])
	}
	fmt.Printf("  %s\n", "the skeleton is the smallest of these — change the boxes before the frame")

	fmt.Println("\nIF THE CARCASSES WERE CUT THINNER")
	for _, t := range []float64{12, 9, 6.5} {
		kg := model.IfCarcassThickness(s, t)
		fmt.Printf("  %-26s %8.0f kg  %+.0f kg\n", fmt.Sprintf("%.1f mm drawer sides", t), kg, kg-w.BuildKg)
	}

	fmt.Println("\nWHERE IT SITS")
	fmt.Printf("  %-26s %8.0f mm  %s\n", "centre of gravity, X", w.CoG[0],
		fmt.Sprintf("rear axle is at %.0f", s.Exterior.Wheelbase.Value))
	fmt.Printf("  %-26s %8.0f mm  %s\n", "centre of gravity, height", w.CoG[2],
		"above ground — lower is better on a 4x4")
	fmt.Printf("  %-26s %8.0f kg  %s\n", "onto the rear axle", w.RearKg, "of the total above")
	fmt.Printf("  %-26s %8.0f kg  %s\n", "onto the front axle", w.FrontKg, "")
	fmt.Printf("  %-26s %8.0f kg  %s\n", "behind the rear axle", w.BehindRearAxleKg,
		"levering the nose UP, not pressing it down")

	fmt.Println("\nHEAVIEST FIRST")
	for i, p := range w.Parts {
		if i >= 12 {
			fmt.Printf("  ... and %d more\n", len(w.Parts)-12)
			break
		}
		total := p.Kg + p.PayloadK
		gear := ""
		if p.PayloadK > 0 {
			gear = fmt.Sprintf(" (%.0f of it is what you put in it)", p.PayloadK)
		}
		fmt.Printf("  %-30s %6.1f kg%s\n", p.Name, total, gear)
	}

	if len(w.Unweighed) > 0 {
		fmt.Printf("\nNOT WEIGHED (%d): %s\n", len(w.Unweighed), strings.Join(w.Unweighed, ", "))
	}
	fmt.Println("\nDensities are book figures. Weigh a sheet before you trust the total.")
	return nil
}

func cmdCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	specPath := fs.String("spec", defaultSpec, "path to the vehicle spec YAML")
	which := pickFlags(fs)
	_ = fs.Parse(args)

	s, err := which.load(*specPath)
	if err != nil {
		return err
	}
	findings := model.Check(s)

	if len(findings) == 0 {
		fmt.Println("No clearance problems found.")
		if len(s.Modules) == 0 {
			fmt.Println("(There are no modules to check yet — add them under `modules:` in the spec.)")
		}
		return nil
	}

	marks := map[model.Severity]string{
		model.Blocker: "BLOCK",
		model.Warning: "WARN ",
		model.Note:    "note ",
	}
	blockers := 0
	for _, f := range findings {
		if f.Severity == model.Blocker {
			blockers++
		}
		where := f.Against
		if f.Module != "" {
			where = f.Module + " vs " + f.Against
		}
		fmt.Printf("%s  %s\n", marks[f.Severity], where)
		for _, line := range wrap(strings.Join(strings.Fields(f.Message), " "), 68) {
			fmt.Printf("       %s\n", line)
		}
		fmt.Println()
	}
	if blockers > 0 {
		return fmt.Errorf("%d blocking clearance problem(s)", blockers)
	}
	return nil
}

func row(label string, v float64, note string) {
	if note != "" {
		fmt.Printf("  %-26s %8.0f mm   %s\n", strings.TrimSpace(label), v, note)
		return
	}
	fmt.Printf("  %-26s %8.0f mm\n", strings.TrimSpace(label), v)
}

func cmdCalibrate(args []string) error {
	fs := flag.NewFlagSet("calibrate", flag.ExitOnError)
	specPath := fs.String("spec", defaultSpec, "path to the vehicle spec YAML")
	_ = fs.Parse(args)

	s, err := loadSpec(*specPath)
	if err != nil {
		return err
	}
	est := s.Estimates()
	if len(est) == 0 {
		fmt.Println("Nothing estimated — every dimension is published or derived.")
		return nil
	}

	fmt.Printf("TAPE-MEASURE CHECKLIST — %d estimated dimensions\n", len(est))
	fmt.Printf("Spec: %s\n", s.SourcePath)
	fmt.Println(strings.Repeat("-", 78))
	fmt.Println("Measure each, then edit the spec and set confidence: published.")
	fmt.Println()

	// Group by top-level section so you can work through the van in one pass.
	bySection := map[string][]spec.Dim{}
	var sections []string
	for _, d := range est {
		sec := d.Path()
		if i := strings.Index(sec, "."); i > 0 {
			sec = sec[:i]
		}
		if _, seen := bySection[sec]; !seen {
			sections = append(sections, sec)
		}
		bySection[sec] = append(bySection[sec], d)
	}
	sort.Strings(sections)

	for _, sec := range sections {
		fmt.Printf("[%s]\n", strings.ToUpper(sec))
		for _, d := range bySection[sec] {
			fmt.Printf("  [ ] %-44s currently %.0f mm\n", d.Path(), d.Value)
			if d.Note != "" {
				for _, line := range wrap(strings.Join(strings.Fields(d.Note), " "), 66) {
					fmt.Printf("        %s\n", line)
				}
			}
		}
		fmt.Println()
	}

	fmt.Println("Highest value for the least effort:")
	fmt.Println("  1. interior.floor_top_z    — ground to floor surface at the rear doors")
	fmt.Println("  2. interior.height_max     — floor to headlining, at the rear")
	fmt.Println("  3. seating.row2.x_rear     — front axle to the back of the row 2 bench")
	fmt.Println("  These three fix the build envelope. The rest is refinement.")
	return nil
}

func wrap(s string, width int) []string {
	var out []string
	for len(s) > width {
		cut := strings.LastIndex(s[:width], " ")
		if cut <= 0 {
			cut = width
		}
		out = append(out, s[:cut])
		s = strings.TrimSpace(s[cut:])
	}
	if s != "" {
		out = append(out, s)
	}
	return out
}
