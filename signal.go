// Package governance implements the governance signal from the draft MCP
// extension "Runtime Governance Signals (Pause, Stop, Interruption)".
//
// A server or gateway attaches the signal to the _meta of a tool result with
// isError true when it pauses, stops or interrupts a call. A client reads it
// to learn whether the call ran, whether to wait or stop, and how wide the
// block is.
//
// The package uses only the standard library and does not depend on an MCP
// SDK. Servers use [Attach]; clients use [Parse].
//
// Status: draft. It tracks SEP-0000 and may change.
package governance

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
)

// Key is the extension identifier. It is also the _meta key that holds the
// signal on a tool result.
const Key = "io.github.ravyg/runtime-governance"

// MaxRetryAfterMs is the largest retryAfterMs this package accepts: the
// largest integer every JSON implementation represents exactly (2^53 - 1).
const MaxRetryAfterMs = 1<<53 - 1

// Status says what applies to covered calls from now on.
type Status string

const (
	// StatusPaused is a temporary block. Covered calls will not run until
	// retryAfterMs has passed.
	StatusPaused Status = "paused"
	// StatusStopped is a block with no time limit. Covered calls will not
	// run until an administrator restores access.
	StatusStopped Status = "stopped"
)

// Execution says whether this call ran.
type Execution string

const (
	// ExecutionNotExecuted means the tool was not invoked and nothing was
	// forwarded.
	ExecutionNotExecuted Execution = "not_executed"
	// ExecutionUnknown means the call had started or been forwarded, and the
	// enforcer cannot establish that it had no effect.
	ExecutionUnknown Execution = "unknown"
)

// AppliesTo says which calls from this client are covered.
type AppliesTo string

const (
	// AppliesToTool covers calls to the same tool on this server.
	AppliesToTool AppliesTo = "tool"
	// AppliesToServer covers every call to this server.
	AppliesToServer AppliesTo = "server"
)

// Signal is the governance signal.
type Signal struct {
	Status    Status    `json:"status"`
	Execution Execution `json:"execution"`
	AppliesTo AppliesTo `json:"appliesTo"`
	// RetryAfterMs is the minimum time, in milliseconds, before a covered
	// call may succeed. It is set if and only if Status is StatusPaused.
	RetryAfterMs *int64 `json:"retryAfterMs,omitempty"`
	// DecisionID is unique to the decision and opaque to the client.
	DecisionID string `json:"decisionId"`
	// Code is an optional category for why the block exists. Clients must
	// not change their behavior based on it.
	Code string `json:"code,omitempty"`
}

// RetryAfter returns a pointer to ms, for use as Signal.RetryAfterMs.
func RetryAfter(ms int64) *int64 { return &ms }

// Validate reports whether s follows the rules of the extension.
func (s Signal) Validate() error {
	switch s.Status {
	case StatusPaused, StatusStopped:
	case "":
		return errors.New("governance: status is required")
	default:
		return fmt.Errorf("governance: status %q must be %q or %q", s.Status, StatusPaused, StatusStopped)
	}
	switch s.Execution {
	case ExecutionNotExecuted, ExecutionUnknown:
	case "":
		return errors.New("governance: execution is required")
	default:
		return fmt.Errorf("governance: execution %q must be %q or %q", s.Execution, ExecutionNotExecuted, ExecutionUnknown)
	}
	switch s.AppliesTo {
	case AppliesToTool, AppliesToServer:
	case "":
		return errors.New("governance: appliesTo is required")
	default:
		return fmt.Errorf("governance: appliesTo %q must be %q or %q", s.AppliesTo, AppliesToTool, AppliesToServer)
	}
	if s.RetryAfterMs != nil && (*s.RetryAfterMs < 0 || *s.RetryAfterMs > MaxRetryAfterMs) {
		return fmt.Errorf("governance: retryAfterMs %d must be between 0 and %d", *s.RetryAfterMs, int64(MaxRetryAfterMs))
	}
	if s.Status == StatusPaused && s.RetryAfterMs == nil {
		return errors.New("governance: retryAfterMs is required when status is \"paused\"")
	}
	if s.Status == StatusStopped && s.RetryAfterMs != nil {
		return errors.New("governance: retryAfterMs must not be present when status is \"stopped\"")
	}
	if s.DecisionID == "" {
		return errors.New("governance: decisionId is required")
	}
	return nil
}

// Attach validates s and writes it under [Key] in meta, the _meta of a tool
// result. It replaces any value already stored under that key and leaves
// other keys alone. If s is invalid, meta is not changed.
//
// The caller is responsible for the rest of the result: isError must be true
// and content must say in plain words whether the call ran.
func Attach(meta map[string]any, s Signal) error {
	if meta == nil {
		return errors.New("governance: meta is nil")
	}
	if err := s.Validate(); err != nil {
		return err
	}
	v := map[string]any{
		"status":     string(s.Status),
		"execution":  string(s.Execution),
		"appliesTo":  string(s.AppliesTo),
		"decisionId": s.DecisionID,
	}
	if s.RetryAfterMs != nil {
		v["retryAfterMs"] = *s.RetryAfterMs
	}
	if s.Code != "" {
		v["code"] = s.Code
	}
	meta[Key] = v
	return nil
}

// Parse reads the signal from meta, the _meta of a tool result.
//
// It returns false when [Key] is absent, which is the normal case for a
// result that carries no signal. It returns true and an error when the key is
// present but its value is not a valid signal. Members this package does not
// know are ignored.
func Parse(meta map[string]any) (Signal, bool, error) {
	v, present := meta[Key]
	if !present {
		return Signal{}, false, nil
	}
	s, err := decode(v)
	if err == nil {
		err = s.Validate()
	}
	if err != nil {
		return Signal{}, true, err
	}
	return s, true, nil
}

func decode(v any) (Signal, error) {
	switch t := v.(type) {
	case Signal:
		return t, nil
	case *Signal:
		if t == nil {
			return Signal{}, errors.New("governance: signal is nil")
		}
		return *t, nil
	}

	// Normalize whatever the caller's JSON library produced.
	data, err := json.Marshal(v)
	if err != nil {
		return Signal{}, fmt.Errorf("governance: signal is not JSON: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return Signal{}, fmt.Errorf("governance: signal is not JSON: %w", err)
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		return Signal{}, errors.New("governance: signal must be an object")
	}

	var s Signal
	var str string
	if str, err = member(obj, "status"); err != nil {
		return Signal{}, err
	}
	s.Status = Status(str)
	if str, err = member(obj, "execution"); err != nil {
		return Signal{}, err
	}
	s.Execution = Execution(str)
	if str, err = member(obj, "appliesTo"); err != nil {
		return Signal{}, err
	}
	s.AppliesTo = AppliesTo(str)
	if s.DecisionID, err = member(obj, "decisionId"); err != nil {
		return Signal{}, err
	}
	if s.Code, err = member(obj, "code"); err != nil {
		return Signal{}, err
	}
	if r, present := obj["retryAfterMs"]; present {
		n, ok := r.(json.Number)
		if !ok {
			return Signal{}, errors.New("governance: retryAfterMs must be an integer")
		}
		ms, err := integer(n)
		if err != nil {
			return Signal{}, err
		}
		s.RetryAfterMs = &ms
	}
	return s, nil
}

// member returns a string member, or "" when it is absent.
func member(obj map[string]any, name string) (string, error) {
	v, present := obj[name]
	if !present {
		return "", nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("governance: %s must be a string", name)
	}
	return s, nil
}

// integer accepts any JSON number with an integer value, such as 30000,
// 30000.0 or 3e4, as JSON Schema's "integer" type does.
func integer(n json.Number) (int64, error) {
	if i, err := strconv.ParseInt(string(n), 10, 64); err == nil {
		return i, nil
	}
	f, err := strconv.ParseFloat(string(n), 64)
	if err != nil || f != math.Trunc(f) {
		return 0, fmt.Errorf("governance: retryAfterMs %s must be an integer", n)
	}
	if math.Abs(f) > MaxRetryAfterMs {
		return 0, fmt.Errorf("governance: retryAfterMs %s must be between 0 and %d", n, int64(MaxRetryAfterMs))
	}
	return int64(f), nil
}
