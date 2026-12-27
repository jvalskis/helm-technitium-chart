// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package observer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"os"
	"slices"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/uuid"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	"k8s.io/utils/clock"
)

const (
	RoleKey      = "technitium.io/cluster-role"
	TermKey      = "technitium.io/observer-term"
	fieldManager = "technitium-primary-observer"
)

var ErrLeadershipLost = errors.New("observer leadership lost")

type resolver interface {
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
}

type cachedMember struct {
	ip     string
	client *MemberClient
}

// Controller has a single reconciliation worker. Only member HTTP reads run in
// parallel; Kubernetes label changes are serialized and conditional.
type Controller struct {
	Config                Config
	Pods                  coreclient.PodInterface
	CheckLeadership       func(context.Context) error
	Log                   *slog.Logger
	Clock                 clock.Clock
	Resolver              resolver
	term                  string
	clients               []cachedMember
	credential            string
	credentialUnavailable bool
	lastMemberError       []string
}

func NewController(c Config, pods coreclient.PodInterface, check func(context.Context) error, log *slog.Logger) *Controller {
	return &Controller{
		Config: c, Pods: pods, CheckLeadership: check, Log: log,
		Clock: clock.RealClock{}, Resolver: &net.Resolver{PreferGo: true},
		term: string(uuid.NewUUID()), clients: make([]cachedMember, c.Members),
		lastMemberError: make([]string, c.Members),
	}
}

func (c *Controller) closeClients() {
	for i := range c.clients {
		if c.clients[i].client != nil {
			c.clients[i].client.Close()
		}
		c.clients[i] = cachedMember{}
	}
}

func (c *Controller) Observe(ctx context.Context) (string, error) {
	credential, err := os.ReadFile(c.Config.CredentialFile)
	if err != nil || len(credential) == 0 {
		if !c.credentialUnavailable {
			c.Log.Warn("observer credential is missing, unreadable or empty")
			c.closeClients()
			c.credential = ""
			c.credentialUnavailable = true
		}
		return "", ctx.Err()
	}
	c.credentialUnavailable = false
	if string(credential) != c.credential {
		c.closeClients()
		c.credential = string(credential)
	}
	states, ips := make([]*State, c.Config.Members), make([]string, c.Config.Members)
	results := make([]error, c.Config.Members)
	var workers sync.WaitGroup
	for i := range c.Config.Members {
		workers.Add(1)
		go func(i int) {
			defer workers.Done()
			addresses, err := c.Resolver.LookupIPAddr(ctx, fmt.Sprintf("%s-web.%s.svc", c.Config.PodName(i), c.Config.Namespace))
			if err != nil {
				results[i] = errors.New("peer Service resolution failed")
				return
			}
			for _, address := range addresses {
				if ipv4 := address.IP.To4(); ipv4 != nil {
					ips[i] = ipv4.String()
					break
				}
			}
			if ips[i] == "" {
				results[i] = errors.New("peer Service has no IPv4 address")
				return
			}
			cached := &c.clients[i]
			if cached.client == nil || cached.ip != ips[i] {
				if cached.client != nil {
					cached.client.Close()
				}
				cached.client, err = NewMemberClient(c.Config, i, ips[i], c.credential)
				cached.ip = ips[i]
				if err != nil {
					results[i] = err
					return
				}
			}
			states[i], results[i] = cached.client.State(ctx)
		}(i)
	}
	workers.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	var ambiguousPrimary bool
	for i, err := range results {
		if errors.Is(err, errAmbiguousPrimary) {
			ambiguousPrimary = true
		}
		message := ""
		if err != nil {
			message = err.Error()
		}
		if message != c.lastMemberError[i] {
			if err != nil {
				c.Log.Warn("member observation failed", "member", c.Config.PodName(i), "error", message)
			} else {
				c.Log.Info("member observation recovered", "member", c.Config.PodName(i))
			}
			c.lastMemberError[i] = message
		}
	}
	if ambiguousPrimary {
		// A member reported conflicting leadership. Reconcile an empty route.
		return "", nil
	}
	return ChoosePrimary(c.Config, states, ips), nil
}

func kubeError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("Kubernetes API request failed (%s)", apierrors.ReasonForError(err))
}

func (c *Controller) readPods(ctx context.Context) (map[string]*corev1.Pod, error) {
	pods := make(map[string]*corev1.Pod, c.Config.Members)
	for i := range c.Config.Members {
		name := c.Config.PodName(i)
		pod, err := c.Pods.Get(ctx, name, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return nil, kubeError(err)
		}
		owned := false
		for _, owner := range pod.OwnerReferences {
			if owner.Kind == "StatefulSet" && owner.Name == c.Config.MemberBase && owner.Controller != nil && *owner.Controller {
				owned = true
			}
		}
		if pod.Name != name || pod.Labels["app.kubernetes.io/instance"] != c.Config.ReleaseName ||
			pod.Labels["app.kubernetes.io/component"] != "cluster-member" || !owned {
			return nil, errors.New("member Pod ownership differs from chart")
		}
		pods[name] = pod
	}
	return pods, nil
}

type patchOperation struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value,omitempty"`
}

func (c *Controller) patch(ctx context.Context, pod *corev1.Pod, ops []patchOperation) (*corev1.Pod, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err := c.CheckLeadership(ctx); err != nil {
		return nil, err
	}
	operations := append([]patchOperation{
		{Op: "test", Path: "/metadata/uid", Value: pod.UID},
		{Op: "test", Path: "/metadata/resourceVersion", Value: pod.ResourceVersion},
	}, ops...)
	data, err := json.Marshal(operations)
	if err != nil {
		return nil, err
	}
	updated, err := c.Pods.Patch(ctx, pod.Name, types.JSONPatchType, data, metav1.PatchOptions{FieldManager: fieldManager})
	return updated, kubeError(err)
}

func (c *Controller) fencePods(ctx context.Context, pods map[string]*corev1.Pod) error {
	for _, name := range slices.Sorted(maps.Keys(pods)) {
		pod := pods[name]
		if pod.Annotations[TermKey] == c.term {
			continue
		}
		annotations := maps.Clone(pod.Annotations)
		if annotations == nil {
			annotations = map[string]string{}
		}
		annotations[TermKey] = c.term
		updated, err := c.patch(ctx, pod, []patchOperation{{Op: "add", Path: "/metadata/annotations", Value: annotations}})
		if err != nil {
			return err
		}
		pods[name] = updated
	}
	return nil
}

func (c *Controller) patchRole(ctx context.Context, pod *corev1.Pod, primary bool) error {
	operation := patchOperation{Op: "remove", Path: "/metadata/labels/technitium.io~1cluster-role"}
	if primary {
		operation.Op, operation.Value = "add", "primary"
		if _, present := pod.Labels[RoleKey]; present {
			operation.Op = "replace"
		}
	}
	_, err := c.patch(ctx, pod, []patchOperation{
		{Op: "test", Path: "/metadata/annotations/technitium.io~1observer-term", Value: c.term}, operation,
	})
	return err
}

func (c *Controller) reconcilePods(ctx context.Context, pods map[string]*corev1.Pod, desired string) (bool, string, error) {
	if ctx.Err() != nil {
		return false, "", ctx.Err()
	}
	if err := c.CheckLeadership(ctx); err != nil {
		return false, "", err
	}
	target := pods[desired]
	if target == nil || target.DeletionTimestamp != nil {
		desired = ""
	}
	changed := false
	for _, name := range slices.Sorted(maps.Keys(pods)) {
		pod := pods[name]
		if _, present := pod.Labels[RoleKey]; name != desired && present {
			if err := c.patchRole(ctx, pod, false); err != nil {
				return changed, "", err
			}
			changed = true
		}
	}
	if desired != "" && target.Labels[RoleKey] != "primary" {
		if err := c.patchRole(ctx, target, true); err != nil {
			return changed, "", err
		}
		changed = true
	}
	return changed, desired, nil
}

func (c *Controller) ReconcileOnce(ctx context.Context) (bool, string, error) {
	pods, err := c.readPods(ctx)
	if err != nil {
		return false, "", err
	}
	if err = c.fencePods(ctx, pods); err != nil {
		return false, "", err
	}
	desired, err := c.Observe(ctx)
	if err != nil {
		return false, "", err
	}
	return c.reconcilePods(ctx, pods, desired)
}

func (c *Controller) Run(ctx context.Context) error {
	defer c.closeClients()
	previous, lastError := "unknown", ""
	for ctx.Err() == nil {
		observation, cancel := context.WithTimeout(ctx, c.Config.ObservationTimeout)
		changed, desired, err := c.ReconcileOnce(observation)
		cancel()
		if ctx.Err() != nil {
			return nil
		}
		if errors.Is(err, ErrLeadershipLost) {
			return err
		}
		delay := c.Config.PollInterval
		if err != nil {
			// An uncertain request can still arrive: invalidate its Pod snapshots
			// before applying any result from a later observation.
			c.term = string(uuid.NewUUID())
			if err.Error() != lastError {
				c.Log.Warn("primary reconciliation failed", "error", err.Error())
			}
			lastError = err.Error()
			delay = min(delay, 10*time.Second)
		} else {
			if changed || desired != previous || lastError != "" {
				route := desired
				if route == "" {
					route = "unassigned"
				}
				c.Log.Info("primary route reconciled", "primary", route)
			}
			previous, lastError = desired, ""
		}
		timer := c.Clock.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C():
		}
	}
	return nil
}
