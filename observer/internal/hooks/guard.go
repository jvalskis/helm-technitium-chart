// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package hooks

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	appsclient "k8s.io/client-go/kubernetes/typed/apps/v1"
)

// Guard checks the live workload before Helm applies any member changes.
func Guard(ctx context.Context, c Config, workloads appsclient.StatefulSetInterface, log *slog.Logger) error {
	current, err := workloads.List(ctx, metav1.ListOptions{LabelSelector: labels.Set{"app.kubernetes.io/instance": c.Peer.ReleaseName}.AsSelector().String()})
	if err != nil {
		return errors.New("could not inspect existing StatefulSets")
	}
	if len(current.Items) > 1 {
		return errors.New("multiple managed StatefulSets belong to this release; inspect them before upgrading")
	}
	if len(current.Items) == 0 {
		log.Info("no existing managed StatefulSet")
		return nil
	}
	workload := current.Items[0]
	if workload.Name != c.Peer.MemberBase {
		return errors.New("managed StatefulSet naming cannot change during an upgrade")
	}
	previous := int32(1)
	if workload.Spec.Replicas != nil {
		previous = *workload.Spec.Replicas
	}
	if c.Peer.Members < int(previous) {
		return fmt.Errorf("scale-down from %d to %d members is unsupported", previous, c.Peer.Members)
	}
	validDomain := false
	for _, container := range workload.Spec.Template.Spec.Containers {
		if container.Name != "technitium-dns-server" {
			continue
		}
		for _, env := range container.Env {
			if env.Name == "DNS_SERVER_DOMAIN" && env.Value == "$(POD_NAME)."+c.Peer.Domain && env.ValueFrom == nil {
				validDomain = true
			}
		}
	}
	if !validDomain {
		return errors.New("managed cluster domain cannot change during an upgrade")
	}
	log.Info("member change permitted", "previous", previous, "requested", c.Peer.Members)
	return nil
}
