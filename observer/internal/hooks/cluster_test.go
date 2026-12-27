// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package hooks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jvalskis/helm-technitium-chart/observer/internal/observer"
)

func fixtureConfig(count int) Config {
	return Config{Peer: observer.Config{Namespace: "test", ReleaseName: "dns", MemberBase: "dns-technitium-cluster", Domain: "cluster.example.test", Members: count, Username: "admin", TOTP: "123456", VerifyTLS: true, Port: 53443}, Password: "synthetic-only", Networks: "10.244.0.0/16"}
}

type call struct {
	ordinal int
	path    string
	form    url.Values
}
type fakeAPI struct {
	cfg               Config
	ready, registered []bool
	primary           int
	calls             []call
	lost              map[string]bool
	partialJoin       bool
	extra             bool
	stateChange       func(int, map[string]any)
	readError         error
	closed            int
	stateReads        int
	sharedIP          bool
}

type fakeClient struct {
	api     *fakeAPI
	ordinal int
}

func (a *fakeAPI) ip(i int) string {
	if a.sharedIP {
		return "127.0.0.1"
	}
	return fmt.Sprintf("10.0.0.%d", i+10)
}
func (a *fakeAPI) LookupIPAddr(ctx context.Context, name string) ([]net.IPAddr, error) {
	for i := range a.cfg.Peer.Members {
		if name == a.cfg.Peer.PodName(i)+"-web.test.svc" {
			return []net.IPAddr{{IP: net.ParseIP(a.ip(i))}}, nil
		}
	}
	return nil, errors.New("unexpected peer Service")
}
func (f *fakeClient) Close() { f.api.closed++ }
func (f *fakeClient) State(ctx context.Context) (*observer.State, error) {
	a := f.api
	a.stateReads++
	if a.readError != nil {
		return nil, a.readError
	}
	raw := map[string]any{"dnsServerDomain": a.cfg.Peer.MemberName(f.ordinal), "clusterInitialized": a.ready[f.ordinal]}
	if a.ready[f.ordinal] {
		nodes := []map[string]any{}
		for i, registered := range a.registered {
			if registered {
				role := "Secondary"
				if i == a.primary {
					role = "Primary"
				}
				nodes = append(nodes, map[string]any{"id": i + 1, "name": a.cfg.Peer.MemberName(i), "url": "https://" + a.cfg.Peer.MemberName(i) + ":53443/", "ipAddresses": []string{a.ip(i)}, "type": role, "lastSeen": strconv.Itoa(f.ordinal)})
			}
		}
		if a.extra {
			nodes = append(nodes, map[string]any{"id": 999, "name": "foreign.cluster.example.test", "url": "https://foreign.cluster.example.test:53443/", "ipAddresses": []string{"10.0.0.99"}, "type": "Secondary"})
		}
		raw["clusterDomain"], raw["clusterNodes"] = a.cfg.Peer.Domain, nodes
	}
	if a.stateChange != nil {
		a.stateChange(f.ordinal, raw)
	}
	data, _ := json.Marshal(raw)
	return observer.ParseState(data)
}
func (f *fakeClient) Call(ctx context.Context, path string, form url.Values, timeout time.Duration) (json.RawMessage, error) {
	a := f.api
	a.calls = append(a.calls, call{f.ordinal, path, form})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	switch path {
	case "/api/admin/cluster/init":
		if f.ordinal != 0 || form.Get("clusterDomain") != a.cfg.Peer.Domain || form.Get("primaryNodeIpAddresses") != a.ip(0) || timeout != 120*time.Second {
			return nil, errors.New("invalid init request")
		}
		a.ready[0], a.registered[0] = true, true
	case "/api/admin/cluster/initJoin":
		if form.Get("secondaryNodeIpAddresses") != a.ip(f.ordinal) || form.Get("primaryNodeUrl") != "https://"+a.cfg.Peer.MemberName(a.primary)+":53443/" || form.Get("primaryNodeIpAddress") != a.ip(a.primary) || form.Get("primaryNodeUsername") != "admin" || form.Get("primaryNodePassword") != a.cfg.Password || form.Get("primaryNodeTotp") != a.cfg.Peer.TOTP || form.Get("ignoreCertificateErrors") != strconv.FormatBool(!a.cfg.Peer.VerifyTLS) || timeout != 150*time.Second {
			return nil, errors.New("invalid join request")
		}
		a.registered[f.ordinal] = true
		if !a.partialJoin {
			a.ready[f.ordinal] = true
		}
	case "/api/settings/set":
		if f.ordinal != a.primary || len(form) != 2 || form.Get("zoneTransferAllowedNetworks") != a.cfg.Networks || form.Get("notifyAllowedNetworks") != a.cfg.Networks {
			return nil, errors.New("invalid settings request")
		}
	default:
		return nil, errors.New("unexpected mutation")
	}
	if a.lost[path] {
		delete(a.lost, path)
		return nil, observer.ErrTransport
	}
	return json.RawMessage(`{}`), nil
}
func fixture(count, joined int) (*fakeAPI, *Cluster) {
	cfg := fixtureConfig(count)
	a := &fakeAPI{cfg: cfg, ready: make([]bool, count), registered: make([]bool, count), lost: map[string]bool{}}
	for i := range joined {
		a.ready[i], a.registered[i] = true, true
	}
	runner := NewCluster(cfg, quietLog())
	runner.Resolver = a
	runner.PollInterval = time.Millisecond
	runner.NewClient = func(i int, ip string) (memberClient, error) {
		if ip != a.ip(i) {
			return nil, errors.New("wrong peer address")
		}
		return &fakeClient{a, i}, nil
	}
	return a, runner
}
func mutations(a *fakeAPI) []int {
	result := []int{}
	for _, call := range a.calls {
		if strings.HasPrefix(call.path, "/api/admin/cluster/init") {
			result = append(result, call.ordinal)
		}
	}
	return result
}

func TestInitializationExpansionAndRepeatedUpgrade(t *testing.T) {
	for _, test := range []struct {
		name                                  string
		count, joined                         int
		allow, unverified, lostInit, lostJoin bool
		want                                  []int
	}{
		{"authorized one member", 1, 0, true, false, false, false, []int{0}},
		{"authorized initialization and joins", 3, 0, true, false, false, false, []int{0, 1, 2}},
		{"existing membership", 3, 3, false, false, false, false, []int{}},
		{"expansion", 3, 2, false, false, false, false, []int{2}},
		{"lost init response", 1, 0, true, false, true, false, []int{0}},
		{"lost join response", 2, 1, false, false, false, true, []int{1}},
		{"explicit unverified joins", 2, 1, false, true, false, false, []int{1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, c := fixture(test.count, test.joined)
			c.Config.AllowInitialize = test.allow
			c.Config.Peer.VerifyTLS = !test.unverified
			a.cfg.Peer.VerifyTLS = !test.unverified
			if test.lostInit {
				a.lost["/api/admin/cluster/init"] = true
			}
			if test.lostJoin {
				a.lost["/api/admin/cluster/initJoin"] = true
			}
			if err := c.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(mutations(a), test.want) {
				t.Fatalf("mutations: %v, want %v", mutations(a), test.want)
			}
			for _, ready := range a.ready {
				if !ready {
					t.Fatal("member was not joined")
				}
			}
			before := len(mutations(a))
			c.Config.AllowInitialize = false
			if err := c.Run(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(mutations(a)) != before || a.closed != test.count*2 {
				t.Fatal("upgrade repeated a mutation or leaked a member client")
			}
		})
	}
}

func TestInvalidSavedStateIsRejectedBeforeMutation(t *testing.T) {
	for _, test := range []struct {
		name  string
		setup func(*fakeAPI, *Cluster)
		want  string
	}{
		{"initialization requires authorization", func(a *fakeAPI, c *Cluster) { a.ready = []bool{false, false}; a.registered = []bool{false, false} }, "initialize it explicitly"},
		{"surviving secondary", func(a *fakeAPI, c *Cluster) { a.ready[0] = false; c.Config.AllowInitialize = true }, "another member is clustered"},
		{"lost local state", func(a *fakeAPI, c *Cluster) { a.ready[1] = false }, "lost local cluster state"},
		{"unregistered initialized member", func(a *fakeAPI, c *Cluster) { a.registered[1] = false }, "conflicts with the current primary"},
		{"foreign domain", func(a *fakeAPI, c *Cluster) {
			a.stateChange = func(i int, s map[string]any) {
				if i == 1 {
					s["clusterDomain"] = "foreign.test"
				}
			}
		}, "another cluster domain"},
		{"foreign member", func(a *fakeAPI, c *Cluster) { a.extra = true }, "outside the requested StatefulSet"},
		{"different saved identity", func(a *fakeAPI, c *Cluster) {
			a.stateChange = func(i int, s map[string]any) {
				if i == 1 {
					s["clusterNodes"].([]map[string]any)[1]["id"] = 999
				}
			}
		}, "conflicts with the current primary"},
		{"wrong member name", func(a *fakeAPI, c *Cluster) {
			a.stateChange = func(i int, s map[string]any) {
				if i == 1 {
					s["dnsServerDomain"] = "foreign.test"
				}
			}
		}, "identity differs"},
		{"former primary not rejoined", func(a *fakeAPI, c *Cluster) {
			a.primary = 1
			a.ready[0], a.registered[0] = false, false
			a.stateChange = func(i int, s map[string]any) {
				if i == 0 {
					s["dnsServerDomain"] = a.cfg.Peer.PodName(0)
				}
			}
		}, "rejoin ordinal zero as a secondary"},
		{"wrong saved address", func(a *fakeAPI, c *Cluster) {
			a.stateChange = func(i int, s map[string]any) {
				s["clusterNodes"].([]map[string]any)[1]["ipAddresses"] = []string{"10.0.0.99"}
			}
		}, "different saved peer address"},
		{"authentication denied", func(a *fakeAPI, c *Cluster) { a.readError = observer.ErrAuth }, "authentication denied"},
		{"certificate failure", func(a *fakeAPI, c *Cluster) { a.readError = observer.ErrCertificate }, "certificate verification failed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, c := fixture(2, 2)
			test.setup(a, c)
			err := c.Run(context.Background())
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %s", err, test.want)
			}
			if len(a.calls) != 0 {
				t.Fatal("changed settings or membership before completing validation")
			}
		})
	}
}

func TestExpansionRejectsDisagreementAboutThirdMemberBeforeWriting(t *testing.T) {
	api, cluster := fixture(4, 3)
	api.stateChange = func(ordinal int, state map[string]any) {
		if ordinal == 1 {
			// Only member 1's view of member 2 is stale during discovery.
			state["clusterNodes"].([]map[string]any)[2]["id"] = 999
			api.stateChange = nil
		}
	}

	err := cluster.Run(context.Background())
	for _, write := range api.calls {
		t.Errorf("unexpected write to %s on member %d", write.path, write.ordinal)
	}
	if err == nil || !strings.Contains(err.Error(), "conflicts with the current primary's membership") {
		t.Fatalf("expected a membership conflict before expansion, got %v", err)
	}
}

func TestPromotedPrimaryReceivesSettings(t *testing.T) {
	a, c := fixture(2, 2)
	a.primary = 1
	if err := c.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(a.calls) != 1 || a.calls[0].ordinal != 1 || a.calls[0].path != "/api/settings/set" {
		t.Fatal("did not use the observed primary")
	}
}

func TestPartialJoinRequiresExplicitRecovery(t *testing.T) {
	a, c := fixture(2, 1)
	a.partialJoin = true
	a.lost["/api/admin/cluster/initJoin"] = true
	requireHookTimeout(t, c, 1, "wait for join convergence")
	if len(mutations(a)) != 1 {
		t.Fatal("uncertain join was blindly retried")
	}
	a.calls = nil
	a.partialJoin = false
	if err := c.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "lost local cluster state") {
		t.Fatal("partial join did not require recovery")
	}
	if len(a.calls) > 0 {
		t.Fatal("retry mutated partially joined member")
	}
}

func TestUnavailablePeerNeverAuthorizesInitialization(t *testing.T) {
	a, c := fixture(2, 0)
	c.Config.AllowInitialize = true
	a.readError = observer.ErrTransport
	requireHookTimeout(t, c, 0, "discover cluster state")
	if a.closed != 1 {
		t.Fatalf("closed %d clients after discovery failed, want 1", a.closed)
	}
	if len(a.calls) > 0 {
		t.Fatal("unreachable peers authorized initialization")
	}
}

func TestDiscoveryClosesOpenedClientsOnSetupFailure(t *testing.T) {
	a, c := fixture(2, 0)
	newClient := c.NewClient
	c.NewClient = func(i int, ip string) (memberClient, error) {
		if i == 1 {
			return (*fakeClient)(nil), observer.ErrCertificate
		}
		return newClient(i, ip)
	}
	requireOperationError(t, c.Run(t.Context()), observer.ErrCertificate, a.cfg.Peer.MemberName(1), "create discovery client")
	if a.closed != 1 {
		t.Fatalf("closed %d clients after setup failed, want 1", a.closed)
	}
}

func TestMembershipConvergenceTimeoutNamesLaggingMember(t *testing.T) {
	a, c := fixture(2, 2)
	a.stateChange = func(i int, state map[string]any) {
		if i == 1 && len(a.calls) > 0 {
			state["clusterNodes"].([]map[string]any)[1]["id"] = 99
		}
	}
	requireHookTimeout(t, c, 1, "wait for membership convergence")
}

func requireHookTimeout(t *testing.T, c *Cluster, ordinal int, operation string) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*c.PollInterval)
		defer cancel()
		requireOperationError(t, c.Run(ctx), context.DeadlineExceeded, c.Config.Peer.MemberName(ordinal), operation)
	})
}

func requireOperationError(t *testing.T, err, cause error, member, operation string) {
	t.Helper()
	if !errors.Is(err, cause) || !strings.Contains(err.Error(), member) || !strings.Contains(err.Error(), operation) {
		t.Fatalf("got %v, want %v with member %q and operation %q", err, cause, member, operation)
	}
}

type blockedResolver struct{}

func (blockedResolver) LookupIPAddr(ctx context.Context, name string) ([]net.IPAddr, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func TestDiscoveryCancellation(t *testing.T) {
	a, c := fixture(1, 0)
	c.Resolver = blockedResolver{}
	c.Config.AllowInitialize = true
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	requireOperationError(t, c.Run(ctx), context.Canceled, a.cfg.Peer.MemberName(0), "resolve Service")
	if len(a.calls) > 0 {
		t.Fatal("cancelled hook mutated membership")
	}
}
