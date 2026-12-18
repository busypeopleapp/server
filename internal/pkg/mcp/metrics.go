package mcp

//go:generate bptool go-enum -t ../metrics/metrics_template.tpl --output-suffix=.enum --no-iota

// OtherTool is the tool label of the metrics for any name the server did
// not register as a tool.
const OtherTool = "other"

// RequestsMetric are the metrics of the MCP requests, which the REST
// metrics do not measure: the MCP server is served before the REST router.
// See README.md.
// metrics: mcp/requests
/*
ENUM(
total  // counter[status:int]: MCP requests answered, by HTTP status (401 and 403 included)
).
*/
type RequestsMetric string

// ToolsMetric are the metrics of the tool calls. See README.md.
// metrics: mcp/tools
/*
ENUM(
calls_total       // counter[tool,outcome]{200}: Tool calls, by registered tool (other for any other name) and outcome: ok, error, denied or rate_limited
duration_seconds  // histogram[tool](0.01,0.05,0.25,1,5,30): Time to run a tool call
).
*/
type ToolsMetric string
