// Test fixture for UI SDK integration. Exercises the real Go Relay against a deterministic platform HTTP stub.
package main

import (
	"context"
	"fmt"
	"io"
	sdk "media_agent/packages/platform-go-sdk"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
)

func main() {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			_, _ = io.WriteString(w, `{"access_token":"mac_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","expires_in":3600}`)
		case r.URL.Path == "/apps/v1/chat/sessions":
			if r.Method == "POST" {
				_, _ = io.WriteString(w, `{"id":"owned","workspace_id":"trusted","title":"UI fixture"}`)
			} else {
				_, _ = io.WriteString(w, `{"sessions":[{"id":"owned","workspace_id":"trusted","status":"active","chat_status":"human"}]}`)
			}
		case strings.HasSuffix(r.URL.Path, "/messages"):
			_, _ = io.WriteString(w, `{"messages":[{"id":"message","turn_id":"turn","role":"assistant","content_json":"[{\"type\":\"text\",\"text\":\"Go Relay history\"}]","sequence":1}]}`)
		case strings.HasSuffix(r.URL.Path, "/requests"):
			_, _ = io.WriteString(w, `{"requests":[{"request_id":"request","turn_id":"turn","request_type":"confirm","payload_json":"{\"question\":\"Continue?\"}","status":"pending","created_at":1}]}`)
		case strings.HasSuffix(r.URL.Path, "/resolve"):
			_, _ = io.WriteString(w, `{"request_id":"request","turn_id":"turn","request_type":"confirm","payload_json":"{\"question\":\"Continue?\"}","response_json":"{\"confirmed\":true}","status":"resolved","created_at":1}`)
		case strings.HasSuffix(r.URL.Path, "/events"):
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "id: 4\ndata: {\"type\":\"turn.completed\"}\n\n")
		case strings.HasSuffix(r.URL.Path, "/turns"), strings.HasSuffix(r.URL.Path, "/interrupt"):
			_, _ = io.WriteString(w, `{"turn_id":"turn","status":"running"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	c, err := sdk.New(sdk.Config{BaseURL: upstream.URL, ClientID: "fixture", ClientSecret: "fixture-only"})
	if err != nil {
		panic(err)
	}
	user, err := c.As("fixture", "team", sdk.WorkspaceRead, sdk.SessionChat)
	if err != nil {
		panic(err)
	}
	relay, err := sdk.NewRelay(sdk.RelayConfig{Prefix: "/relay", Origin: "http://business.test", Authenticate: func(r *http.Request) (context.Context, error) {
		if r.Header.Get("Cookie") != "app-session=fixture" {
			return nil, fmt.Errorf("not authenticated")
		}
		return r.Context(), nil
	}, Resolve: func(ctx context.Context, key string) (*sdk.UserClient, string, error) {
		if key != "me" {
			return nil, "", fmt.Errorf("unknown key")
		}
		return user, "trusted", nil
	}})
	if err != nil {
		panic(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	fmt.Printf("http://%s\n", listener.Addr())
	_ = http.Serve(listener, relay)
}
