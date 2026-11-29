package mcp

import (
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestShape(t *testing.T) {
	env := &Envelope{Window: Window{StillFilling: true}, Completeness: Completeness{Truncated: true, RowsReturned: 200, RowsTotal: 900}}
	res := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "Visitors: 12."}}}
	shape(res, Out{Envelope: env})
	got := res.Content[0].(*sdk.TextContent).Text
	if !strings.HasPrefix(got, "Note: the window includes today") || !strings.Contains(got, "200 of 900 rows") {
		t.Fatalf("limits not on the first line: %q", got)
	}
	long := &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: strings.Repeat("row,1\n", 10_000)}}}
	shape(long, Out{})
	if l := long.Content[0].(*sdk.TextContent).Text; len(l) > maxAnswer+200 || !strings.Contains(l, "Narrow it") {
		t.Fatalf("long answer not cut: %d", len(l))
	}
}
