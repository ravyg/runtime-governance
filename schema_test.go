package governance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"regexp"
	"testing"
	"unicode/utf8"
)

const schemaPath = "schema/runtime-governance.schema.json"

func decodeJSON(t *testing.T, data []byte) any {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, data)
	}
	return v
}

func loadSchema(t *testing.T) map[string]any {
	t.Helper()
	data, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := decodeJSON(t, data).(map[string]any)
	if !ok {
		t.Fatal("schema is not an object")
	}
	return s
}

// schemaKeywords are the JSON Schema keywords checkSchema implements. The
// schema file may use no others, so the check below cannot silently skip a rule.
var schemaKeywords = map[string]bool{
	"$schema": true, "$id": true, "title": true, "description": true,
	"type": true, "required": true, "properties": true, "enum": true, "const": true,
	"minimum": true, "maximum": true, "minLength": true,
	"if": true, "then": true, "else": true, "not": true,
}

func num(v any) (*big.Rat, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return nil, false
	}
	r, ok := new(big.Rat).SetString(string(n))
	return r, ok
}

// checkSchema is a small JSON Schema evaluator for the keywords this
// repository's schema uses. It keeps the module free of dependencies.
func checkSchema(schema map[string]any, v any) error {
	for k := range schema {
		if !schemaKeywords[k] {
			return fmt.Errorf("schema uses keyword %q, which the test evaluator does not implement", k)
		}
	}
	if typ, ok := schema["type"].(string); ok {
		good := false
		switch typ {
		case "object":
			_, good = v.(map[string]any)
		case "string":
			_, good = v.(string)
		case "integer":
			if r, ok := num(v); ok {
				good = r.IsInt()
			}
		default:
			return fmt.Errorf("unsupported type %q", typ)
		}
		if !good {
			return fmt.Errorf("want type %s, got %T", typ, v)
		}
	}
	if enum, ok := schema["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if e == v {
				found = true
			}
		}
		if !found {
			return fmt.Errorf("%v is not one of %v", v, enum)
		}
	}
	if c, ok := schema["const"]; ok && c != v {
		return fmt.Errorf("%v is not %v", v, c)
	}
	if r, ok := num(v); ok {
		if m, ok := num(schema["minimum"]); ok && r.Cmp(m) < 0 {
			return fmt.Errorf("%v is below the minimum %v", v, schema["minimum"])
		}
		if m, ok := num(schema["maximum"]); ok && r.Cmp(m) > 0 {
			return fmt.Errorf("%v is above the maximum %v", v, schema["maximum"])
		}
	}
	if s, ok := v.(string); ok {
		if m, ok := num(schema["minLength"]); ok && big.NewRat(int64(utf8.RuneCountInString(s)), 1).Cmp(m) < 0 {
			return fmt.Errorf("string is shorter than %v", schema["minLength"])
		}
	}
	if obj, ok := v.(map[string]any); ok {
		if req, ok := schema["required"].([]any); ok {
			for _, name := range req {
				if _, present := obj[name.(string)]; !present {
					return fmt.Errorf("missing required member %q", name)
				}
			}
		}
		if props, ok := schema["properties"].(map[string]any); ok {
			for name, sub := range props {
				if member, present := obj[name]; present {
					if err := checkSchema(sub.(map[string]any), member); err != nil {
						return fmt.Errorf("%s: %w", name, err)
					}
				}
			}
		}
	}
	if not, ok := schema["not"].(map[string]any); ok && checkSchema(not, v) == nil {
		return fmt.Errorf("value matches a schema it must not match")
	}
	if cond, ok := schema["if"].(map[string]any); ok {
		branch := "then"
		if checkSchema(cond, v) != nil {
			branch = "else"
		}
		if sub, ok := schema[branch].(map[string]any); ok {
			if err := checkSchema(sub, v); err != nil {
				return fmt.Errorf("%s: %w", branch, err)
			}
		}
	}
	return nil
}

// TestSchema_MatchesParse checks that the JSON Schema and the Go code give
// the same verdict on every wire case.
func TestSchema_MatchesParse(t *testing.T) {
	schema := loadSchema(t)
	for _, c := range wireCases {
		t.Run(c.name, func(t *testing.T) {
			schemaErr := checkSchema(schema, decodeJSON(t, []byte(c.json)))

			var meta map[string]any
			if err := json.Unmarshal([]byte(`{"`+Key+`":`+c.json+`}`), &meta); err != nil {
				t.Fatal(err)
			}
			_, _, parseErr := Parse(meta)

			if (schemaErr == nil) != c.valid {
				t.Errorf("schema verdict: %v, want valid=%v", schemaErr, c.valid)
			}
			if (parseErr == nil) != c.valid {
				t.Errorf("Parse verdict: %v, want valid=%v", parseErr, c.valid)
			}
		})
	}
}

// TestSchema_MatchesValidate checks every Signal the Go API can build.
func TestSchema_MatchesValidate(t *testing.T) {
	schema := loadSchema(t)
	for name, s := range validSignals() {
		t.Run(name, func(t *testing.T) {
			wire, err := json.Marshal(s)
			if err != nil {
				t.Fatal(err)
			}
			if err := checkSchema(schema, decodeJSON(t, wire)); err != nil {
				t.Fatalf("schema rejects a Signal that Validate() accepts: %v\n%s", err, wire)
			}
		})
	}
}

// TestSchema_Constants keeps the schema's fixed values in step with the code.
func TestSchema_Constants(t *testing.T) {
	props := loadSchema(t)["properties"].(map[string]any)
	enumOf := func(name string) []any { return props[name].(map[string]any)["enum"].([]any) }
	check := func(name string, want ...string) {
		got := enumOf(name)
		if len(got) != len(want) {
			t.Fatalf("%s enum = %v, want %v", name, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s enum = %v, want %v", name, got, want)
			}
		}
	}
	check("status", string(StatusPaused), string(StatusStopped))
	check("execution", string(ExecutionNotExecuted), string(ExecutionUnknown))
	check("appliesTo", string(AppliesToTool), string(AppliesToServer))
	max := props["retryAfterMs"].(map[string]any)["maximum"].(json.Number)
	if string(max) != fmt.Sprint(int64(MaxRetryAfterMs)) {
		t.Fatalf("schema maximum = %s, MaxRetryAfterMs = %d", max, int64(MaxRetryAfterMs))
	}
}

var jsonBlock = regexp.MustCompile("(?s)```json\n(.*?)```")

// TestREADME_Examples checks every JSON example in the README: each is a
// complete tool result with isError true whose signal passes the schema and
// Parse, and the three cases the README promises are all present.
func TestREADME_Examples(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	schema := loadSchema(t)
	blocks := jsonBlock.FindAllSubmatch(readme, -1)
	if len(blocks) != 3 {
		t.Fatalf("README has %d json examples, want 3", len(blocks))
	}
	seen := map[string]bool{}
	for i, b := range blocks {
		msg, ok := decodeJSON(t, b[1]).(map[string]any)
		if !ok {
			t.Fatalf("example %d is not an object", i+1)
		}
		result, ok := msg["result"].(map[string]any)
		if !ok {
			t.Fatalf("example %d has no result", i+1)
		}
		if result["isError"] != true {
			t.Errorf("example %d: isError is not true", i+1)
		}
		if content, ok := result["content"].([]any); !ok || len(content) == 0 {
			t.Errorf("example %d: content is missing or empty", i+1)
		}
		meta, ok := result["_meta"].(map[string]any)
		if !ok {
			t.Fatalf("example %d has no _meta", i+1)
		}
		raw, present := meta[Key]
		if !present {
			t.Fatalf("example %d has no %s in _meta", i+1, Key)
		}
		if err := checkSchema(schema, raw); err != nil {
			t.Errorf("example %d fails the schema: %v", i+1, err)
		}
		s, ok, err := Parse(meta)
		if !ok || err != nil {
			t.Fatalf("example %d fails Parse: %v", i+1, err)
		}
		seen[string(s.Status)+"/"+string(s.Execution)] = true
	}
	for _, want := range []string{"paused/not_executed", "stopped/not_executed", "stopped/unknown"} {
		if !seen[want] {
			t.Errorf("README has no example for %s", want)
		}
	}
}
