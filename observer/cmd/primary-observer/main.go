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

	"github.com/jvalskis/helm-technitium-chart/observer/internal/observer"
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
	klog.SetSlogLogger(log)
	if err := run(log); err != nil {
		log.Error("primary observer stopped", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := observer.ConfigFromEnv(os.Getenv)
	if err != nil {
		return err
	}
	config, err := rest.InClusterConfig()
	if err != nil {
		return fmt.Errorf("load in-cluster Kubernetes configuration: %w", err)
	}
	config.UserAgent = "technitium-primary-observer/" + version
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	log.Info("starting primary observer", "version", version, "namespace", cfg.Namespace, "members", cfg.Members)
	return observer.Run(ctx, cfg, config, log)
}
