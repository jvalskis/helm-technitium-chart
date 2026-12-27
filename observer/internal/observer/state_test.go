// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package observer

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

func testConfig() Config {
	return Config{Namespace: "test", ReleaseName: "dns", MemberBase: "dns-technitium-cluster", Domain: "cluster.example.test", Members: 3, LeaseName: "observer", PodUID: "observer-pod", Username: "admin", VerifyTLS: true}
}

func testState(c Config, ordinal, primary int, members []int, ips []string) *State {
	s := &State{Initialized: true, Name: c.MemberName(ordinal), Domain: c.Domain}
	for _, i := range members {
		role := "Secondary"
		if i == primary {
			role = "Primary"
		}
		s.Nodes = append(s.Nodes, Node{ID: int64(i + 1), Name: c.MemberName(i), URL: "https://" + c.MemberName(i) + ":53443/", Addresses: []string{ips[i]}, Role: role})
	}
	return s
}

func stateJSON(s *State) []byte {
	nodes := make([]map[string]any, 0, len(s.Nodes))
	for _, node := range s.Nodes {
		nodes = append(nodes, map[string]any{"id": node.ID, "name": node.Name, "url": node.URL, "ipAddresses": node.Addresses, "type": node.Role, "lastSeen": "ignored telemetry"})
	}
	data, _ := json.Marshal(map[string]any{"clusterInitialized": s.Initialized, "dnsServerDomain": s.Name, "clusterDomain": s.Domain, "clusterNodes": nodes})
	return data
}

func TestChoosePrimary(t *testing.T) {
	c := testConfig()
	ips := []string{"10.0.0.10", "10.0.0.11", "10.0.0.12"}
	makeStates := func() []*State {
		return []*State{testState(c, 0, 0, []int{0, 1, 2}, ips), testState(c, 1, 0, []int{0, 1, 2}, ips), testState(c, 2, 0, []int{0, 1, 2}, ips)}
	}
	tests := []struct {
		name    string
		members int
		modify  func([]*State) []*State
		want    string
	}{
		{"verified majority", 3, func(s []*State) []*State { return s }, c.PodName(0)},
		{"missing secondary", 3, func(s []*State) []*State { s[2] = nil; return s }, c.PodName(0)},
		{"no self observation", 3, func(s []*State) []*State { s[0] = nil; return s }, ""},
		{"insufficient votes", 3, func(s []*State) []*State { s[1] = nil; s[2] = nil; return s }, ""},
		{"disagreeing primary", 3, func(s []*State) []*State { s[1] = testState(c, 1, 1, []int{0, 1, 2}, ips); return s }, ""},
		{"foreign domain", 3, func(s []*State) []*State { s[2].Domain = "foreign.test"; return s }, ""},
		{"foreign identity", 3, func(s []*State) []*State { s[2].Name = "foreign.test"; return s }, ""},
		{"wrong stable address", 3, func(s []*State) []*State { s[0].Nodes[0].Addresses = []string{"10.0.0.99"}; return s }, ""},
		{"foreign member", 3, func(s []*State) []*State {
			for _, item := range s {
				item.Nodes = append(item.Nodes, Node{ID: 99, Name: "foreign.test", URL: "https://foreign.test/", Addresses: []string{"10.0.0.99"}, Role: "Secondary"})
			}
			return s
		}, ""},
		{"promotion after detached primary", 3, func(s []*State) []*State {
			return []*State{{Name: "old", Initialized: false}, testState(c, 1, 1, []int{1, 2}, ips), testState(c, 2, 1, []int{1, 2}, ips)}
		}, c.PodName(1)},
		{"two members need both votes", 2, func(s []*State) []*State { return []*State{{Initialized: false}, testState(c, 1, 1, []int{1}, ips)} }, ""},
		{"one native member", 1, func(s []*State) []*State { return []*State{testState(c, 0, 0, []int{0}, ips)} }, c.PodName(0)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			cfg := c
			cfg.Members = test.members
			states := test.modify(makeStates())
			if got := ChoosePrimary(cfg, states, ips[:test.members]); got != test.want {
				t.Fatalf("primary = %q, want %q", got, test.want)
			}
		})
	}
}

func TestParseState(t *testing.T) {
	c := testConfig()
	original := stateJSON(testState(c, 0, 0, []int{0, 1, 2}, []string{"10.0.0.10", "10.0.0.11", "10.0.0.12"}))
	s, err := ParseState(original)
	if err != nil || s.Primary().Name != c.MemberName(0) {
		t.Fatalf("valid state rejected: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(original, &raw); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		change func(map[string]any)
	}{
		{"missing initialization", func(m map[string]any) { delete(m, "clusterInitialized") }},
		{"incorrect initialization type", func(m map[string]any) { m["clusterInitialized"] = "true" }},
		{"missing domain", func(m map[string]any) { delete(m, "clusterDomain") }},
		{"duplicate node", func(m map[string]any) { nodes := m["clusterNodes"].([]any); nodes[1] = nodes[0] }},
		{"non-integer ID", func(m map[string]any) { m["clusterNodes"].([]any)[0].(map[string]any)["id"] = true }},
		{"HTTP node URL", func(m map[string]any) { m["clusterNodes"].([]any)[0].(map[string]any)["url"] = "http://peer.test/" }},
		{"missing primary", func(m map[string]any) { m["clusterNodes"].([]any)[0].(map[string]any)["type"] = "Secondary" }},
		{"multiple primaries", func(m map[string]any) { m["clusterNodes"].([]any)[1].(map[string]any)["type"] = "Primary" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			var value map[string]any
			_ = json.Unmarshal(original, &value)
			test.change(value)
			data, _ := json.Marshal(value)
			if _, err := ParseState(data); err == nil {
				t.Fatal("malformed membership was accepted")
			}
		})
	}
	// Canonicalization ignores response ordering and per-node telemetry.
	var reversed map[string]any
	_ = json.Unmarshal(original, &reversed)
	nodes := reversed["clusterNodes"].([]any)
	slices.Reverse(nodes)
	encoded, _ := json.Marshal(reversed)
	other, err := ParseState(encoded)
	if err != nil || !EqualNodes(s.Nodes, other.Nodes) {
		t.Fatal("membership ordering changed the decision")
	}
	if _, err := ParseState([]byte(`{"dnsServerDomain":"old","clusterInitialized":false}`)); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{`null`, `[]`, `{`, fmt.Sprintf(`{"clusterInitialized":true,"dnsServerDomain":%q}`, c.MemberName(0))} {
		if _, err := ParseState([]byte(value)); err == nil {
			t.Fatalf("invalid state accepted: %s", value)
		}
	}
}
