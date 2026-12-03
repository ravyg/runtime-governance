# runtime-governance

**Status: draft, tracks SEP-0000, may change.**

Reference Go package for the draft MCP extension "Runtime Governance Signals (Pause, Stop, Interruption)".

The **governance signal** is one small object that a server or gateway places in the `_meta` of a tool result when it pauses, stops or interrupts a call. It tells the client three things: whether the call ran (`execution`), whether to wait or to stop (`status`, with `retryAfterMs` for a pause), and whether the block covers one tool or every call to the server (`appliesTo`). Each signal also carries a `decisionId` that matches the enforcer's log. The signal travels on an ordinary `CallToolResult` with `isError: true`, so a client that does not know the extension still sees a failed tool call with a readable explanation.

## Install

```sh
go get github.com/ravyg/runtime-governance
```

The package name is `governance`. It uses only the standard library and has no MCP SDK dependency.

## Use

A server or gateway attaches the signal to the result's `_meta`:

```go
meta := map[string]any{}
err := governance.Attach(meta, governance.Signal{
	Status:       governance.StatusPaused,
	Execution:    governance.ExecutionNotExecuted,
	AppliesTo:    governance.AppliesToServer,
	RetryAfterMs: governance.RetryAfter(30000),
	DecisionID:   "dec_01JC2Z8M4Q",
})
// Put meta on a CallToolResult with isError true, and say in content
// whether the call ran.
```

A client reads it:

```go
sig, ok, err := governance.Parse(result.Meta)
switch {
case err != nil:
	// The key is present but the value is not a valid signal.
case !ok:
	// No signal. Handle the result as usual.
case sig.Execution == governance.ExecutionUnknown:
	// The call may have run. Do not retry it automatically.
case sig.Status == governance.StatusStopped:
	// Do not retry automatically.
default:
	// Paused. Wait *sig.RetryAfterMs milliseconds before a covered call.
}
```

## The signal

| Member | Values | Presence |
|---|---|---|
| `status` | `"paused"`, `"stopped"` | Required |
| `execution` | `"not_executed"`, `"unknown"` | Required |
| `appliesTo` | `"tool"`, `"server"` | Required |
| `retryAfterMs` | Integer milliseconds, 0 to 2^53 − 1 | Required when `status` is `"paused"`. Not allowed when `status` is `"stopped"`. |
| `decisionId` | Non-empty string | Required |
| `code` | String | Optional |

`Validate()` enforces these rules. [`schema/runtime-governance.schema.json`](schema/runtime-governance.schema.json) is the same rules as JSON Schema, and the tests check that the two agree. Members the package does not know are ignored.

## Examples

Each example is a complete response to `tools/call`.

**Paused.** The caller exceeded a rate limit. Nothing ran.

```json
{
  "jsonrpc": "2.0",
  "id": 42,
  "result": {
    "resultType": "complete",
    "isError": true,
    "content": [
      { "type": "text", "text": "Rate limit reached. The call was not run. Retry in 30 seconds." }
    ],
    "_meta": {
      "io.github.ravyg/runtime-governance": {
        "status": "paused",
        "execution": "not_executed",
        "appliesTo": "server",
        "retryAfterMs": 30000,
        "decisionId": "dec_01JC2Z8M4Q",
        "code": "velocity"
      }
    }
  }
}
```

**Stopped.** A new call arrives after the caller has been stopped. Nothing ran.

```json
{
  "jsonrpc": "2.0",
  "id": 43,
  "result": {
    "resultType": "complete",
    "isError": true,
    "content": [
      { "type": "text", "text": "This agent has been stopped by an administrator. The call was not run. Do not retry." }
    ],
    "_meta": {
      "io.github.ravyg/runtime-governance": {
        "status": "stopped",
        "execution": "not_executed",
        "appliesTo": "server",
        "decisionId": "dec_01JC31A7VD"
      }
    }
  }
}
```

**Execution unknown.** The call was running when the stop arrived, and was cut off.

```json
{
  "jsonrpc": "2.0",
  "id": 41,
  "result": {
    "resultType": "complete",
    "isError": true,
    "content": [
      { "type": "text", "text": "This call was interrupted because the agent was stopped. It may have partly run. Do not retry it without checking." }
    ],
    "_meta": {
      "io.github.ravyg/runtime-governance": {
        "status": "stopped",
        "execution": "unknown",
        "appliesTo": "server",
        "decisionId": "dec_01JC31A9K2"
      }
    }
  }
}
```

## Out of scope

Approval holds (the SEP leaves them to SEP-2848), HTTP or JSON-RPC server code, and policy engines.

## License

Apache-2.0. See [LICENSE](LICENSE).
