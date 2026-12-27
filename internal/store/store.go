// Package store finds the van and its layouts: the ones that ship inside the
// program and the ones the user has saved.
package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"vito/internal/spec"
)

// ErrExists and ErrBuiltIn are the two reasons a save is refused.
var (
	ErrExists  = errors.New("a layout with that name already exists")
	ErrBuiltIn = errors.New("that is a built-in layout and cannot be changed; save it under another name")
	ErrName    = errors.New("a layout name needs letters or digits")
)

// Store is where layouts come from and go to.
type Store struct {
	// SpecPath is a spec on disk. Empty means the one in Assets.
	SpecPath string
	// Assets holds the shipped spec and layouts.
	Assets fs.FS
	// UserDir is where saved layouts go. The shipped files are never written.
	UserDir string
	// Files is used instead of UserDir when it is set.
	Files Files
}

func (st *Store) files() Files {
	if st.Files != nil {
		return st.Files
	}
	return Folder(st.UserDir)
}

// EmbeddedSpec is the shipped spec's path inside Assets.
const EmbeddedSpec = "spec/vito_w447_l2_tourer_4x4.yaml"

// DefaultUserDir is a visible folder in the user's home, because these are
// their designs and they should be able to find, copy and back them up.
func DefaultUserDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "VitoPlanner"
	}
	return filepath.Join(home, "VitoPlanner")
}

func (st *Store) raw() ([]byte, string, error) {
	if st.SpecPath == "" {
		b, err := fs.ReadFile(st.Assets, EmbeddedSpec)
		return b, "built in", err
	}
	b, err := os.ReadFile(st.SpecPath)
	if err != nil {
		return nil, "", fmt.Errorf("read spec: %w", err)
	}
	return b, st.SpecPath, nil
}

// Load builds the spec with a named layout. An empty name is the original design.
func (st *Store) Load(layout, variant string) (*spec.Spec, error) {
	var l *spec.Layout
	if layout != "" {
		var err error
		if l, err = st.Layout(layout); err != nil {
			return nil, err
		}
	}
	return st.With(l, variant)
}

// With builds the spec with a layout that may not be saved anywhere.
func (st *Store) With(l *spec.Layout, variant string) (*spec.Spec, error) {
	b, path, err := st.raw()
	if err != nil {
		return nil, err
	}
	return spec.Parse(b, path, variant, l)
}

var slugJunk = regexp.MustCompile(`[^a-z0-9]+`)

var plain = strings.NewReplacer("á", "a", "č", "c", "ď", "d", "é", "e", "ě", "e", "í", "i", "ň", "n",
	"ó", "o", "ř", "r", "š", "s", "ť", "t", "ú", "u", "ů", "u", "ý", "y", "ž", "z")

// Slug turns a label into a file name. Everything that reaches the disk goes
// through here, so a name can never point outside the folder.
func Slug(label string) string {
	s := strings.Trim(slugJunk.ReplaceAllString(plain.Replace(strings.ToLower(label)), "-"), "-")
	if len(s) > 60 {
		s = strings.Trim(s[:60], "-")
	}
	return s
}

func (st *Store) builtIn(name string) ([]byte, bool) {
	b, err := fs.ReadFile(st.Assets, "layouts/"+name+".yaml")
	return b, err == nil
}

// Layout reads one layout by name.
func (st *Store) Layout(name string) (*spec.Layout, error) {
	if name == "" || name != Slug(name) {
		return nil, fmt.Errorf("no layout %q", name)
	}
	if b, ok := st.builtIn(name); ok {
		l, err := spec.ParseLayout(name, b)
		if l != nil {
			l.BuiltIn = true
		}
		return l, err
	}
	b, err := st.files().Read(name + ".yaml")
	if err != nil {
		return nil, fmt.Errorf("no layout %q", name)
	}
	return spec.ParseLayout(name, b)
}

// List returns every layout, built-in ones first.
func (st *Store) List() []spec.Layout {
	var out []spec.Layout
	add := func(name string) {
		l, err := st.Layout(name)
		if err != nil {
			l = &spec.Layout{Name: name, Label: name, Note: "This file cannot be read: " + err.Error()}
		}
		out = append(out, spec.Layout{Name: l.Name, Label: l.Label, Note: l.Note, BuiltIn: l.BuiltIn})
	}
	shipped, _ := fs.Glob(st.Assets, "layouts/*.yaml")
	sort.Sort(sort.Reverse(sort.StringSlice(shipped))) // light before cheapest
	for _, p := range shipped {
		add(strings.TrimSuffix(filepath.Base(p), ".yaml"))
	}
	saved := st.files().Names()
	sort.Strings(saved)
	for _, f := range saved {
		name, isLayout := strings.CutSuffix(f, ".yaml")
		if !isLayout {
			continue
		}
		if _, shadowed := st.builtIn(name); !shadowed && name == Slug(name) {
			add(name)
		}
	}
	return out
}

// Save writes a layout to the user's folder and returns its name.
func (st *Store) Save(l *spec.Layout, overwrite bool) (string, error) {
	name := Slug(l.Label)
	if name == "" {
		return "", ErrName
	}
	if _, ok := st.builtIn(name); ok {
		return "", ErrBuiltIn
	}
	if st.files().Has(name+".yaml") && !overwrite {
		return "", ErrExists
	}
	b, err := yaml.Marshal(l)
	if err != nil {
		return "", err
	}
	return name, st.files().Write(name+".yaml", b)
}

// Delete puts a saved layout aside. The file stays in the folder under another
// extension, so a mistake can be undone.
func (st *Store) Delete(name string) error {
	if _, ok := st.builtIn(name); ok {
		return ErrBuiltIn
	}
	if name == "" || name != Slug(name) {
		return fmt.Errorf("no layout %q", name)
	}
	return st.files().Rename(name+".yaml", name+".yaml.deleted")
}
