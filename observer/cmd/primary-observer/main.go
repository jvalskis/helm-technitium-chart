// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jvalskis/helm-technitium-chart/observer/internal/hooks"
	"github.com/jvalskis/helm-technitium-chart/observer/internal/observer"
	"github.com/jvalskis/helm-technitium-chart/observer/internal/smoke"
	appsclient "k8s.io/client-go/kubernetes/typed/apps/v1"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"
)

var version = "dev"

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println(version)
		return
	}
	log := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	klog.SetSlogLogger(log)
	if err := run(log); err != nil {
		log.Error("cluster agent stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	command := "observe"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	if len(os.Args) > 2 {
		return fmt.Errorf("usage: primary-observer [observe|guard|cluster|smoke|--version]")
	}
	switch command {
	case "guard", "cluster":
		cfg, err := hooks.ConfigFromEnv(os.Getenv, command == "guard")
		if err != nil {
			return err
		}
		if command == "cluster" {
			return hooks.NewCluster(cfg, log).Run(ctx)
		}
		config, err := rest.InClusterConfig()
		if err != nil {
			return fmt.Errorf("load in-cluster Kubernetes configuration: %w", err)
		}
		config.Timeout = 5 * time.Second
		config.UserAgent = "technitium-cluster-guard/" + version
		client, err := appsclient.NewForConfig(config)
		if err != nil {
			return err
		}
		guardCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return hooks.Guard(guardCtx, cfg, client.StatefulSets(cfg.Peer.Namespace), log)
	case "smoke":
		return smoke.Run(ctx, os.Getenv, log)
	case "observe":
	default:
		return fmt.Errorf("usage: primary-observer [observe|guard|cluster|smoke|--version]")
	}
	cfg, err := observer.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	config, err := rest.InClusterConfig()
	if err != nil {
		return fmt.Errorf("load in-cluster Kubernetes configuration: %w", err)
	}
	config.UserAgent = "technitium-primary-observer/" + version
	log.Info("starting primary observer", "version", version, "namespace", cfg.Namespace, "members", cfg.Members)
	return observer.Run(ctx, cfg, config, log)
}
