// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jvalskis/helm-technitium-chart/observer/internal/observer"
)

// Exercise the real transport, login, POST forms and state parser together with
// the hook. Partial mutation responses simulate a server that committed an init
// or join before the response was lost.
func TestHookOverHTTPSRecoversUncertainMutations(t *testing.T) {
	a, _ := fixture(3, 0)
	a.sharedIP = true
	a.cfg.Peer.VerifyTLS = false
	a.lost["/api/admin/cluster/init"], a.lost["/api/admin/cluster/initJoin"] = true, true
	var mu sync.Mutex
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		ordinal := -1
		for i := range a.cfg.Peer.Members {
			if r.TLS.ServerName == a.cfg.Peer.MemberName(i) {
				ordinal = i
			}
		}
		if ordinal < 0 {
			t.Error("request did not use a member's TLS DNS identity")
			w.WriteHeader(403)
			return
		}
		if r.URL.Path == "/api/user/login" {
			if err := r.ParseForm(); err != nil || r.Method != "POST" || r.Form.Get("user") != "admin" || r.Form.Get("pass") != a.cfg.Password || r.Form.Get("totp") != a.cfg.Peer.TOTP {
				t.Error("invalid login form")
				w.WriteHeader(403)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "token": "synthetic-session"})
			return
		}
		if r.Header.Get("Authorization") != "Bearer synthetic-session" {
			t.Error("request did not authenticate with its session")
			w.WriteHeader(403)
			return
		}
		client := fakeClient{a, ordinal}
		if r.URL.Path == "/api/admin/cluster/state" {
			if r.Method != "GET" {
				t.Error("state observation mutated the API")
			}
			s, err := client.State(r.Context())
			if err != nil {
				t.Error(err)
				w.WriteHeader(500)
				return
			}
			state := map[string]any{"clusterInitialized": s.Initialized, "dnsServerDomain": s.Name, "clusterDomain": s.Domain}
			nodes := []map[string]any{}
			for _, node := range s.Nodes {
				nodes = append(nodes, map[string]any{"id": node.ID, "name": node.Name, "url": node.URL, "ipAddresses": node.Addresses, "type": node.Role})
			}
			state["clusterNodes"] = nodes
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "response": state})
			return
		}
		if r.Method != "POST" || r.ParseForm() != nil {
			t.Error("mutation was not a form POST")
			w.WriteHeader(400)
			return
		}
		timeout := time.Duration(0)
		switch r.URL.Path {
		case "/api/admin/cluster/init":
			timeout = 120 * time.Second
		case "/api/admin/cluster/initJoin":
			timeout = 150 * time.Second
		}
		_, err := client.Call(r.Context(), r.URL.Path, r.PostForm, timeout)
		if errors.Is(err, observer.ErrTransport) {
			_, _ = io.WriteString(w, `{"status":"ok"`)
			return
		}
		if err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	}))
	defer server.Close()
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cfg := a.cfg
	cfg.Peer.Port, err = strconv.Atoi(port)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Peer.RequestTimeout = time.Second
	cfg.AllowInitialize = true
	c := NewCluster(cfg, quietLog())
	c.Resolver = a
	c.PollInterval = time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Run(ctx); err != nil {
		t.Fatal(err)
	}
	c.Config.AllowInitialize = false
	if err := c.Run(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(mutations(a), []int{0, 1, 2}) {
		t.Fatalf("init/join attempts = %v", mutations(a))
	}
}
