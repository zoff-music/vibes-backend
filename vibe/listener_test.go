package vibe

import "testing"

func TestClassifyListener(t *testing.T) {
	type clientTest struct {
		name    string
		session SessionPayload
		agent   string
		client  ListenerClient
		device  ListenerDevice
	}
	tests := []clientTest{
		{"mobile browser", SessionPayload{}, "Mozilla/5.0 (Linux; Android 14)", ListenerWeb, DeviceAndroid},
		{"iOS browser", SessionPayload{}, "Mozilla/5.0 (iPhone; CPU iPhone OS)", ListenerWeb, DeviceIOS},
		{"iOS app", SessionPayload{}, "Zoff/123 CFNetwork/1 Darwin/2", ListenerMobile, DeviceIOS},
		{"desktop", SessionPayload{}, "Mozilla/5.0 (Windows NT 10.0) ZoffDesktop/2", ListenerDesktop, DeviceWindows},
		{"Samsung TV", SessionPayload{}, "Mozilla/5.0 (SMART-TV; Linux; Tizen 7.0)", ListenerTV, DeviceTizen},
		{"Android TV", SessionPayload{}, "ZoffTV/1 (Android TV 12)", ListenerTV, DeviceAndroidTV},
		{"ambiguous network library", SessionPayload{}, "okhttp/4.1", ListenerOkHTTP, DeviceUnknown},
		{"embed", SessionPayload{Embed: true}, "Mozilla/5.0 (Macintosh)", ListenerEmbed, DeviceMacOS},
		{"unrecognized", SessionPayload{}, "custom", ListenerUnknown, DeviceUnknown},
		{"spoofed MCP", SessionPayload{}, "MCP", ListenerUnknown, DeviceUnknown},
		{"signed MCP", SessionPayload{MCP: true}, "Mozilla/5.0", ListenerMCP, DeviceUnknown},
		{"spoofed cast", SessionPayload{}, "cast", ListenerUnknown, DeviceUnknown},
		{"receiver", SessionPayload{AuthType: "cast"}, "Mozilla/5.0", ListenerCast, DeviceUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ListenerConnection{Client: ListenerDesktop, Device: DeviceLinux}
			got.Classify(tt.session, tt.agent)
			if got.Client != tt.client || got.Device != tt.device {
				t.Fatalf("unexpected connection: %+v", got)
			}
		})
	}
}
