// Package api serves the HTTP endpoints, the WebSocket and the embedded front
// end. It translates between JSON and the engine and store; the rules live
// there, not here. The contract is api/openapi.yaml.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/selvedge/candy/internal/can"
	"github.com/selvedge/candy/internal/engine"
	"github.com/selvedge/candy/internal/store"
)

type Server struct {
	eng *engine.Engine
	st  *store.Store
	log *slog.Logger
	hub *hub
	mux *http.ServeMux
}

// New builds the HTTP handler. ui is the built front end (may be nil).
func New(eng *engine.Engine, st *store.Store, ui fs.FS, log *slog.Logger) *Server {
	if log == nil {
		log = slog.Default()
	}
	s := &Server{eng: eng, st: st, log: log, mux: http.NewServeMux()}
	s.hub = newHub(eng, log)
	m := s.mux

	m.HandleFunc("GET /api/equipment", s.listEquipment)
	m.HandleFunc("POST /api/equipment", s.createEquipment)
	m.HandleFunc("GET /api/equipment/{id}", s.getEquipment)
	m.HandleFunc("PUT /api/equipment/{id}", s.putEquipment)
	m.HandleFunc("DELETE /api/equipment/{id}", s.deleteEquipment)
	m.HandleFunc("POST /api/equipment/{id}/duplicate", s.duplicateEquipment)

	m.HandleFunc("GET /api/scenarios", s.listScenarios)
	m.HandleFunc("POST /api/scenarios", s.createScenario)
	m.HandleFunc("GET /api/scenarios/{id}", s.getScenario)
	m.HandleFunc("PUT /api/scenarios/{id}", s.putScenario)
	m.HandleFunc("DELETE /api/scenarios/{id}", s.deleteScenario)
	m.HandleFunc("POST /api/scenarios/{id}/duplicate", s.duplicateScenario)

	m.HandleFunc("GET /api/interfaces", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.eng.Interfaces()) })
	m.HandleFunc("DELETE /api/interfaces/{name}", s.removePin)
	m.HandleFunc("PUT /api/interfaces/{name}/name", s.renamePin)
	m.HandleFunc("PUT /api/interfaces/{name}/config", s.configureInterface)
	m.HandleFunc("POST /api/interfaces/{name}/stats/clear", s.clearStats)
	m.HandleFunc("POST /api/interfaces/{name}/{action}", s.interfaceAction)

	m.HandleFunc("GET /api/run", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, s.eng.RunState()) })
	m.HandleFunc("POST /api/run/start", s.startRun)
	m.HandleFunc("POST /api/run/stop", func(w http.ResponseWriter, r *http.Request) {
		st := s.eng.Stop()
		s.hub.notifyDefs() // lock flags changed
		writeJSON(w, 200, st)
	})
	m.HandleFunc("POST /api/run/save", func(w http.ResponseWriter, r *http.Request) {
		st, err := s.eng.SaveRun()
		if err == nil {
			s.hub.notifyDefs()
		}
		s.runResult(w, st, err)
	})
	m.HandleFunc("POST /api/run/reset", func(w http.ResponseWriter, r *http.Request) {
		st, err := s.eng.ResetRun()
		s.runResult(w, st, err)
	})
	m.HandleFunc("PUT /api/run/equipment/{eq}/interface", s.moveEquipment)
	m.HandleFunc("POST /api/run/equipment/{eq}/{action}", s.equipmentAction)
	m.HandleFunc("PUT /api/run/messages/{eq}/{msg}/bytes/{index}", s.setByte)
	m.HandleFunc("POST /api/run/messages/{eq}/{msg}/{action}", s.messageAction)
	m.HandleFunc("POST /api/raw", s.sendRaw)

	m.HandleFunc("GET /api/ws", s.hub.serve)
	m.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, &engine.Error{Status: 404, Message: "no such endpoint"})
	})
	if ui != nil {
		m.Handle("/", spa(ui))
	}
	return s
}

// Run drives the WebSocket publisher until stop is closed.
func (s *Server) Run(stop <-chan struct{}) { s.hub.run(stop) }

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// There is no authentication (NF-9). Requiring a JSON content type on
	// every state-changing request at least stops other web sites the
	// operator visits from driving the bus through their browser: a
	// cross-site JSON request needs a CORS preflight, which is never granted.
	if strings.HasPrefix(r.URL.Path, "/api/") && r.Method != http.MethodGet && r.Method != http.MethodHead {
		ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if ct != "application/json" {
			writeError(w, &engine.Error{Status: 415, Message: "Content-Type must be application/json"})
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

// ---- helpers ----

type errorBody struct {
	Error     string   `json:"error"`
	Field     string   `json:"field,omitempty"`
	Scenarios []string `json:"scenarios,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	var ee *engine.Error
	var fe *store.FieldError
	switch {
	case errors.As(err, &ee):
		writeJSON(w, ee.Status, errorBody{Error: ee.Message, Field: ee.Field, Scenarios: ee.Scenarios})
	case errors.As(err, &fe):
		writeJSON(w, 422, errorBody{Error: fe.Error(), Field: fe.Field})
	case errors.Is(err, store.ErrNotFound):
		writeJSON(w, 404, errorBody{Error: "not found"})
	case errors.Is(err, store.ErrExists):
		writeJSON(w, 409, errorBody{Error: "that id is already in use", Field: "id"})
	case errors.Is(err, store.ErrStale):
		writeJSON(w, 409, errorBody{Error: "Not saved: " + err.Error() + ". Reload to see the current version."})
	default:
		writeJSON(w, 500, errorBody{Error: err.Error()})
	}
}

// readJSON decodes a request body strictly: unknown fields are an error.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			err = errors.New("request body is empty")
		}
		writeJSON(w, 400, errorBody{Error: "invalid request: " + err.Error()})
		return false
	}
	return true
}

func (s *Server) runResult(w http.ResponseWriter, st engine.RunState, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, st)
}

func spa(ui fs.FS) http.Handler {
	files := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if f, err := ui.Open(p); err == nil {
			f.Close()
			if strings.HasPrefix(p, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			files.ServeHTTP(w, r)
			return
		}
		// Client-side routes fall back to the application shell.
		b, err := fs.ReadFile(ui, "index.html")
		if err != nil {
			http.Error(w, "Candy front end is not built into this binary. Run `make web`.", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Write(b)
	})
}

// ---- interfaces ----

func (s *Server) removePin(w http.ResponseWriter, r *http.Request) {
	if err := s.eng.RemovePin(r.PathValue("name")); err != nil {
		writeError(w, err)
		return
	}
	s.hub.notifyDefs()
	w.WriteHeader(204)
}

func (s *Server) renamePin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	v, err := s.eng.RenamePin(r.PathValue("name"), strings.TrimSpace(body.Name))
	if err != nil {
		writeError(w, err)
		return
	}
	s.hub.notifyDefs()
	writeJSON(w, 200, v)
}

func (s *Server) configureInterface(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Bitrate int `json:"bitrate"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	v, err := s.eng.ConfigureInterface(r.PathValue("name"), can.Config{Bitrate: body.Bitrate})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) interfaceAction(w http.ResponseWriter, r *http.Request) {
	v, err := s.eng.SetInterface(r.PathValue("name"), r.PathValue("action"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, 200, v)
}

func (s *Server) clearStats(w http.ResponseWriter, r *http.Request) {
	if err := s.eng.ClearStats(r.PathValue("name")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(204)
}

// ---- run ----

func (s *Server) startRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ScenarioID string `json:"scenario_id"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	st, err := s.eng.Start(body.ScenarioID)
	if err == nil {
		s.hub.notifyDefs() // lock flags changed
	}
	s.runResult(w, st, err)
}

func (s *Server) moveEquipment(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Interface string `json:"interface"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	st, err := s.eng.MoveEquipment(r.PathValue("eq"), body.Interface)
	s.runResult(w, st, err)
}

func (s *Server) equipmentAction(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	if action != "pause" && action != "resume" {
		writeError(w, &engine.Error{Status: 404, Message: fmt.Sprintf("unknown action %q", action)})
		return
	}
	st, err := s.eng.PauseEquipment(r.PathValue("eq"), action == "pause")
	s.runResult(w, st, err)
}

func (s *Server) messageAction(w http.ResponseWriter, r *http.Request) {
	eq, msg := r.PathValue("eq"), r.PathValue("msg")
	var st engine.RunState
	var err error
	switch r.PathValue("action") {
	case "pause":
		st, err = s.eng.PauseMessage(eq, msg, true)
	case "resume":
		st, err = s.eng.PauseMessage(eq, msg, false)
	case "send":
		st, err = s.eng.SendOnDemand(eq, msg)
	default:
		err = &engine.Error{Status: 404, Message: fmt.Sprintf("unknown action %q", r.PathValue("action"))}
	}
	s.runResult(w, st, err)
}

func (s *Server) setByte(w http.ResponseWriter, r *http.Request) {
	index, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		writeError(w, &engine.Error{Status: 400, Message: "byte index must be a number"})
		return
	}
	var body struct {
		Value int `json:"value"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	st, serr := s.eng.SetByte(r.PathValue("eq"), r.PathValue("msg"), index, body.Value)
	s.runResult(w, st, serr)
}

func (s *Server) sendRaw(w http.ResponseWriter, r *http.Request) {
	var rf engine.RawFrame
	if !readJSON(w, r, &rf) {
		return
	}
	if err := s.eng.SendRaw(rf); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(204)
}
