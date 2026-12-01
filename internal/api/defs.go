package api

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/selvedge/candy/internal/engine"
	"github.com/selvedge/candy/internal/store"
)

// ---- equipment ----

type equipmentDoc struct {
	ID          string            `json:"id"`
	Version     string            `json:"version"`
	Equipment   *store.Equipment  `json:"equipment,omitempty"`
	ResolvedIDs map[string]uint32 `json:"resolved_ids,omitempty"`
	UsedBy      []string          `json:"used_by"`
	Locked      bool              `json:"locked"`
	Error       string            `json:"error,omitempty"`
}

func (s *Server) equipmentDoc(f store.EquipmentFile, scenarios []store.ScenarioFile) equipmentDoc {
	d := equipmentDoc{ID: f.ID, Version: f.Version, UsedBy: []string{}, Locked: s.eng.RunUsesEquipment(f.ID)}
	if f.Err != nil {
		d.Error = f.Err.Error()
	} else {
		d.Equipment = f.Equipment
		d.ResolvedIDs = map[string]uint32{}
		for i := range f.Equipment.Messages {
			m := &f.Equipment.Messages[i]
			d.ResolvedIDs[m.ID] = store.ResolveID(f.Equipment, m)
		}
	}
	for _, sf := range scenarios {
		if sf.Scenario == nil {
			continue
		}
		for _, se := range sf.Scenario.Equipment {
			if se.EquipmentID == f.ID {
				d.UsedBy = append(d.UsedBy, sf.ID)
				break
			}
		}
	}
	return d
}

func (s *Server) listEquipment(w http.ResponseWriter, r *http.Request) {
	files, err := s.st.ListEquipment()
	if err != nil {
		writeError(w, err)
		return
	}
	scenarios, _ := s.st.ListScenarios()
	out := make([]equipmentDoc, 0, len(files))
	for _, f := range files {
		out = append(out, s.equipmentDoc(f, scenarios))
	}
	sort.SliceStable(out, func(a, b int) bool { return docName(out[a]) < docName(out[b]) })
	writeJSON(w, 200, out)
}

func docName(d equipmentDoc) string {
	if d.Equipment != nil {
		return strings.ToLower(d.Equipment.Name)
	}
	return d.ID
}

func (s *Server) writeEquipment(w http.ResponseWriter, status int, id string) {
	f, err := s.st.GetEquipment(id)
	if err != nil {
		writeError(w, err)
		return
	}
	scenarios, _ := s.st.ListScenarios()
	writeJSON(w, status, s.equipmentDoc(f, scenarios))
}

func (s *Server) getEquipment(w http.ResponseWriter, r *http.Request) {
	s.writeEquipment(w, 200, r.PathValue("id"))
}

func (s *Server) createEquipment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Equipment *store.Equipment `json:"equipment"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Equipment == nil {
		writeError(w, &engine.Error{Status: 400, Message: "equipment is required"})
		return
	}
	if _, err := s.st.SaveEquipment(body.Equipment, "", true); err != nil {
		writeError(w, err)
		return
	}
	s.log.Info("equipment created", "equipment", body.Equipment.ID)
	s.hub.notifyDefs()
	s.writeEquipment(w, 201, body.Equipment.ID)
}

func (s *Server) putEquipment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Version   string           `json:"version"`
		Equipment *store.Equipment `json:"equipment"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Equipment == nil {
		writeError(w, &engine.Error{Status: 400, Message: "equipment is required"})
		return
	}
	if body.Equipment.ID != id {
		writeError(w, &engine.Error{Status: 422, Field: "id", Message: "id: an equipment's id cannot be changed; duplicate it instead"})
		return
	}
	if s.eng.RunUsesEquipment(id) {
		writeError(w, &engine.Error{Status: 409, Message: "this equipment is part of the running scenario and cannot be edited until the run is stopped"})
		return
	}
	if _, err := s.st.SaveEquipment(body.Equipment, body.Version, false); err != nil {
		writeError(w, err)
		return
	}
	s.log.Info("equipment saved", "equipment", id)
	s.hub.notifyDefs()
	s.writeEquipment(w, 200, id)
}

func (s *Server) deleteEquipment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	using, err := s.st.ScenariosUsing(id)
	if err != nil {
		writeError(w, err)
		return
	}
	if len(using) > 0 {
		names := make([]string, len(using))
		for i, sc := range using {
			names[i] = sc.Name
		}
		writeError(w, &engine.Error{Status: 409, Scenarios: names,
			Message: fmt.Sprintf("cannot delete: this equipment is used by %s", quoteList("scenario", names))})
		return
	}
	if err := s.st.DeleteEquipment(id); err != nil {
		writeError(w, err)
		return
	}
	s.log.Info("equipment deleted", "equipment", id)
	s.hub.notifyDefs()
	w.WriteHeader(204)
}

func quoteList(noun string, names []string) string {
	if len(names) == 1 {
		return fmt.Sprintf("%s %q", noun, names[0])
	}
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = fmt.Sprintf("%q", n)
	}
	return noun + "s " + strings.Join(q, ", ")
}

type duplicateRequest struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// copyID picks an unused id for a duplicate.
func copyID(want, from string, taken func(string) bool) string {
	if want != "" {
		return want
	}
	id := from + "-copy"
	for n := 2; taken(id); n++ {
		id = fmt.Sprintf("%s-copy-%d", from, n)
	}
	return id
}

func (s *Server) duplicateEquipment(w http.ResponseWriter, r *http.Request) {
	var body duplicateRequest
	if !readJSON(w, r, &body) {
		return
	}
	f, err := s.st.GetEquipment(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	if f.Err != nil {
		writeError(w, &engine.Error{Status: 409, Message: "cannot duplicate an invalid equipment file: " + f.Err.Error()})
		return
	}
	e := *f.Equipment
	e.ID = copyID(body.ID, f.ID, func(id string) bool {
		_, err := s.st.GetEquipment(id)
		return !errors.Is(err, store.ErrNotFound)
	})
	e.Name = body.Name
	if e.Name == "" {
		e.Name = f.Equipment.Name + " copy"
	}
	if _, err := s.st.SaveEquipment(&e, "", true); err != nil {
		writeError(w, err)
		return
	}
	s.log.Info("equipment duplicated", "from", f.ID, "to", e.ID)
	s.hub.notifyDefs()
	s.writeEquipment(w, 201, e.ID)
}

// ---- scenarios ----

type scenarioDoc struct {
	ID                string          `json:"id"`
	Version           string          `json:"version"`
	Scenario          *store.Scenario `json:"scenario,omitempty"`
	Errors            []store.Issue   `json:"errors"`
	Warnings          []string        `json:"warnings"`
	MissingInterfaces []string        `json:"missing_interfaces"`
	Locked            bool            `json:"locked"`
	Error             string          `json:"error,omitempty"`
}

func (s *Server) scenarioDoc(f store.ScenarioFile, lib map[string]*store.Equipment, bad map[string]string) scenarioDoc {
	d := scenarioDoc{ID: f.ID, Version: f.Version, Errors: []store.Issue{}, Warnings: []string{}, MissingInterfaces: []string{},
		Locked: s.eng.RunningScenario() == f.ID}
	if f.Err != nil {
		d.Error = f.Err.Error()
		return d
	}
	d.Scenario = f.Scenario
	errs, warnings := store.CheckScenario(f.Scenario, lib, bad)
	if errs != nil {
		d.Errors = errs
	}
	if warnings != nil {
		d.Warnings = warnings
	}
	bound := make([]string, 0, len(f.Scenario.Equipment))
	for _, se := range f.Scenario.Equipment {
		bound = append(bound, se.Interface)
	}
	d.MissingInterfaces = s.eng.Missing(bound)
	return d
}

func (s *Server) listScenarios(w http.ResponseWriter, r *http.Request) {
	files, err := s.st.ListScenarios()
	if err != nil {
		writeError(w, err)
		return
	}
	lib, bad, err := s.st.Library()
	if err != nil {
		writeError(w, err)
		return
	}
	out := make([]scenarioDoc, 0, len(files))
	for _, f := range files {
		out = append(out, s.scenarioDoc(f, lib, bad))
	}
	writeJSON(w, 200, out)
}

func (s *Server) writeScenario(w http.ResponseWriter, status int, id string) {
	f, err := s.st.GetScenario(id)
	if err != nil {
		writeError(w, err)
		return
	}
	lib, bad, err := s.st.Library()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, status, s.scenarioDoc(f, lib, bad))
}

func (s *Server) getScenario(w http.ResponseWriter, r *http.Request) {
	s.writeScenario(w, 200, r.PathValue("id"))
}

// checkScenario refuses a scenario that could never start (section 4.6).
func (s *Server) checkScenario(sc *store.Scenario) error {
	sc.Normalize()
	if err := store.ValidateScenario(sc); err != nil {
		return err
	}
	lib, bad, err := s.st.Library()
	if err != nil {
		return err
	}
	if errs, _ := store.CheckScenario(sc, lib, bad); len(errs) > 0 {
		return &store.FieldError{Field: errs[0].Field, Message: errs[0].Message}
	}
	return nil
}

func (s *Server) createScenario(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Scenario *store.Scenario `json:"scenario"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Scenario == nil {
		writeError(w, &engine.Error{Status: 400, Message: "scenario is required"})
		return
	}
	if err := s.checkScenario(body.Scenario); err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.st.SaveScenario(body.Scenario, "", true); err != nil {
		writeError(w, err)
		return
	}
	s.log.Info("scenario created", "scenario", body.Scenario.ID)
	s.hub.notifyDefs()
	s.writeScenario(w, 201, body.Scenario.ID)
}

func (s *Server) putScenario(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Version  string          `json:"version"`
		Scenario *store.Scenario `json:"scenario"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Scenario == nil {
		writeError(w, &engine.Error{Status: 400, Message: "scenario is required"})
		return
	}
	if body.Scenario.ID != id {
		writeError(w, &engine.Error{Status: 422, Field: "id", Message: "id: a scenario's id cannot be changed; duplicate it instead"})
		return
	}
	if s.eng.RunningScenario() == id {
		writeError(w, &engine.Error{Status: 409, Message: "this scenario is running and cannot be edited until the run is stopped"})
		return
	}
	if err := s.checkScenario(body.Scenario); err != nil {
		writeError(w, err)
		return
	}
	if _, err := s.st.SaveScenario(body.Scenario, body.Version, false); err != nil {
		writeError(w, err)
		return
	}
	s.log.Info("scenario saved", "scenario", id)
	s.hub.notifyDefs()
	s.writeScenario(w, 200, id)
}

func (s *Server) deleteScenario(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if s.eng.RunningScenario() == id {
		writeError(w, &engine.Error{Status: 409, Message: "this scenario is running and cannot be deleted until the run is stopped"})
		return
	}
	if err := s.st.DeleteScenario(id); err != nil {
		writeError(w, err)
		return
	}
	s.log.Info("scenario deleted", "scenario", id)
	s.hub.notifyDefs()
	w.WriteHeader(204)
}

func (s *Server) duplicateScenario(w http.ResponseWriter, r *http.Request) {
	var body duplicateRequest
	if !readJSON(w, r, &body) {
		return
	}
	f, err := s.st.GetScenario(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	if f.Err != nil {
		writeError(w, &engine.Error{Status: 409, Message: "cannot duplicate an invalid scenario file: " + f.Err.Error()})
		return
	}
	sc := *f.Scenario
	sc.ID = copyID(body.ID, f.ID, func(id string) bool {
		_, err := s.st.GetScenario(id)
		return !errors.Is(err, store.ErrNotFound)
	})
	sc.Name = body.Name
	if sc.Name == "" {
		sc.Name = f.Scenario.Name + " copy"
	}
	if _, err := s.st.SaveScenario(&sc, "", true); err != nil {
		writeError(w, err)
		return
	}
	s.log.Info("scenario duplicated", "from", f.ID, "to", sc.ID)
	s.hub.notifyDefs()
	s.writeScenario(w, 201, sc.ID)
}
