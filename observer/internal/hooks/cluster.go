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

func (c *Cluster) state(ctx context.Context, m *member, operation string, predicate func(*observer.State) (bool, error)) (*observer.State, error) {
	var result *observer.State
	err := wait.PollUntilContextCancel(ctx, c.PollInterval, true, func(ctx context.Context) (bool, error) {
		s, err := m.client.State(ctx)
		if err != nil {
			if transient(err) {
				return false, nil
			}
			return false, err
		}
		result = s
		if predicate == nil {
			return true, nil
		}
		return predicate(s)
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %s: %w", m.name, operation, err)
	}
	return result, nil
}

func initialized(s *observer.State) (bool, error) { return s.Initialized, nil }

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

func checkMembership(s *observer.State, expected, domain string, anchor *observer.Node) error {
	if err := checkDomain(s, expected, anchor.Name, domain); err != nil {
		return err
	}
	if !s.Initialized {
		return fmt.Errorf("member %s lost cluster state", expected)
	}
	node := s.Member(anchor.Name)
	// The stable anchor excludes role: a deliberately promoted member can be primary.
	if node == nil || node.ID != anchor.ID || node.URL != anchor.URL || !slices.Equal(node.Addresses, anchor.Addresses) {
		return fmt.Errorf("member %s has conflicting cluster membership", expected)
	}
	return nil
}

func (c *Cluster) Run(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	members := make([]member, c.Config.Peer.Members)
	defer func() {
		for _, m := range members {
			if m.client != nil {
				m.client.Close()
			}
		}
	}()
	if err := c.discover(ctx, members); err != nil {
		return err
	}
	if !members[0].state.Initialized {
		if err := c.validateInitialization(members); err != nil {
			return err
		}
		if err := c.initialize(ctx, &members[0]); err != nil {
			return err
		}
	}
	cluster, err := c.validateMembership(ctx, members)
	if err != nil {
		return err
	}
	return c.reconcile(ctx, members, cluster)
}

func (c *Cluster) discover(ctx context.Context, members []member) error {
	peer := c.Config.Peer
	for i := range members {
		m := &members[i]
		m.name = peer.MemberName(i)
		service := fmt.Sprintf("%s-web.%s.svc", peer.PodName(i), peer.Namespace)
		err := wait.PollUntilContextCancel(ctx, c.PollInterval, true, func(ctx context.Context) (bool, error) {
			addresses, err := c.Resolver.LookupIPAddr(ctx, service)
			if err != nil {
				return false, ctx.Err()
			}
			for _, address := range addresses {
				if ip := address.IP.To4(); ip != nil {
					m.ip = ip.String()
					return true, nil
				}
			}
			return false, nil
		})
		if err != nil {
			return fmt.Errorf("%s: resolve Service %s during discovery: %w", m.name, service, err)
		}
		client, err := c.NewClient(i, m.ip)
		if err != nil {
			return fmt.Errorf("%s: create discovery client: %w", m.name, err)
		}
		m.client = client
		m.state, err = c.state(ctx, m, "discover cluster state", nil)
		if err != nil {
			return err
		}
		if err := checkDomain(m.state, m.name, peer.MemberName(0), peer.Domain); err != nil {
			return err
		}
	}
	return nil
}

func (c *Cluster) validateInitialization(members []member) error {
	for _, m := range members[1:] {
		if m.state.Initialized {
			return errors.New("another member is clustered while ordinal zero is unclustered; recover membership manually")
		}
	}
	if !c.Config.AllowInitialize {
		return errors.New("ordinal zero is unclustered; initialize it explicitly or recover its saved state before retrying")
	}
	return nil
}

func (c *Cluster) initialize(ctx context.Context, bootstrap *member) error {
	domain := c.Config.Peer.Domain
	_, err := bootstrap.client.Call(ctx, "/api/admin/cluster/init", url.Values{"clusterDomain": {domain}, "primaryNodeIpAddresses": {bootstrap.ip}}, 120*time.Second)
	if err != nil {
		if !transient(err) {
			return fmt.Errorf("%s: initialize cluster: %w", bootstrap.name, err)
		}
		c.Log.Warn("init response uncertain; inspecting persisted state", "member", bootstrap.name)
	}
	bootstrap.state, err = c.state(ctx, bootstrap, "wait for cluster initialization", initialized)
	if err != nil {
		return err
	}
	return checkDomain(bootstrap.state, bootstrap.name, bootstrap.name, domain)
}

type membership struct {
	primary             *member
	primaryNode, anchor *observer.Node
}

func (c *Cluster) validateMembership(ctx context.Context, members []member) (membership, error) {
	bootstrap := &members[0]
	anchor := bootstrap.state.Member(bootstrap.name)
	if anchor == nil {
		return membership{}, errors.New("bootstrap member state does not include its stable identity")
	}
	primary := bootstrap.state.Primary()
	if primary == nil {
		return membership{}, observer.ErrInvalidState
	}
	peers := make(map[string]*member, len(members))
	for i := range members {
		peers[members[i].name] = &members[i]
	}
	active := peers[primary.Name]
	if active == nil || !slices.Contains(primary.Addresses, active.ip) {
		return membership{}, errors.New("current primary does not match an expected member's stable peer address")
	}
	activeState, err := c.state(ctx, active, "validate primary membership", nil)
	if err != nil {
		return membership{}, err
	}
	if err := checkMembership(activeState, active.name, c.Config.Peer.Domain, anchor); err != nil {
		return membership{}, err
	}
	for _, node := range activeState.Nodes {
		if peers[node.Name] == nil {
			return membership{}, errors.New("cluster contains members outside the requested StatefulSet; remove members deliberately before changing topology")
		}
	}
	for _, m := range members {
		saved := activeState.Member(m.name)
		if m.state.Initialized {
			if saved == nil || !observer.EqualNodes(m.state.Nodes, activeState.Nodes) {
				return membership{}, fmt.Errorf("member %s conflicts with the current primary's membership", m.name)
			}
			if !slices.Contains(saved.Addresses, m.ip) {
				return membership{}, fmt.Errorf("member %s has a different saved peer address", m.name)
			}
		} else if saved != nil {
			return membership{}, fmt.Errorf("registered member %s lost local cluster state; recover it explicitly", m.name)
		}
	}
	return membership{primary: active, primaryNode: primary, anchor: anchor}, nil
}

func (c *Cluster) reconcile(ctx context.Context, members []member, cluster membership) error {
	cfg := c.Config
	active := cluster.primary
	if _, err := active.client.Call(ctx, "/api/settings/set", url.Values{"zoneTransferAllowedNetworks": {cfg.Networks}, "notifyAllowedNetworks": {cfg.Networks}}, 0); err != nil {
		return fmt.Errorf("%s: update cluster settings: %w", active.name, err)
	}
	for i := range members {
		m := &members[i]
		if m.state.Initialized {
			continue
		}
		_, err := m.client.Call(ctx, "/api/admin/cluster/initJoin", url.Values{
			"secondaryNodeIpAddresses": {m.ip}, "primaryNodeUrl": {cluster.primaryNode.URL}, "primaryNodeIpAddress": {active.ip},
			"ignoreCertificateErrors": {strconv.FormatBool(!cfg.Peer.VerifyTLS)}, "primaryNodeUsername": {cfg.Peer.Username},
			"primaryNodePassword": {cfg.Password}, "primaryNodeTotp": {cfg.Peer.TOTP}}, 150*time.Second)
		if err != nil {
			if !transient(err) {
				return fmt.Errorf("%s: join cluster: %w", m.name, err)
			}
			c.Log.Warn("join response uncertain; inspecting persisted state", "member", m.name)
		}
		observed, err := c.state(ctx, m, "wait for join convergence", initialized)
		if err != nil {
			return err
		}
		if err := checkMembership(observed, m.name, cfg.Peer.Domain, cluster.anchor); err != nil {
			return err
		}
		c.Log.Info("member joined", "member", m.name)
	}
	return c.verifyConvergence(ctx, members, cluster)
}

func (c *Cluster) verifyConvergence(ctx context.Context, members []member, cluster membership) error {
	active := cluster.primary
	domain := c.Config.Peer.Domain
	final, err := c.state(ctx, active, "wait for final primary membership", initialized)
	if err != nil {
		return err
	}
	if err := checkMembership(final, active.name, domain, cluster.anchor); err != nil {
		return err
	}
	if primary := final.Primary(); len(final.Nodes) != len(members) || primary == nil || !primary.Equal(*cluster.primaryNode) {
		return errors.New("primary membership changed unexpectedly while joining; inspect state before retrying")
	}
	for _, m := range members {
		node := final.Member(m.name)
		if node == nil || !slices.Contains(node.Addresses, m.ip) {
			return errors.New("final membership has a different saved peer address")
		}
	}
	for i := range members {
		m := &members[i]
		_, err := c.state(ctx, m, "wait for membership convergence", func(s *observer.State) (bool, error) {
			if err := checkMembership(s, m.name, domain, cluster.anchor); err != nil {
				return false, err
			}
			return observer.EqualNodes(s.Nodes, final.Nodes), nil
		})
		if err != nil {
			return err
		}
	}
	c.Log.Info("cluster members verified", "members", len(members))
	return nil
}
