// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package observer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	clocktesting "k8s.io/utils/clock/testing"
)

func quietLog() *slog.Logger                  { return slog.New(slog.NewJSONHandler(io.Discard, nil)) }
func noLeadershipError(context.Context) error { return nil }

type fixedResolver struct {
	err   error
	calls *atomic.Int32
}

func (r fixedResolver) LookupIPAddr(ctx context.Context, _ string) ([]net.IPAddr, error) {
	if r.calls != nil {
		r.calls.Add(1)
	}
	if r.err != nil {
		return nil, r.err
	}
	return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
}

type stoppedResolver struct{}

func (stoppedResolver) LookupIPAddr(ctx context.Context, _ string) ([]net.IPAddr, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func newTestController(t *testing.T, c Config, k *testKube) *Controller {
	t.Helper()
	client, err := coreclient.NewForConfig(k.config())
	if err != nil {
		t.Fatal(err)
	}
	controller := NewController(c, client.Pods(c.Namespace), noLeadershipError, quietLog())
	controller.term = "test"
	return controller
}

func waitFor(t *testing.T, predicate func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if predicate() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition did not converge")
}

func TestReconciliation(t *testing.T) {
	for _, test := range []struct {
		name                                string
		desired                             string
		oldPrimary, newPrimary, terminating int
		fail                                bool
		want                                string
		wantPatches                         int
	}{
		{"remove before assign", "dns-technitium-cluster-1", 0, 1, -1, false, "dns-technitium-cluster-1", 2},
		{"unchanged observation", "dns-technitium-cluster-0", 0, 0, -1, false, "dns-technitium-cluster-0", 0},
		{"uncertain state clears routing", "", 0, -1, -1, false, "", 1},
		{"terminating primary is excluded", "dns-technitium-cluster-0", 0, -1, 0, false, "", 1},
		{"missing target clears routing", "missing", 0, -1, -1, false, "", 1},
		{"failed removal blocks assignment", "dns-technitium-cluster-1", 0, -1, -1, true, "", 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := testConfig()
			k := newTestKube(t, c)
			k.mu.Lock()
			k.pods[c.PodName(test.oldPrimary)].Labels[RoleKey] = "primary"
			k.failPatch = test.fail
			if test.terminating >= 0 {
				now := metav1.Now()
				k.pods[c.PodName(test.terminating)].DeletionTimestamp = &now
			}
			k.mu.Unlock()
			controller := newTestController(t, c, k)
			pods, err := controller.readPods(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			_, desired, err := controller.reconcilePods(context.Background(), pods, test.desired)
			if (err != nil) != test.fail {
				t.Fatalf("unexpected reconciliation error: %v", err)
			}
			if desired != test.want || k.patchCount() != test.wantPatches {
				t.Fatalf("desired/patches = %q/%d", desired, k.patchCount())
			}
			if test.fail && k.pod(c.PodName(1)).Labels[RoleKey] != "" {
				t.Fatal("new primary assigned after failed removal")
			}
			if test.newPrimary == 1 && !slices.Equal(k.patchNames(), []string{c.PodName(0), c.PodName(1)}) {
				t.Fatal("labels were not removed before assignment")
			}
		})
	}
}

func TestPodOwnershipAndAbsence(t *testing.T) {
	c := testConfig()
	k := newTestKube(t, c)
	controller := newTestController(t, c, k)
	k.mu.Lock()
	delete(k.pods, c.PodName(2))
	k.mu.Unlock()
	pods, err := controller.readPods(context.Background())
	if err != nil || len(pods) != 2 {
		t.Fatal("missing Pod was not tolerated")
	}
	k.mu.Lock()
	k.pods[c.PodName(0)].OwnerReferences[0].Name = "foreign"
	k.mu.Unlock()
	if _, err := controller.readPods(context.Background()); err == nil {
		t.Fatal("foreign ownership accepted")
	}
}

func TestFencingRejectsDelayedWrites(t *testing.T) {
	for _, sameHolder := range []bool{false, true} {
		t.Run(map[bool]string{false: "new leader", true: "same holder retries"}[sameHolder], func(t *testing.T) {
			c := testConfig()
			k := newTestKube(t, c)
			old := newTestController(t, c, k)
			pods, err := old.readPods(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			started, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			defer once.Do(func() { close(release) })
			var delayed atomic.Bool
			k.mu.Lock()
			k.beforePatch = func(name string) {
				if name == c.PodName(0) && delayed.CompareAndSwap(false, true) {
					close(started)
					<-release
				}
			}
			k.mu.Unlock()
			result := make(chan error, 1)
			go func() { result <- old.patchRole(context.Background(), pods[c.PodName(0)], true) }()
			<-started
			fresh := newTestController(t, c, k)
			fresh.term = "next-observation-term"
			if sameHolder {
				fresh = old
				fresh.term = "same-holder-new-term"
			}
			current, err := fresh.readPods(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if err := fresh.fencePods(context.Background(), current); err != nil {
				t.Fatal(err)
			}
			if _, _, err := fresh.reconcilePods(context.Background(), current, c.PodName(1)); err != nil {
				t.Fatal(err)
			}
			once.Do(func() { close(release) })
			if err := <-result; err == nil {
				t.Fatal("API accepted stale patch after fencing")
			}
			if k.pod(c.PodName(0)).Labels[RoleKey] != "" || k.pod(c.PodName(1)).Labels[RoleKey] != "primary" {
				t.Fatal("delayed request changed the selected primary")
			}
		})
	}
}

func TestUIDReplacementRejectsOldSnapshot(t *testing.T) {
	c := testConfig()
	k := newTestKube(t, c)
	controller := newTestController(t, c, k)
	pods, _ := controller.readPods(context.Background())
	k.mu.Lock()
	k.pods[c.PodName(0)].UID = "replacement"
	k.mu.Unlock()
	if err := controller.patchRole(context.Background(), pods[c.PodName(0)], true); err == nil {
		t.Fatal("old Pod UID accepted")
	}
}

func TestLeadershipLossBlocksWrites(t *testing.T) {
	c := testConfig()
	k := newTestKube(t, c)
	controller := newTestController(t, c, k)
	pods, _ := controller.readPods(context.Background())
	controller.CheckLeadership = func(context.Context) error { return ErrLeadershipLost }
	if _, _, err := controller.reconcilePods(context.Background(), pods, c.PodName(0)); !errors.Is(err, ErrLeadershipLost) {
		t.Fatal(err)
	}
	if k.patchCount() != 0 {
		t.Fatal("lost leader wrote Pod labels")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	controller.CheckLeadership = noLeadershipError
	if _, _, err := controller.reconcilePods(ctx, pods, c.PodName(0)); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func observedFixture(t *testing.T) (Config, *testKube, *Controller) {
	t.Helper()
	c := testConfig()
	c.Members = 1
	c.TokenAuth = true
	c, _ = tlsFixture(t, c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		credential, err := os.ReadFile(c.CredentialFile)
		if err != nil || r.Header.Get("Authorization") != "Bearer "+string(credential) {
			http.Error(w, "denied", http.StatusForbidden)
			return
		}
		okState(w, c, 0)
	}), []string{c.MemberName(0)}, false)
	c.CredentialFile = filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(c.CredentialFile, []byte("synthetic-token"), 0600); err != nil {
		t.Fatal(err)
	}
	c.PollInterval = 5 * time.Second
	c.ObservationTimeout = time.Second
	k := newTestKube(t, c)
	controller := newTestController(t, c, k)
	controller.Resolver = fixedResolver{}
	return c, k, controller
}

func TestObserveWithTwoAgreeingMembers(t *testing.T) {
	cfg := testConfig()
	cfg.TokenAuth = true
	cfg.CredentialFile = filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(cfg.CredentialFile, []byte("synthetic-token"), 0600); err != nil {
		t.Fatal(err)
	}
	names := []string{cfg.MemberName(0), cfg.MemberName(1), cfg.MemberName(2)}
	for _, test := range []struct {
		name        string
		thirdRoles  []string
		wantPrimary string
	}{
		{"third member unreachable", nil, cfg.PodName(0)},
		{"third member reports zero primaries", []string{"Secondary", "Secondary", "Secondary"}, ""},
		{"third member reports two primaries", []string{"Primary", "Primary", "Secondary"}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			config, _ := tlsFixture(t, cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ordinal := slices.Index(names, r.TLS.ServerName)
				switch ordinal {
				case 0, 1:
					okState(w, cfg, ordinal)
				case 2:
					if test.thirdRoles == nil {
						panic(http.ErrAbortHandler) // Drop the connection without a state response.
					}
					state := testState(cfg, ordinal, 0, []int{0, 1, 2}, []string{"127.0.0.1", "127.0.0.1", "127.0.0.1"})
					for i, role := range test.thirdRoles {
						state.Nodes[i].Role = role
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "response": json.RawMessage(stateJSON(state))})
				default:
					t.Errorf("unexpected peer %q", r.TLS.ServerName)
				}
			}), names, false)
			controller := NewController(config, nil, nil, quietLog())
			controller.Resolver = fixedResolver{}
			defer controller.closeClients()
			got, err := controller.Observe(t.Context())
			if err != nil || got != test.wantPrimary {
				t.Fatalf("Observe returned (%q, %v), want (%q, nil)", got, err, test.wantPrimary)
			}
		})
	}
}

func TestObservationAndCredentialRotation(t *testing.T) {
	c, _, controller := observedFixture(t)
	defer controller.closeClients()
	for range 2 {
		if desired, err := controller.Observe(context.Background()); err != nil || desired != c.PodName(0) {
			t.Fatalf("observation = %q, %v", desired, err)
		}
	}
	original := controller.clients[0].client
	if err := os.WriteFile(c.CredentialFile, []byte("rotated-synthetic-token"), 0600); err != nil {
		t.Fatal(err)
	}
	if desired, err := controller.Observe(context.Background()); err != nil || desired != c.PodName(0) {
		t.Fatalf("observation after credential rotation = %q, %v", desired, err)
	}
	if original == controller.clients[0].client {
		t.Fatal("credential rotation reused the old client")
	}
	controller.clients[0].ip = "127.0.0.99"
	previous := controller.clients[0].client
	if desired, err := controller.Observe(context.Background()); err != nil || desired != c.PodName(0) {
		t.Fatalf("observation after address rotation = %q, %v", desired, err)
	}
	if previous == controller.clients[0].client {
		t.Fatal("address rotation reused the old client")
	}
}

func TestLoopPollAndGracefulStop(t *testing.T) {
	c, k, controller := observedFixture(t)
	clock := clocktesting.NewFakeClock(time.Now())
	controller.Clock = clock
	var observations atomic.Int32
	controller.Resolver = fixedResolver{calls: &observations}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- controller.Run(ctx) }()
	waitFor(t, func() bool { return clock.HasWaiters() && k.pod(c.PodName(0)).Labels[RoleKey] == "primary" })
	patches := k.patchCount()
	clock.Step(c.PollInterval)
	waitFor(t, func() bool { return clock.HasWaiters() && observations.Load() >= 2 })
	if k.patchCount() != patches {
		t.Fatal("unchanged observation rewrote Pod metadata")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("poll interval blocked shutdown")
	}
}

func TestDNSResolutionHonorsCancellation(t *testing.T) {
	_, _, controller := observedFixture(t)
	defer controller.closeClients()
	controller.Resolver = stoppedResolver{}
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan error, 1)
	go func() { _, err := controller.Observe(ctx); result <- err }()
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("DNS lookup blocked cancellation")
	}
}

func TestUncertainLoopWriteGetsNewTerm(t *testing.T) {
	c, k, controller := observedFixture(t)
	controller.Config.ObservationTimeout = 500 * time.Millisecond
	clock := clocktesting.NewFakeClock(time.Now())
	controller.Clock = clock
	initialTerm := controller.term
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	var patches atomic.Int32
	k.mu.Lock()
	k.beforePatch = func(name string) {
		if patches.Add(1) == 1 {
			close(started)
			<-release
		}
	}
	k.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- controller.Run(ctx) }()
	<-started
	waitFor(t, clock.HasWaiters)
	clock.Step(c.PollInterval)
	waitFor(t, func() bool { return k.pod(c.PodName(0)).Labels[RoleKey] == "primary" })
	if k.pod(c.PodName(0)).Annotations[TermKey] == initialTerm {
		t.Fatal("uncertain request did not invalidate its term")
	}
	once.Do(func() { close(release) })
	waitFor(t, func() bool { k.mu.Lock(); defer k.mu.Unlock(); return len(k.patches) >= 3 })
	if k.pod(c.PodName(0)).Annotations[TermKey] == initialTerm {
		t.Fatal("delayed fencing request overwrote new term")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestMemberFailuresClearStaleRoute(t *testing.T) {
	c, k, controller := observedFixture(t)
	defer controller.closeClients()
	k.mu.Lock()
	k.pods[c.PodName(0)].Labels[RoleKey] = "primary"
	k.mu.Unlock()
	controller.Resolver = fixedResolver{err: errors.New("offline")}
	_, desired, err := controller.ReconcileOnce(context.Background())
	if err != nil || desired != "" || k.pod(c.PodName(0)).Labels[RoleKey] != "" {
		t.Fatal("unavailable quorum retained the old route")
	}
}

func TestCredentialLossClearsRouteUntilObservationRecovers(t *testing.T) {
	c, k, controller := observedFixture(t)
	defer controller.closeClients()
	pod := c.PodName(0)
	checkRoute := func(wantLabel string) {
		t.Helper()
		if _, _, err := controller.ReconcileOnce(t.Context()); err != nil {
			t.Fatal(err)
		}
		if got := k.pod(pod).Labels[RoleKey]; got != wantLabel {
			t.Fatalf("primary label = %q, want %q", got, wantLabel)
		}
	}

	checkRoute("primary")
	if err := os.Remove(c.CredentialFile); err != nil {
		t.Fatal(err)
	}
	checkRoute("")
	if err := os.WriteFile(c.CredentialFile, []byte("rotated-token"), 0600); err != nil {
		t.Fatal(err)
	}
	checkRoute("primary")
}
