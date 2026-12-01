package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/selvedge/candy/internal/api"
	"github.com/selvedge/candy/internal/engine"
	"github.com/selvedge/candy/internal/store"
	"github.com/selvedge/candy/internal/testbus"
)

type env struct {
	t   *testing.T
	bus *testbus.Bus
	st  *store.Store
	eng *engine.Engine
	srv *httptest.Server
}

// setup starts a full service on two interfaces with the bundled sample
// scenario rebound to them.
func setup(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, bus: testbus.New(t, 2)}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e.st = st
	file, _ := st.GetScenario("scenario-a")
	sc := file.Scenario
	rebind := map[string]string{"can0": e.bus.Names[0], "can1": e.bus.Names[1]}
	for i := range sc.Interfaces {
		sc.Interfaces[i].Name = rebind[sc.Interfaces[i].Name]
	}
	for i := range sc.Equipment {
		sc.Equipment[i].Interface = rebind[sc.Equipment[i].Interface]
	}
	if _, err := st.SaveScenario(sc, file.Version, false); err != nil {
		t.Fatal(err)
	}
	e.eng, err = engine.New(e.bus.Driver, st, testbus.Quiet())
	if err != nil {
		t.Fatal(err)
	}
	s := api.New(e.eng, st, nil, testbus.Quiet())
	stop := make(chan struct{})
	go s.Run(stop)
	e.srv = httptest.NewServer(s)
	t.Cleanup(func() {
		e.srv.Close()
		close(stop)
		e.eng.Close()
	})
	return e
}

// call performs a request and decodes the JSON response into out.
func (e *env) call(method, path string, body, out any) int {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			e.t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
	return resp.StatusCode
}

type apiError struct {
	Error     string   `json:"error"`
	Field     string   `json:"field"`
	Scenarios []string `json:"scenarios"`
}

type wsClient struct {
	t    *testing.T
	conn *websocket.Conn
}

func (e *env) dial() *wsClient {
	e.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.srv.URL, "http")+"/api/ws", nil)
	if err != nil {
		e.t.Fatal(err)
	}
	conn.SetReadLimit(8 << 20)
	return &wsClient{t: e.t, conn: conn}
}

type stateMsg struct {
	Type    string          `json:"type"`
	Clients int             `json:"clients"`
	Run     engine.RunState `json:"run"`
}

// until reads messages until a state message satisfies ok, or the deadline.
func (c *wsClient) until(d time.Duration, ok func(stateMsg) bool) (stateMsg, bool) {
	c.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	for {
		_, b, err := c.conn.Read(ctx)
		if err != nil {
			return stateMsg{}, false
		}
		var m stateMsg
		if json.Unmarshal(b, &m) == nil && m.Type == "state" && ok(m) {
			return m, true
		}
	}
}

func stateByte(m stateMsg) int {
	for _, eq := range m.Run.Equipment {
		if eq.ID == "test-equipment-a" {
			return eq.Messages[0].Payload[0]
		}
	}
	return -1
}

// AC-11 (MU-1, MU-2, MU-3): a change in one browser reaches the other within 1 s.
func TestAC11_TwoBrowsers(t *testing.T) {
	e := setup(t)
	a, b := e.dial(), e.dial()
	defer a.conn.CloseNow()
	defer b.conn.CloseNow()
	if _, ok := b.until(2*time.Second, func(m stateMsg) bool { return m.Clients == 2 }); !ok {
		t.Fatal("MU-3: connected browser count never reached 2")
	}
	if code := e.call("POST", "/api/run/start", map[string]string{"scenario_id": "scenario-a"}, nil); code != 200 {
		t.Fatalf("start: %d", code)
	}
	if _, ok := b.until(time.Second, func(m stateMsg) bool { return m.Run.Active && stateByte(m) == 0x01 }); !ok {
		t.Fatal("MU-1: second browser did not see the run start")
	}
	changed := time.Now()
	if code := e.call("PUT", "/api/run/messages/test-equipment-a/heartbeat/bytes/0", map[string]int{"value": 0x02}, nil); code != 200 {
		t.Fatalf("set byte: %d", code)
	}
	if _, ok := b.until(time.Second, func(m stateMsg) bool { return stateByte(m) == 0x02 }); !ok {
		t.Fatal("AC-11: the other browser did not show the new value within 1 s")
	}
	t.Logf("AC-11: change visible in the other browser after %v", time.Since(changed).Round(time.Millisecond))
	if _, ok := a.until(time.Second, func(m stateMsg) bool { return stateByte(m) == 0x02 }); !ok {
		t.Fatal("MU-1: the first browser does not show the same state")
	}
}

// AC-12 (RUN-12): the run continues with every browser closed. The spec's
// 30 s is shortened to 3 s here; nothing in the service is time-dependent on
// browser presence.
func TestAC12_RunSurvivesBrowsersClosing(t *testing.T) {
	e := setup(t)
	c := e.dial()
	e.call("POST", "/api/run/start", map[string]string{"scenario_id": "scenario-a"}, nil)
	obs := e.bus.Observe(e.bus.Names[0])
	c.conn.Close(websocket.StatusNormalClosure, "")
	time.Sleep(200 * time.Millisecond)
	obs.Reset()
	time.Sleep(3 * time.Second)
	got := len(obs.WithID(0x321)) // 50 ms status of Test Equipment B
	if got < 59 || got > 61 {
		t.Fatalf("want 60 ± 1 frames in 3 s with no browser connected, got %d", got)
	}
	var run engine.RunState
	e.call("GET", "/api/run", nil, &run)
	if !run.Active {
		t.Fatal("run is no longer active")
	}
}

// AC-14 (EQ-7): a classic message of length 12 is refused, naming the field.
func TestAC14_InvalidEquipmentRefused(t *testing.T) {
	e := setup(t)
	var doc struct {
		Version   string          `json:"version"`
		Equipment store.Equipment `json:"equipment"`
	}
	e.call("GET", "/api/equipment/test-equipment-b", nil, &doc)
	doc.Equipment.Messages[0].Length = 12
	doc.Equipment.Messages[0].Payload = make([]store.Byte, 12)
	var ae apiError
	code := e.call("PUT", "/api/equipment/test-equipment-b", map[string]any{"version": doc.Version, "equipment": doc.Equipment}, &ae)
	if code != 422 || ae.Field != "messages[0].length" {
		t.Fatalf("want 422 naming messages[0].length, got %d %+v", code, ae)
	}
	after, _ := e.st.GetEquipment("test-equipment-b")
	if after.Equipment.Messages[0].Length != 8 {
		t.Fatal("the invalid definition was written")
	}
}

// AC-15 (EQ-6): deleting an equipment a scenario uses is refused, naming it.
func TestAC15_DeleteReferencedEquipment(t *testing.T) {
	e := setup(t)
	var ae apiError
	code := e.call("DELETE", "/api/equipment/test-equipment-a", nil, &ae)
	if code != 409 || len(ae.Scenarios) != 1 || ae.Scenarios[0] != "Scenario A" || !strings.Contains(ae.Error, "Scenario A") {
		t.Fatalf("want 409 naming Scenario A, got %d %+v", code, ae)
	}
	if _, err := e.st.GetEquipment("test-equipment-a"); err != nil {
		t.Fatal("the equipment was deleted")
	}
}

// MU-4: the second of two saves from the same version is refused.
func TestMU4_StaleSave(t *testing.T) {
	e := setup(t)
	var doc struct {
		Version   string          `json:"version"`
		Equipment store.Equipment `json:"equipment"`
	}
	e.call("GET", "/api/equipment/test-equipment-b", nil, &doc)
	doc.Equipment.Name = "First"
	if code := e.call("PUT", "/api/equipment/test-equipment-b", map[string]any{"version": doc.Version, "equipment": doc.Equipment}, nil); code != 200 {
		t.Fatalf("first save: %d", code)
	}
	doc.Equipment.Name = "Second"
	var ae apiError
	if code := e.call("PUT", "/api/equipment/test-equipment-b", map[string]any{"version": doc.Version, "equipment": doc.Equipment}, &ae); code != 409 || !strings.Contains(ae.Error, "changed") {
		t.Fatalf("second save: want 409 explaining the file changed, got %d %+v", code, ae)
	}
}

// Section 6.4: the running scenario and its equipment cannot be edited.
func TestRunningDefinitionsLocked(t *testing.T) {
	e := setup(t)
	e.call("POST", "/api/run/start", map[string]string{"scenario_id": "scenario-a"}, nil)
	var eq struct {
		Version   string          `json:"version"`
		Locked    bool            `json:"locked"`
		Equipment store.Equipment `json:"equipment"`
	}
	e.call("GET", "/api/equipment/test-equipment-a", nil, &eq)
	if !eq.Locked {
		t.Error("equipment in the running scenario should be reported locked")
	}
	if code := e.call("PUT", "/api/equipment/test-equipment-a", map[string]any{"version": eq.Version, "equipment": eq.Equipment}, nil); code != 409 {
		t.Errorf("editing equipment of the running scenario: got %d, want 409", code)
	}
	if code := e.call("DELETE", "/api/scenarios/scenario-a", nil, nil); code != 409 {
		t.Errorf("deleting the running scenario: got %d, want 409", code)
	}
	var ae apiError
	if code := e.call("POST", "/api/run/start", map[string]string{"scenario_id": "scenario-a"}, &ae); code != 409 || !strings.Contains(ae.Error, "already active") {
		t.Errorf("RUN-10: got %d %+v", code, ae)
	}
}

// EQ-1, SC-1: create, duplicate, delete over HTTP.
func TestDefinitionsCRUD(t *testing.T) {
	e := setup(t)
	var dup struct {
		ID        string          `json:"id"`
		Equipment store.Equipment `json:"equipment"`
	}
	if code := e.call("POST", "/api/equipment/test-equipment-a/duplicate", map[string]string{}, &dup); code != 201 || dup.ID != "test-equipment-a-copy" || dup.Equipment.Name != "Test Equipment A copy" {
		t.Fatalf("duplicate equipment: %d %+v", code, dup)
	}
	if code := e.call("DELETE", "/api/equipment/test-equipment-a-copy", nil, nil); code != 204 {
		t.Fatalf("delete unreferenced equipment: %d", code)
	}
	var sdup struct {
		ID string `json:"id"`
	}
	if code := e.call("POST", "/api/scenarios/scenario-a/duplicate", map[string]string{"name": "Bench"}, &sdup); code != 201 || sdup.ID != "scenario-a-copy" {
		t.Fatalf("duplicate scenario: %d %+v", code, sdup)
	}
	newEq := map[string]any{"equipment": map[string]any{"id": "fresh", "name": "Fresh", "node_id": nil, "node_id_shift": 0, "node_id_width": 8, "messages": []any{}}}
	if code := e.call("POST", "/api/equipment", newEq, nil); code != 201 {
		t.Fatalf("create equipment: %d", code)
	}
	if code := e.call("POST", "/api/equipment", newEq, nil); code != 409 {
		t.Fatalf("create with a used id: got %d, want 409", code)
	}
	var ae apiError
	bad := map[string]any{"scenario": map[string]any{"id": "x", "name": "X",
		"interfaces": []any{map[string]any{"name": e.bus.Names[0], "bitrate": 500000}},
		"equipment":  []any{map[string]any{"equipment_id": "ghost", "interface": e.bus.Names[0]}}}}
	if code := e.call("POST", "/api/scenarios", bad, &ae); code != 422 || ae.Field != "equipment[0].equipment_id" {
		t.Fatalf("scenario with missing equipment: %d %+v", code, ae)
	}
}

// State-changing requests without a JSON content type are refused, so a
// foreign web page cannot drive the bus through an operator's browser.
func TestCrossSiteFormPostRefused(t *testing.T) {
	e := setup(t)
	resp, err := http.Post(e.srv.URL+"/api/run/start", "text/plain", strings.NewReader(`{"scenario_id":"scenario-a"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 415 {
		t.Fatalf("got %d, want 415", resp.StatusCode)
	}
	if e.eng.RunState().Active {
		t.Fatal("the run was started")
	}
}
