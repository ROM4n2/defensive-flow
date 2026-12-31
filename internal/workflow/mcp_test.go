package workflow

import "testing"

func TestValidateExternalMCPServer(t *testing.T) {
	cases := []struct {
		name    string
		srv     ExternalMCPServer
		wantErr bool
	}{
		{name: "valid stdio", srv: ExternalMCPServer{Name: "ctx7", Transport: MCPTransportStdio, Command: "npx", Args: []string{"-y", "@upstash/context7-mcp"}}},
		{name: "valid http", srv: ExternalMCPServer{Name: "docs", Transport: MCPTransportHTTP, URL: "https://example.com/mcp"}},
		{name: "valid sse", srv: ExternalMCPServer{Name: "stream", Transport: MCPTransportSSE, URL: "http://127.0.0.1:8080/sse"}},
		{name: "empty name", srv: ExternalMCPServer{Transport: MCPTransportStdio, Command: "node"}, wantErr: true},
		{name: "reserved name", srv: ExternalMCPServer{Name: "DFS-Flow", Transport: MCPTransportHTTP, URL: "http://127.0.0.1:9000/mcp"}, wantErr: true},
		{name: "bad transport", srv: ExternalMCPServer{Name: "x", Transport: "grpc", URL: "http://127.0.0.1:9"}, wantErr: true},
		{name: "stdio empty cmd", srv: ExternalMCPServer{Name: "x", Transport: MCPTransportStdio}, wantErr: true},
		{name: "http non-http scheme", srv: ExternalMCPServer{Name: "x", Transport: MCPTransportHTTP, URL: "file:///tmp/x"}, wantErr: true},
		{name: "http missing host", srv: ExternalMCPServer{Name: "x", Transport: MCPTransportHTTP, URL: "https:///mcp"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateExternalMCPServer(tc.srv)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ValidateExternalMCPServer(%+v) err=%v wantErr=%v", tc.srv, err, tc.wantErr)
			}
		})
	}
}
