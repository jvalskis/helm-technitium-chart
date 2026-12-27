// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jvalskis/helm-technitium-chart/observer/internal/observer"
	"k8s.io/apimachinery/pkg/util/wait"
)

type memberClient interface {
	State(context.Context) (*observer.State, error)
	Call(context.Context, string, url.Values, time.Duration) (json.RawMessage, error)
	Close()
}
type resolver interface {
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
}
type member struct {
	name, ip string
	client   memberClient
	state    *observer.State
}

type Cluster struct {
	Config       Config
	Log          *slog.Logger
	Resolver     resolver
	PollInterval time.Duration
	NewClient    func(int, string) (memberClient, error)
}

func NewCluster(c Config, log *slog.Logger) *Cluster {
	return &Cluster{Config: c, Log: log, Resolver: &net.Resolver{PreferGo: true}, PollInterval: 3 * time.Second,
		NewClient: func(i int, ip string) (memberClient, error) {
			return observer.NewMemberClient(c.Peer, i, ip, c.Password)
		}}
}

func transient(err error) bool {
	return errors.Is(err, observer.ErrTransport) || errors.Is(err, observer.ErrResponse) || errors.Is(err, observer.ErrInvalidState)
}

func (c *Cluster) retry(ctx context.Context, operation func() error) error {
	return wait.PollUntilContextCancel(ctx, c.PollInterval, true, func(ctx context.Context) (bool, error) {
		if err := operation(); err != nil {
			if transient(err) {
				return false, nil
			}
			return false, err
		}
		return true, nil
	})
}

func (c *Cluster) state(ctx context.Context, m *member, predicate func(*observer.State) (bool, error)) (*observer.State, error) {
	var result *observer.State
	err := wait.PollUntilContextCancel(ctx, c.PollInterval, true, func(ctx context.Context) (bool, error) {
		s, err := m.client.State(ctx)
		if err != nil {
			if transient(err) {
				return false, nil
			}
			return false, err
		}
		if predicate != nil {
			ok, err := predicate(s)
			if !ok || err != nil {
				return false, err
			}
		}
		result = s
		return true, nil
	})
	return result, err
}

func checkDomain(s *observer.State, expected, bootstrap, domain string) error {
	if s.Name != expected {
		if !s.Initialized && expected == bootstrap && s.Name == strings.TrimSuffix(expected, "."+domain) {
			return errors.New("former primary left the cluster during promotion; rejoin ordinal zero as a secondary to the current primary before retrying the Helm upgrade")
		}
		return fmt.Errorf("member identity differs from expected %s", expected)
	}
	if s.Initialized && s.Domain != domain {
		return fmt.Errorf("member %s belongs to another cluster domain", expected)
	}
	return nil
}

func sameNode(a, b *observer.Node) bool {
	return a != nil && b != nil && a.ID == b.ID && a.Name == b.Name && a.URL == b.URL && a.Role == b.Role && slices.Equal(a.Addresses, b.Addresses)
}

func checkMembership(s *observer.State, expected, bootstrap, domain string, anchor *observer.Node) error {
	if err := checkDomain(s, expected, bootstrap, domain); err != nil {
		return err
	}
	if !s.Initialized {
		return fmt.Errorf("member %s lost cluster state", expected)
	}
	node := s.Member(bootstrap)
	// The stable anchor excludes role: a deliberately promoted member can be primary.
	if node == nil || node.ID != anchor.ID || node.URL != anchor.URL || !slices.Equal(node.Addresses, anchor.Addresses) {
		return fmt.Errorf("member %s has conflicting cluster membership", expected)
	}
	return nil
}

func (c *Cluster) Run(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	cfg := c.Config
	bootstrapName := cfg.Peer.MemberName(0)
	members := make([]*member, 0, cfg.Peer.Members)
	defer func() {
		for _, m := range members {
			m.client.Close()
		}
	}()
	for i := range cfg.Peer.Members {
		m := &member{name: cfg.Peer.MemberName(i)}
		err := c.retry(ctx, func() error {
			addresses, err := c.Resolver.LookupIPAddr(ctx, fmt.Sprintf("%s-web.%s.svc", cfg.Peer.PodName(i), cfg.Peer.Namespace))
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return observer.ErrTransport
			}
			for _, address := range addresses {
				if ip := address.IP.To4(); ip != nil {
					m.ip = ip.String()
					return nil
				}
			}
			return observer.ErrTransport
		})
		if err != nil {
			return err
		}
		m.client, err = c.NewClient(i, m.ip)
		if err != nil {
			return err
		}
		members = append(members, m)
		m.state, err = c.state(ctx, m, nil)
		if err != nil {
			return err
		}
		if err := checkDomain(m.state, m.name, bootstrapName, cfg.Peer.Domain); err != nil {
			return err
		}
	}
	bootstrap := members[0]
	if !bootstrap.state.Initialized {
		for _, m := range members[1:] {
			if m.state.Initialized {
				return errors.New("another member is clustered while ordinal zero is unclustered; recover membership manually")
			}
		}
		if !cfg.AllowInitialize {
			return errors.New("ordinal zero is unclustered; initialize it explicitly or recover its saved state before retrying")
		}
		_, err := bootstrap.client.Call(ctx, "/api/admin/cluster/init", url.Values{"clusterDomain": {cfg.Peer.Domain}, "primaryNodeIpAddresses": {bootstrap.ip}}, 120*time.Second)
		if err != nil {
			if !transient(err) {
				return err
			}
			c.Log.Warn("init response uncertain; inspecting persisted state")
		}
		bootstrap.state, err = c.state(ctx, bootstrap, func(s *observer.State) (bool, error) { return s.Initialized, nil })
		if err != nil {
			return err
		}
		if err := checkDomain(bootstrap.state, bootstrap.name, bootstrapName, cfg.Peer.Domain); err != nil {
			return err
		}
	}
	anchor := bootstrap.state.Member(bootstrapName)
	if anchor == nil {
		return errors.New("bootstrap member state does not include its stable identity")
	}
	primary := bootstrap.state.Primary()
	if primary == nil {
		return observer.ErrInvalidState
	}
	peers := make(map[string]*member, len(members))
	for _, m := range members {
		peers[m.name] = m
	}
	active := peers[primary.Name]
	if active == nil || !slices.Contains(primary.Addresses, active.ip) {
		return errors.New("current primary does not match an expected member's stable peer address")
	}
	activeState, err := c.state(ctx, active, nil)
	if err != nil {
		return err
	}
	check := func(s *observer.State, name string) error {
		return checkMembership(s, name, bootstrapName, cfg.Peer.Domain, anchor)
	}
	if err := check(activeState, active.name); err != nil {
		return err
	}
	for _, node := range activeState.Nodes {
		if peers[node.Name] == nil {
			return errors.New("cluster contains members outside the requested StatefulSet; remove members deliberately before changing topology")
		}
	}
	if !sameNode(activeState.Member(primary.Name), primary) {
		return errors.New("members disagree about the current primary; retry after membership converges")
	}
	// Validate all saved members before changing settings or initiating joins.
	for _, m := range members {
		saved := activeState.Member(m.name)
		if m.state.Initialized {
			if err := check(m.state, m.name); err != nil {
				return err
			}
			if !sameNode(m.state.Member(m.name), saved) {
				return fmt.Errorf("member %s conflicts with the current primary's membership", m.name)
			}
			if !sameNode(m.state.Member(primary.Name), primary) {
				return fmt.Errorf("member %s disagrees about the current primary", m.name)
			}
			if !slices.Contains(saved.Addresses, m.ip) {
				return fmt.Errorf("member %s has a different saved peer address", m.name)
			}
		} else if saved != nil {
			return fmt.Errorf("registered member %s lost local cluster state; recover it explicitly", m.name)
		}
	}
	if _, err := active.client.Call(ctx, "/api/settings/set", url.Values{"zoneTransferAllowedNetworks": {cfg.Networks}, "notifyAllowedNetworks": {cfg.Networks}}, 0); err != nil {
		return err
	}
	for _, m := range members[1:] {
		if m.state.Initialized {
			continue
		}
		_, err := m.client.Call(ctx, "/api/admin/cluster/initJoin", url.Values{
			"secondaryNodeIpAddresses": {m.ip}, "primaryNodeUrl": {primary.URL}, "primaryNodeIpAddress": {active.ip},
			"ignoreCertificateErrors": {strconv.FormatBool(!cfg.Peer.VerifyTLS)}, "primaryNodeUsername": {cfg.Peer.Username},
			"primaryNodePassword": {cfg.Password}, "primaryNodeTotp": {cfg.Peer.TOTP}}, 150*time.Second)
		if err != nil {
			if !transient(err) {
				return err
			}
			c.Log.Warn("join response uncertain; inspecting persisted state", "member", m.name)
		}
		observed, err := c.state(ctx, m, func(s *observer.State) (bool, error) { return s.Initialized, nil })
		if err != nil {
			return err
		}
		if err := check(observed, m.name); err != nil {
			return err
		}
		c.Log.Info("member joined", "member", m.name)
	}
	final, err := c.state(ctx, active, func(s *observer.State) (bool, error) { return s.Initialized, nil })
	if err != nil {
		return err
	}
	if err := check(final, active.name); err != nil {
		return err
	}
	if len(final.Nodes) != len(peers) || !sameNode(final.Member(primary.Name), primary) {
		return errors.New("primary membership changed unexpectedly while joining; inspect state before retrying")
	}
	for _, node := range final.Nodes {
		m := peers[node.Name]
		if m == nil || !slices.Contains(node.Addresses, m.ip) {
			return errors.New("final membership has a different saved peer address")
		}
	}
	for _, m := range members {
		_, err := c.state(ctx, m, func(s *observer.State) (bool, error) {
			if err := check(s, m.name); err != nil {
				return false, err
			}
			return slices.EqualFunc(s.Nodes, final.Nodes, func(a, b observer.Node) bool { return sameNode(&a, &b) }), nil
		})
		if err != nil {
			return err
		}
	}
	c.Log.Info("cluster members verified", "members", len(members))
	return nil
}
