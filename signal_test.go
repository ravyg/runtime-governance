package governance

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func ms(v int64) *int64 { return &v }

// validSignals holds every valid combination of status, execution and
// appliesTo, plus the edge values of the other members.
func validSignals() map[string]Signal {
	out := map[string]Signal{}
	for _, st := range []Status{StatusPaused, StatusStopped} {
		for _, ex := range []Execution{ExecutionNotExecuted, ExecutionUnknown} {
			for _, ap := range []AppliesTo{AppliesToTool, AppliesToServer} {
				s := Signal{Status: st, Execution: ex, AppliesTo: ap, DecisionID: "dec_1"}
				if st == StatusPaused {
					s.RetryAfterMs = ms(30000)
				}
				out[string(st)+"/"+string(ex)+"/"+string(ap)] = s
			}
		}
	}
	out["paused with code"] = Signal{Status: StatusPaused, Execution: ExecutionNotExecuted, AppliesTo: AppliesToServer, RetryAfterMs: ms(30000), DecisionID: "dec_1", Code: "velocity"}
	out["stopped with code"] = Signal{Status: StatusStopped, Execution: ExecutionNotExecuted, AppliesTo: AppliesToTool, DecisionID: "dec_1", Code: "manual"}
	out["paused, retry 0"] = Signal{Status: StatusPaused, Execution: ExecutionNotExecuted, AppliesTo: AppliesToTool, RetryAfterMs: ms(0), DecisionID: "dec_1"}
	out["paused, retry max"] = Signal{Status: StatusPaused, Execution: ExecutionNotExecuted, AppliesTo: AppliesToTool, RetryAfterMs: ms(MaxRetryAfterMs), DecisionID: "dec_1"}
	return out
}

func TestValidate_Valid(t *testing.T) {
	for name, s := range validSignals() {
		t.Run(name, func(t *testing.T) {
			if err := s.Validate(); err != nil {
				t.Fatalf("Validate() = %v, want nil", err)
			}
		})
	}
}

func TestValidate_Invalid(t *testing.T) {
	paused := Signal{Status: StatusPaused, Execution: ExecutionNotExecuted, AppliesTo: AppliesToServer, RetryAfterMs: ms(30000), DecisionID: "dec_1"}
	stopped := Signal{Status: StatusStopped, Execution: ExecutionNotExecuted, AppliesTo: AppliesToServer, DecisionID: "dec_1"}
	with := func(s Signal, f func(*Signal)) Signal { f(&s); return s }

	cases := []struct {
		name string
		s    Signal
		want string // substring of the error
	}{
		{"zero value", Signal{}, "status"},
		{"status missing", with(stopped, func(s *Signal) { s.Status = "" }), "status"},
		{"status not in the SEP", with(stopped, func(s *Signal) { s.Status = "revoked" }), "status"},
		{"status wrong case", with(stopped, func(s *Signal) { s.Status = "Stopped" }), "status"},
		{"execution missing", with(stopped, func(s *Signal) { s.Execution = "" }), "execution"},
		{"execution not in the SEP", with(stopped, func(s *Signal) { s.Execution = "executed" }), "execution"},
		{"appliesTo missing", with(stopped, func(s *Signal) { s.AppliesTo = "" }), "appliesTo"},
		{"appliesTo not in the SEP", with(stopped, func(s *Signal) { s.AppliesTo = "tenant" }), "appliesTo"},
		{"paused without retryAfterMs", with(paused, func(s *Signal) { s.RetryAfterMs = nil }), "retryAfterMs"},
		{"stopped with retryAfterMs", with(stopped, func(s *Signal) { s.RetryAfterMs = ms(30000) }), "retryAfterMs"},
		{"stopped with retryAfterMs 0", with(stopped, func(s *Signal) { s.RetryAfterMs = ms(0) }), "retryAfterMs"},
		{"negative retryAfterMs", with(paused, func(s *Signal) { s.RetryAfterMs = ms(-1) }), "retryAfterMs"},
		{"retryAfterMs above the maximum", with(paused, func(s *Signal) { s.RetryAfterMs = ms(MaxRetryAfterMs + 1) }), "retryAfterMs"},
		{"decisionId missing", with(stopped, func(s *Signal) { s.DecisionID = "" }), "decisionId"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.s.Validate()
			if err == nil {
				t.Fatal("Validate() = nil, want an error")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Validate() = %q, want it to name %q", err, c.want)
			}
		})
	}
}

func TestAttachParse_RoundTrip(t *testing.T) {
	for name, want := range validSignals() {
		t.Run(name, func(t *testing.T) {
			meta := map[string]any{"other/key": "kept"}
			if err := Attach(meta, want); err != nil {
				t.Fatalf("Attach() = %v", err)
			}
			if meta["other/key"] != "kept" {
				t.Fatal("Attach() changed another _meta key")
			}

			got, ok, err := Parse(meta)
			if err != nil || !ok {
				t.Fatalf("Parse() in process = %v, %v, %v", got, ok, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Parse() in process = %+v, want %+v", got, want)
			}

			// The same round trip through JSON, as a client receives it.
			wire, err := json.Marshal(meta)
			if err != nil {
				t.Fatal(err)
			}
			var received map[string]any
			if err := json.Unmarshal(wire, &received); err != nil {
				t.Fatal(err)
			}
			got, ok, err = Parse(received)
			if err != nil || !ok {
				t.Fatalf("Parse() over JSON = %v, %v, %v", got, ok, err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Parse() over JSON = %+v, want %+v", got, want)
			}
		})
	}
}

func TestAttach_WireShape(t *testing.T) {
	meta := map[string]any{}
	s := Signal{Status: StatusPaused, Execution: ExecutionNotExecuted, AppliesTo: AppliesToServer, RetryAfterMs: ms(30000), DecisionID: "dec_01JC2Z8M4Q", Code: "velocity"}
	if err := Attach(meta, s); err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(meta)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"io.github.ravyg/runtime-governance":{"appliesTo":"server","code":"velocity","decisionId":"dec_01JC2Z8M4Q","execution":"not_executed","retryAfterMs":30000,"status":"paused"}}`
	if string(got) != want {
		t.Fatalf("wire form\n got %s\nwant %s", got, want)
	}

	meta = map[string]any{}
	s = Signal{Status: StatusStopped, Execution: ExecutionUnknown, AppliesTo: AppliesToServer, DecisionID: "dec_01JC31A9K2"}
	if err := Attach(meta, s); err != nil {
		t.Fatal(err)
	}
	got, _ = json.Marshal(meta)
	want = `{"io.github.ravyg/runtime-governance":{"appliesTo":"server","decisionId":"dec_01JC31A9K2","execution":"unknown","status":"stopped"}}`
	if string(got) != want {
		t.Fatalf("wire form\n got %s\nwant %s", got, want)
	}
}

func TestAttach_Errors(t *testing.T) {
	valid := Signal{Status: StatusStopped, Execution: ExecutionNotExecuted, AppliesTo: AppliesToServer, DecisionID: "dec_1"}

	if err := Attach(nil, valid); err == nil {
		t.Fatal("Attach(nil, ...) = nil, want an error")
	}

	meta := map[string]any{}
	invalid := valid
	invalid.RetryAfterMs = ms(1)
	if err := Attach(meta, invalid); err == nil {
		t.Fatal("Attach() with an invalid signal = nil, want an error")
	}
	if len(meta) != 0 {
		t.Fatal("Attach() wrote an invalid signal")
	}

	meta = map[string]any{Key: "stale"}
	if err := Attach(meta, valid); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := Parse(meta); err != nil || !ok || got != valid {
		t.Fatalf("Attach() did not replace an existing value: %v, %v, %v", got, ok, err)
	}
}

func TestParse_Absent(t *testing.T) {
	for name, meta := range map[string]map[string]any{
		"nil meta":   nil,
		"empty meta": {},
		"other keys": {"io.modelcontextprotocol/authorization": map[string]any{}},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok, err := Parse(meta)
			if ok || err != nil || got != (Signal{}) {
				t.Fatalf("Parse() = %+v, %v, %v, want zero, false, nil", got, ok, err)
			}
		})
	}
}

func TestParse_TypedValues(t *testing.T) {
	valid := Signal{Status: StatusStopped, Execution: ExecutionNotExecuted, AppliesTo: AppliesToServer, DecisionID: "dec_1"}
	for name, v := range map[string]any{"Signal": valid, "*Signal": &valid} {
		t.Run(name, func(t *testing.T) {
			got, ok, err := Parse(map[string]any{Key: v})
			if err != nil || !ok || got != valid {
				t.Fatalf("Parse() = %+v, %v, %v", got, ok, err)
			}
		})
	}
	if _, ok, err := Parse(map[string]any{Key: (*Signal)(nil)}); !ok || err == nil {
		t.Fatalf("Parse() of a nil *Signal = %v, %v, want true and an error", ok, err)
	}
	if _, ok, err := Parse(map[string]any{Key: Signal{}}); !ok || err == nil {
		t.Fatalf("Parse() of an invalid Signal = %v, %v, want true and an error", ok, err)
	}
}

// wireCases are signal values as JSON text. They are shared with the schema
// tests, which check that the JSON Schema and Parse agree on every one.
var wireCases = []struct {
	name  string
	json  string
	valid bool
}{
	{"paused", `{"status":"paused","execution":"not_executed","appliesTo":"server","retryAfterMs":30000,"decisionId":"d"}`, true},
	{"paused with code", `{"status":"paused","execution":"not_executed","appliesTo":"tool","retryAfterMs":30000,"decisionId":"d","code":"velocity"}`, true},
	{"paused, unknown", `{"status":"paused","execution":"unknown","appliesTo":"tool","retryAfterMs":1,"decisionId":"d"}`, true},
	{"paused, retry 0", `{"status":"paused","execution":"not_executed","appliesTo":"tool","retryAfterMs":0,"decisionId":"d"}`, true},
	{"paused, retry max", `{"status":"paused","execution":"not_executed","appliesTo":"tool","retryAfterMs":9007199254740991,"decisionId":"d"}`, true},
	{"paused, retry written 30000.0", `{"status":"paused","execution":"not_executed","appliesTo":"tool","retryAfterMs":30000.0,"decisionId":"d"}`, true},
	{"paused, retry written 3e4", `{"status":"paused","execution":"not_executed","appliesTo":"tool","retryAfterMs":3e4,"decisionId":"d"}`, true},
	{"stopped", `{"status":"stopped","execution":"not_executed","appliesTo":"server","decisionId":"d"}`, true},
	{"stopped, unknown", `{"status":"stopped","execution":"unknown","appliesTo":"server","decisionId":"d"}`, true},
	{"stopped, empty code", `{"status":"stopped","execution":"not_executed","appliesTo":"server","decisionId":"d","code":""}`, true},
	{"unknown member is ignored", `{"status":"stopped","execution":"not_executed","appliesTo":"server","decisionId":"d","future":{"x":1}}`, true},

	{"not an object: string", `"stopped"`, false},
	{"not an object: array", `[]`, false},
	{"not an object: null", `null`, false},
	{"empty object", `{}`, false},
	{"status missing", `{"execution":"not_executed","appliesTo":"server","decisionId":"d"}`, false},
	{"status unknown value", `{"status":"revoked","execution":"not_executed","appliesTo":"server","decisionId":"d"}`, false},
	{"status not a string", `{"status":1,"execution":"not_executed","appliesTo":"server","decisionId":"d"}`, false},
	{"status null", `{"status":null,"execution":"not_executed","appliesTo":"server","decisionId":"d"}`, false},
	{"execution missing", `{"status":"stopped","appliesTo":"server","decisionId":"d"}`, false},
	{"execution unknown value", `{"status":"stopped","execution":"executed","appliesTo":"server","decisionId":"d"}`, false},
	{"execution not a string", `{"status":"stopped","execution":true,"appliesTo":"server","decisionId":"d"}`, false},
	{"appliesTo missing", `{"status":"stopped","execution":"not_executed","decisionId":"d"}`, false},
	{"appliesTo unknown value", `{"status":"stopped","execution":"not_executed","appliesTo":"agent","decisionId":"d"}`, false},
	{"decisionId missing", `{"status":"stopped","execution":"not_executed","appliesTo":"server"}`, false},
	{"decisionId empty", `{"status":"stopped","execution":"not_executed","appliesTo":"server","decisionId":""}`, false},
	{"decisionId not a string", `{"status":"stopped","execution":"not_executed","appliesTo":"server","decisionId":7}`, false},
	{"code not a string", `{"status":"stopped","execution":"not_executed","appliesTo":"server","decisionId":"d","code":3}`, false},
	{"code null", `{"status":"stopped","execution":"not_executed","appliesTo":"server","decisionId":"d","code":null}`, false},
	{"paused without retryAfterMs", `{"status":"paused","execution":"not_executed","appliesTo":"server","decisionId":"d"}`, false},
	{"stopped with retryAfterMs", `{"status":"stopped","execution":"not_executed","appliesTo":"server","retryAfterMs":30000,"decisionId":"d"}`, false},
	{"stopped with retryAfterMs null", `{"status":"stopped","execution":"not_executed","appliesTo":"server","retryAfterMs":null,"decisionId":"d"}`, false},
	{"retryAfterMs negative", `{"status":"paused","execution":"not_executed","appliesTo":"server","retryAfterMs":-1,"decisionId":"d"}`, false},
	{"retryAfterMs fractional", `{"status":"paused","execution":"not_executed","appliesTo":"server","retryAfterMs":0.5,"decisionId":"d"}`, false},
	{"retryAfterMs a string", `{"status":"paused","execution":"not_executed","appliesTo":"server","retryAfterMs":"30000","decisionId":"d"}`, false},
	{"retryAfterMs null", `{"status":"paused","execution":"not_executed","appliesTo":"server","retryAfterMs":null,"decisionId":"d"}`, false},
	{"retryAfterMs above the maximum", `{"status":"paused","execution":"not_executed","appliesTo":"server","retryAfterMs":9007199254740992,"decisionId":"d"}`, false},
	{"retryAfterMs far above the maximum", `{"status":"paused","execution":"not_executed","appliesTo":"server","retryAfterMs":1e30,"decisionId":"d"}`, false},
}

func TestParse_Wire(t *testing.T) {
	for _, c := range wireCases {
		t.Run(c.name, func(t *testing.T) {
			var meta map[string]any
			if err := json.Unmarshal([]byte(`{"`+Key+`":`+c.json+`}`), &meta); err != nil {
				t.Fatal(err)
			}
			got, ok, err := Parse(meta)
			if !ok {
				t.Fatal("Parse() reported the key as absent")
			}
			if c.valid && err != nil {
				t.Fatalf("Parse() = %v, want nil", err)
			}
			if !c.valid {
				if err == nil {
					t.Fatalf("Parse() = %+v, nil, want an error", got)
				}
				if got != (Signal{}) {
					t.Fatalf("Parse() returned a non-zero Signal with an error: %+v", got)
				}
				return
			}
			if err := got.Validate(); err != nil {
				t.Fatalf("Parse() returned a Signal that fails Validate(): %v", err)
			}
		})
	}
}
