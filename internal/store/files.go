package store

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

// Files is where saved layouts are kept. Names are bare file names.
type Files interface {
	Names() []string
	Has(name string) bool
	Read(name string) ([]byte, error)
	Write(name string, b []byte) error
	Rename(from, to string) error
}

// Folder keeps them in a folder on disk.
type Folder string

func (f Folder) at(name string) string { return filepath.Join(string(f), name) }

func (f Folder) Names() []string {
	var out []string
	entries, _ := os.ReadDir(string(f))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func (f Folder) Has(name string) bool {
	_, err := os.Stat(f.at(name))
	return err == nil
}

func (f Folder) Read(name string) ([]byte, error) { return os.ReadFile(f.at(name)) }

func (f Folder) Write(name string, b []byte) error {
	if err := os.MkdirAll(string(f), 0o755); err != nil {
		return err
	}
	// Written beside and then renamed, so a crash half way cannot leave half a
	// design where a whole one used to be.
	tmp := f.at(name + ".new")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, f.at(name))
}

func (f Folder) Rename(from, to string) error { return os.Rename(f.at(from), f.at(to)) }

// Memory keeps them in a map, for the web page: there the browser holds the
// files and hands them over with every question.
type Memory map[string]string

func (m Memory) Names() []string {
	out := make([]string, 0, len(m))
	for n := range m {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func (m Memory) Has(name string) bool { _, ok := m[name]; return ok }

func (m Memory) Read(name string) ([]byte, error) {
	s, ok := m[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return []byte(s), nil
}

func (m Memory) Write(name string, b []byte) error { m[name] = string(b); return nil }

func (m Memory) Rename(from, to string) error {
	s, ok := m[from]
	if !ok {
		return fs.ErrNotExist
	}
	m[to] = s
	delete(m, from)
	return nil
}
