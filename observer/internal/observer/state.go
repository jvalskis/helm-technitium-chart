// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package observer

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"sort"
)

var ErrInvalidState = errors.New("invalid Technitium cluster state")
var errAmbiguousPrimary = fmt.Errorf("%w: expected exactly one primary", ErrInvalidState)

type Node struct {
	ID        int64
	Name, URL string
	Addresses []string
	Role      string
}

type State struct {
	Initialized  bool
	Name, Domain string
	Nodes        []Node
}

func ParseState(data []byte) (*State, error) {
	var raw struct {
		Initialized *bool  `json:"clusterInitialized"`
		Name        string `json:"dnsServerDomain"`
		Domain      string `json:"clusterDomain"`
		Nodes       []struct {
			ID        *int64   `json:"id"`
			Name      string   `json:"name"`
			URL       string   `json:"url"`
			Addresses []string `json:"ipAddresses"`
			Role      string   `json:"type"`
		} `json:"clusterNodes"`
	}
	if json.Unmarshal(data, &raw) != nil || raw.Initialized == nil || raw.Name == "" {
		return nil, ErrInvalidState
	}
	s := &State{Initialized: *raw.Initialized, Name: raw.Name, Domain: raw.Domain}
	if !s.Initialized {
		return s, nil
	}
	if s.Domain == "" || len(raw.Nodes) == 0 {
		return nil, ErrInvalidState
	}
	names, ids := map[string]bool{}, map[int64]bool{}
	for _, node := range raw.Nodes {
		u, err := url.Parse(node.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || node.ID == nil || node.Name == "" ||
			(node.Role != "Primary" && node.Role != "Secondary") || len(node.Addresses) == 0 {
			return nil, ErrInvalidState
		}
		if names[node.Name] || ids[*node.ID] {
			return nil, ErrInvalidState
		}
		for _, address := range node.Addresses {
			if address == "" {
				return nil, ErrInvalidState
			}
		}
		names[node.Name], ids[*node.ID] = true, true
		sort.Strings(node.Addresses)
		s.Nodes = append(s.Nodes, Node{ID: *node.ID, Name: node.Name, URL: node.URL, Addresses: node.Addresses, Role: node.Role})
	}
	sort.Slice(s.Nodes, func(i, j int) bool { return s.Nodes[i].Name < s.Nodes[j].Name })
	if s.Primary() == nil {
		return nil, errAmbiguousPrimary
	}
	return s, nil
}

func (s *State) Primary() *Node {
	var primary *Node
	for i := range s.Nodes {
		if s.Nodes[i].Role == "Primary" {
			if primary != nil {
				return nil
			}
			primary = &s.Nodes[i]
		}
	}
	return primary
}

func (s *State) Member(name string) *Node {
	for i := range s.Nodes {
		if s.Nodes[i].Name == name {
			return &s.Nodes[i]
		}
	}
	return nil
}

// Equal compares all fields of two normalized membership records.
func (a Node) Equal(b Node) bool {
	return a.ID == b.ID && a.Name == b.Name && a.URL == b.URL && a.Role == b.Role && slices.Equal(a.Addresses, b.Addresses)
}

// EqualNodes compares complete membership records normalized by ParseState.
func EqualNodes(a, b []Node) bool {
	return slices.EqualFunc(a, b, Node.Equal)
}

// ChoosePrimary requires agreement by every available, initialized voter, a
// strict majority of configured members, and the primary's own observation.
func ChoosePrimary(c Config, states []*State, ips []string) string {
	if len(states) != c.Members || len(ips) != c.Members {
		return ""
	}
	expected := make(map[string]int, c.Members)
	for i := range c.Members {
		expected[c.MemberName(i)] = i
	}
	votes := make(map[int]*State, c.Members)
	var canonical *State
	for i, state := range states {
		if state == nil || !state.Initialized {
			continue
		}
		if state.Name != c.MemberName(i) || state.Domain != c.Domain || state.Primary() == nil {
			return ""
		}
		for _, member := range state.Nodes {
			if _, ok := expected[member.Name]; !ok {
				return ""
			}
		}
		own := state.Member(state.Name)
		if own == nil || ips[i] == "" || !slices.Contains(own.Addresses, ips[i]) {
			return ""
		}
		if canonical != nil && !EqualNodes(canonical.Nodes, state.Nodes) {
			return ""
		}
		canonical, votes[i] = state, state
	}
	if len(votes) < c.Members/2+1 {
		return ""
	}
	primary := canonical.Primary()
	ordinal, ok := expected[primary.Name]
	if !ok || votes[ordinal] == nil || ips[ordinal] == "" || !slices.Contains(primary.Addresses, ips[ordinal]) {
		return ""
	}
	return c.PodName(ordinal)
}
