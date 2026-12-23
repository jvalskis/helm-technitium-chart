// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package observer

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

func controllerWithTestResolver(c Config, pods coreclient.PodInterface, check func(context.Context) error, log *slog.Logger) *Controller {
	controller := NewController(c, pods, check, log)
	controller.Resolver = fixedResolver{}
	return controller
}

var fastElection = electionTimings{2 * time.Second, time.Second, 100 * time.Millisecond}

func awaitRun(t *testing.T, done <-chan error, wantError bool) {
	t.Helper()
	select {
	case err := <-done:
		if (err != nil) != wantError {
			t.Fatalf("unexpected observer exit: %v", err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("observer did not stop")
	}
}

func TestClientGoElectionAndGracefulHandover(t *testing.T) {
	c, k, _ := observedFixture(t)
	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	ctxB, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	a, b := c, c
	a.PodUID = "observer-a"
	b.PodUID = "observer-b"
	configA, configB := k.config(), k.config()
	configA.UserAgent = "observer-a"
	configB.UserAgent = "observer-b"
	doneA, doneB := make(chan error, 1), make(chan error, 1)
	go func() { doneA <- run(ctxA, a, configA, quietLog(), controllerWithTestResolver, fastElection) }()
	waitFor(t, func() bool {
		return strings.HasPrefix(k.holder(), "observer-a/") && k.pod(c.PodName(0)).Labels[RoleKey] == "primary"
	})
	oldTerm := k.pod(c.PodName(0)).Annotations[TermKey]
	go func() { doneB <- run(ctxB, b, configB, quietLog(), controllerWithTestResolver, fastElection) }()
	waitFor(t, func() bool { return k.reads("observer-b") > 0 })
	if !strings.HasPrefix(k.holder(), "observer-a/") {
		t.Fatal("overlapping observer stole a live Lease")
	}
	cancelA()
	awaitRun(t, doneA, false)
	waitFor(t, func() bool {
		return strings.HasPrefix(k.holder(), "observer-b/") && k.pod(c.PodName(0)).Annotations[TermKey] != oldTerm
	})
	if k.pod(c.PodName(0)).Labels[RoleKey] != "primary" {
		t.Fatal("handover lost the verified primary route")
	}
	cancelB()
	awaitRun(t, doneB, false)
	if k.holder() != "" {
		t.Fatal("graceful shutdown did not release the Lease")
	}
}

func TestLeadershipLossCancelsAnInFlightObservation(t *testing.T) {
	for _, recreated := range []bool{false, true} {
		t.Run(map[bool]string{false: "another holder", true: "Lease recreated"}[recreated], func(t *testing.T) {
			c := testConfig()
			c.Members = 1
			c.TokenAuth = true
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			var releaseOnce sync.Once
			defer releaseOnce.Do(func() { close(release) })
			c, _ = tlsFixture(t, c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				once.Do(func() { close(entered) })
				select {
				case <-release:
					okState(w, c, 0)
				case <-r.Context().Done():
				}
			}), []string{c.MemberName(0)}, false)
			c.CredentialFile = filepath.Join(t.TempDir(), "credential")
			if err := os.WriteFile(c.CredentialFile, []byte("synthetic-token"), 0600); err != nil {
				t.Fatal(err)
			}
			c.ObservationTimeout = 3 * time.Second
			c.PollInterval = 5 * time.Second
			k := newTestKube(t, c)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan error, 1)
			go func() { done <- run(ctx, c, k.config(), quietLog(), controllerWithTestResolver, fastElection) }()
			select {
			case <-entered:
			case <-time.After(4 * time.Second):
				t.Fatal("native observation did not start")
			}
			if recreated {
				k.mu.Lock()
				k.lease.UID = "replacement-lease"
				k.lease.ResourceVersion = nextVersion(k.lease.ResourceVersion)
				k.mu.Unlock()
				// Complete the native read; the write guard must reject the new UID.
				releaseOnce.Do(func() { close(release) })
			} else {
				k.forceHolder("another-observer")
			}
			awaitRun(t, done, true)
			if k.pod(c.PodName(0)).Labels[RoleKey] != "" {
				t.Fatal("old observer applied a route after losing authority")
			}
		})
	}
}
