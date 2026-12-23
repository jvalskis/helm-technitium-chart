// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package observer

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	coordclient "k8s.io/client-go/kubernetes/typed/coordination/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/leaderelection"
	"k8s.io/client-go/tools/leaderelection/resourcelock"
)

// Run uses client-go for Lease acquisition/renewal, with a separate gated Pod
// client. The Helm-owned Lease is precreated; no namespace-wide create or watch
// permissions are needed. Losing leadership ends this process's observation.
type electionTimings struct {
	lease, renew, retry time.Duration
}

type controllerFactory func(Config, coreclient.PodInterface, func(context.Context) error, *slog.Logger) *Controller

func Run(ctx context.Context, c Config, config *rest.Config, log *slog.Logger) error {
	return run(ctx, c, config, log, NewController, electionTimings{30 * time.Second, 20 * time.Second, 5 * time.Second})
}

func run(ctx context.Context, c Config, config *rest.Config, log *slog.Logger, newController controllerFactory, timings electionTimings) error {
	config = rest.CopyConfig(config)
	config.Timeout = c.RequestTimeout
	coord, err := coordclient.NewForConfig(config)
	if err != nil {
		return err
	}
	identity := c.PodUID + "/" + string(uuid.NewUUID())
	lock := &resourcelock.LeaseLock{
		LeaseMeta: metav1.ObjectMeta{Name: c.LeaseName, Namespace: c.Namespace},
		Client:    coord, LockConfig: resourcelock.ResourceLockConfig{Identity: identity},
	}
	workRoot, stopWork := context.WithCancel(ctx)
	defer stopWork()
	electionCtx, stopElection := context.WithCancel(context.Background())
	defer stopElection()
	var active atomic.Bool
	workerDone := make(chan struct{})
	workerError := make(chan error, 1)
	var elector *leaderelection.LeaderElector
	var pods coreclient.CoreV1Interface
	elector, err = leaderelection.NewLeaderElector(leaderelection.LeaderElectionConfig{
		Lock: lock, Name: c.LeaseName, LeaseDuration: timings.lease, RenewDeadline: timings.renew,
		RetryPeriod: timings.retry, ReleaseOnCancel: true,
		Callbacks: leaderelection.LeaderCallbacks{
			OnStartedLeading: func(leadCtx context.Context) {
				active.Store(true)
				defer close(workerDone)
				defer active.Store(false)
				defer stopElection()
				workerCtx, cancel := context.WithCancel(workRoot)
				defer cancel()
				stop := context.AfterFunc(leadCtx, cancel)
				defer stop()
				if leadCtx.Err() != nil {
					cancel()
				}
				if workerCtx.Err() != nil {
					return
				}
				lease, err := coord.Leases(c.Namespace).Get(workerCtx, c.LeaseName, metav1.GetOptions{})
				if err != nil {
					workerError <- kubeError(err)
					return
				}
				leaseUID := lease.UID
				check := func(ctx context.Context) error {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					if !elector.IsLeader() {
						return ErrLeadershipLost
					}
					current, err := coord.Leases(c.Namespace).Get(ctx, c.LeaseName, metav1.GetOptions{})
					if err != nil {
						return kubeError(err)
					}
					if current.UID != leaseUID || current.Spec.HolderIdentity == nil || *current.Spec.HolderIdentity != identity {
						return ErrLeadershipLost
					}
					return nil
				}
				controller := newController(c, pods.Pods(c.Namespace), check, log)
				workerError <- controller.Run(workerCtx)
			},
			OnStoppedLeading: func() { log.Info("observer Lease stopped") },
		},
	})
	if err != nil {
		return err
	}
	// Lease requests remain ungated so that renewal can always make progress.
	podConfig := rest.CopyConfig(config)
	podConfig.Wrap(elector.WriteGate())
	pods, err = coreclient.NewForConfig(podConfig)
	if err != nil {
		return err
	}
	electionDone := make(chan struct{})
	defer close(electionDone)
	go func() {
		select {
		case <-ctx.Done():
			// A running worker stops first, then its callback releases the Lease.
			// A late callback inherits the already-cancelled workRoot.
			if !active.Load() {
				stopElection()
			}
		case <-electionDone:
		}
	}()
	elector.Run(electionCtx)
	stopWork()
	if active.Load() {
		<-workerDone
	}
	if ctx.Err() != nil {
		return nil
	}
	select {
	case err := <-workerError:
		if err != nil {
			return err
		}
	default:
	}
	return errors.New("observer lost its Lease; restarting with fresh observations")
}
