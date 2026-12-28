package vibe

import "testing"

func TestListenerClientForStream(t *testing.T) {
	type clientTest struct {
		name            string
		session         SessionPayload
		reported, agent string
		expected        ListenerClient
	}
	tests := []clientTest{
		{"mobile", SessionPayload{}, "mobile", "", ListenerMobile},
		{"legacy desktop", SessionPayload{}, "", "ZoffDesktop/2", ListenerDesktop},
		{"unknown", SessionPayload{}, "custom", "", ListenerUnknown},
		{"spoofed MCP", SessionPayload{}, "mcp", "", ListenerUnknown},
		{"signed MCP", SessionPayload{MCP: true}, "web", "", ListenerMCP},
		{"spoofed cast", SessionPayload{}, "cast", "", ListenerUnknown},
		{"receiver", SessionPayload{AuthType: "cast"}, "web", "", ListenerCast},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ListenerClientForStream(tt.session, tt.reported, tt.agent)
			if got != tt.expected {
				t.Fatalf("got %s, want %s", got, tt.expected)
			}
		})
	}
}
