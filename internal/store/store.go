package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

var (
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("already exists")
	// ErrStale means the file changed since the caller read it (MU-4).
	ErrStale = errors.New("the file was changed by someone else since it was opened")
)

// Store is the data directory. Files are re-read on every call, so edits made
// by hand are picked up without a restart (NF-11).
type Store struct {
	dir string
	mu  sync.Mutex
}

// Open prepares the data directory. It writes the bundled sample data when,
// and only when, the directory is empty (SC-8).
func Open(dir string) (*Store, error) {
	s := &Store{dir: dir}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	empty := len(entries) == 0
	for _, sub := range []string{"equipment", "scenarios"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return nil, err
		}
	}
	if empty {
		if err := s.seed(); err != nil {
			return nil, fmt.Errorf("write sample data: %w", err)
		}
	}
	return s, nil
}

func (s *Store) Dir() string { return s.dir }

func version(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

func decodeStrict(b []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	return dec.Decode(v)
}

func encode(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	enc.Close()
	return buf.Bytes(), nil
}

func writeAtomic(path string, b []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (s *Store) path(kind, id string) string {
	return filepath.Join(s.dir, kind, id+".yaml")
}

func (s *Store) ids(kind string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, kind))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".yaml") {
			continue
		}
		ids = append(ids, strings.TrimSuffix(name, ".yaml"))
	}
	sort.Strings(ids)
	return ids, nil
}

func (s *Store) read(kind, id string) ([]byte, error) {
	if !ValidSlug(id) {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(s.path(kind, id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return b, err
}

// save writes a definition, enforcing create/stale semantics.
func (s *Store) save(kind, id string, v any, expect string, create bool) (string, error) {
	path := s.path(kind, id)
	cur, err := os.ReadFile(path)
	switch {
	case err == nil && create:
		return "", ErrExists
	case err == nil && expect != version(cur):
		return "", ErrStale
	case errors.Is(err, fs.ErrNotExist) && !create:
		return "", ErrNotFound
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return "", err
	}
	b, err := encode(v)
	if err != nil {
		return "", err
	}
	if err := writeAtomic(path, b); err != nil {
		return "", err
	}
	return version(b), nil
}

// ---- Equipment ----

// EquipmentFile is one file from the library. Err is set, and Equipment nil,
// when the file is invalid.
type EquipmentFile struct {
	ID        string
	Version   string
	Equipment *Equipment
	Err       error
}

func parseEquipment(id string, b []byte) (*Equipment, error) {
	var e Equipment
	if err := decodeStrict(b, &e); err != nil {
		return nil, err
	}
	e.Normalize()
	if e.ID != id {
		return nil, fieldErr("id", "is %q but the file is named %s.yaml", e.ID, id)
	}
	if err := ValidateEquipment(&e); err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Store) ListEquipment() ([]EquipmentFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids, err := s.ids("equipment")
	if err != nil {
		return nil, err
	}
	out := make([]EquipmentFile, 0, len(ids))
	for _, id := range ids {
		b, err := os.ReadFile(s.path("equipment", id))
		if err != nil {
			continue
		}
		f := EquipmentFile{ID: id, Version: version(b)}
		f.Equipment, f.Err = parseEquipment(id, b)
		out = append(out, f)
	}
	return out, nil
}

// Library returns every valid equipment by id, and the load error of every
// invalid one.
func (s *Store) Library() (map[string]*Equipment, map[string]string, error) {
	files, err := s.ListEquipment()
	if err != nil {
		return nil, nil, err
	}
	lib := map[string]*Equipment{}
	invalid := map[string]string{}
	for _, f := range files {
		if f.Err != nil {
			invalid[f.ID] = f.Err.Error()
		} else {
			lib[f.ID] = f.Equipment
		}
	}
	return lib, invalid, nil
}

func (s *Store) GetEquipment(id string) (EquipmentFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.read("equipment", id)
	if err != nil {
		return EquipmentFile{}, err
	}
	f := EquipmentFile{ID: id, Version: version(b)}
	f.Equipment, f.Err = parseEquipment(id, b)
	return f, nil
}

// SaveEquipment validates and writes an equipment. With create it refuses to
// overwrite; otherwise expect must match the file's current version.
func (s *Store) SaveEquipment(e *Equipment, expect string, create bool) (string, error) {
	e.Normalize()
	if err := ValidateEquipment(e); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save("equipment", e.ID, e, expect, create)
}

func (s *Store) DeleteEquipment(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.read("equipment", id); err != nil {
		return err
	}
	return os.Remove(s.path("equipment", id))
}

// ---- Scenarios ----

type ScenarioFile struct {
	ID       string
	Version  string
	Scenario *Scenario
	Err      error
}

func parseScenario(id string, b []byte) (*Scenario, error) {
	var sc Scenario
	if err := decodeStrict(b, &sc); err != nil {
		return nil, err
	}
	sc.Normalize()
	if sc.ID != id {
		return nil, fieldErr("id", "is %q but the file is named %s.yaml", sc.ID, id)
	}
	return &sc, nil
}

func (s *Store) ListScenarios() ([]ScenarioFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listScenarios()
}

func (s *Store) listScenarios() ([]ScenarioFile, error) {
	ids, err := s.ids("scenarios")
	if err != nil {
		return nil, err
	}
	out := make([]ScenarioFile, 0, len(ids))
	for _, id := range ids {
		b, err := os.ReadFile(s.path("scenarios", id))
		if err != nil {
			continue
		}
		f := ScenarioFile{ID: id, Version: version(b)}
		f.Scenario, f.Err = parseScenario(id, b)
		out = append(out, f)
	}
	return out, nil
}

func (s *Store) GetScenario(id string) (ScenarioFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.read("scenarios", id)
	if err != nil {
		return ScenarioFile{}, err
	}
	f := ScenarioFile{ID: id, Version: version(b)}
	f.Scenario, f.Err = parseScenario(id, b)
	return f, nil
}

func (s *Store) SaveScenario(sc *Scenario, expect string, create bool) (string, error) {
	sc.Normalize()
	if err := ValidateScenario(sc); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.save("scenarios", sc.ID, sc, expect, create)
}

func (s *Store) DeleteScenario(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.read("scenarios", id); err != nil {
		return err
	}
	return os.Remove(s.path("scenarios", id))
}

// ScenariosUsing returns the scenarios that reference an equipment (EQ-6).
func (s *Store) ScenariosUsing(equipmentID string) ([]*Scenario, error) {
	files, err := s.ListScenarios()
	if err != nil {
		return nil, err
	}
	var out []*Scenario
	for _, f := range files {
		if f.Scenario == nil {
			continue
		}
		for _, se := range f.Scenario.Equipment {
			if se.EquipmentID == equipmentID {
				out = append(out, f.Scenario)
				break
			}
		}
	}
	return out, nil
}

// RenameInterface rewrites every scenario that uses a pinned name (IF-14).
func (s *Store) RenameInterface(from, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	files, err := s.listScenarios()
	if err != nil {
		return err
	}
	for _, f := range files {
		if f.Scenario == nil {
			continue
		}
		changed := false
		for i := range f.Scenario.Interfaces {
			if f.Scenario.Interfaces[i].Name == from {
				f.Scenario.Interfaces[i].Name = to
				changed = true
			}
		}
		for i := range f.Scenario.Equipment {
			if f.Scenario.Equipment[i].Interface == from {
				f.Scenario.Equipment[i].Interface = to
				changed = true
			}
		}
		if !changed {
			continue
		}
		b, err := encode(f.Scenario)
		if err != nil {
			return err
		}
		if err := writeAtomic(s.path("scenarios", f.ID), b); err != nil {
			return err
		}
	}
	return nil
}

// ---- Pinned interface names ----

func (s *Store) pinPath() string { return filepath.Join(s.dir, "interfaces.yaml") }

func (s *Store) LoadPins() ([]Pin, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := os.ReadFile(s.pinPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var pf pinFile
	if err := decodeStrict(b, &pf); err != nil {
		return nil, fmt.Errorf("interfaces.yaml: %w", err)
	}
	return pf.Interfaces, nil
}

func (s *Store) SavePins(pins []Pin) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := encode(pinFile{Interfaces: pins})
	if err != nil {
		return err
	}
	return writeAtomic(s.pinPath(), b)
}
