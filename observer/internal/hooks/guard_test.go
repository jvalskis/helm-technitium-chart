// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package hooks

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	appsclient "k8s.io/client-go/kubernetes/typed/apps/v1"
	"k8s.io/client-go/rest"
)

func quietLog() *slog.Logger { return slog.New(slog.NewJSONHandler(io.Discard, nil)) }

func workload(c Config, replicas int32) appsv1.StatefulSet {
	return appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: c.Peer.MemberBase}, Spec: appsv1.StatefulSetSpec{Replicas: &replicas, Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "technitium-dns-server", Env: []corev1.EnvVar{{Name: "DNS_SERVER_DOMAIN", Value: "$(POD_NAME)." + c.Peer.Domain}}}}}}}}
}

func TestGuard(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*appsv1.StatefulSetList)
		status int
		want   string
	}{
		{"fresh install", func(l *appsv1.StatefulSetList) { l.Items = nil }, 200, ""},
		{"expansion", func(l *appsv1.StatefulSetList) { *l.Items[0].Spec.Replicas = 1 }, 200, ""},
		{"unchanged", func(l *appsv1.StatefulSetList) {}, 200, ""},
		{"scale-down", func(l *appsv1.StatefulSetList) { *l.Items[0].Spec.Replicas = 4 }, 200, "scale-down"},
		{"naming change", func(l *appsv1.StatefulSetList) { l.Items[0].Name = "old-member-name" }, 200, "naming cannot change"},
		{"domain change", func(l *appsv1.StatefulSetList) {
			l.Items[0].Spec.Template.Spec.Containers[0].Env[0].Value = "$(POD_NAME).other.test"
		}, 200, "domain cannot change"},
		{"missing DNS container", func(l *appsv1.StatefulSetList) { l.Items[0].Spec.Template.Spec.Containers = nil }, 200, "domain cannot change"},
		{"ambiguous workloads", func(l *appsv1.StatefulSetList) { l.Items = append(l.Items, l.Items[0]) }, 200, "multiple managed StatefulSets"},
		{"unavailable API", func(l *appsv1.StatefulSetList) {}, 500, "could not inspect"},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := fixtureConfig(3)
			l := appsv1.StatefulSetList{TypeMeta: metav1.TypeMeta{APIVersion: "apps/v1", Kind: "StatefulSetList"}, Items: []appsv1.StatefulSet{workload(c, 3)}}
			test.change(&l)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/apis/apps/v1/namespaces/test/statefulsets" || r.URL.Query().Get("labelSelector") != "app.kubernetes.io/instance=dns" {
					t.Error("unexpected Kubernetes access")
					w.WriteHeader(403)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(test.status)
				_ = json.NewEncoder(w).Encode(l)
			}))
			defer server.Close()
			client, err := appsclient.NewForConfig(&rest.Config{Host: server.URL, ContentConfig: rest.ContentConfig{ContentType: "application/json", AcceptContentTypes: "application/json"}})
			if err != nil {
				t.Fatal(err)
			}
			err = Guard(context.Background(), c, client.StatefulSets("test"), quietLog())
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %s", err, test.want)
			}
		})
	}
}

func TestHookConfiguration(t *testing.T) {
	env := map[string]string{"NAMESPACE": "test", "CLUSTER_DOMAIN": "cluster.example.test", "STATEFULSET_NAME": "dns-cluster", "MEMBER_BASE": "dns-cluster", "RELEASE_NAME": "dns", "SECONDARIES": "0", "HTTPS_PORT": "53443", "ADMIN_USER": "admin", "ADMIN_PASSWORD": "synthetic-only", "PRIMARY_TOTP": "123456", "POD_NETWORKS": "10.244.0.0/16"}
	get := func(key string) string { return env[key] }
	for _, guard := range []bool{false, true} {
		c, err := ConfigFromEnv(get, guard)
		if err != nil || c.Peer.Members != 1 {
			t.Fatalf("config: %v", err)
		}
	}
	c, err := ConfigFromEnv(get, false)
	if err != nil || !c.Peer.VerifyTLS || c.AllowInitialize || c.Peer.TOTP != "123456" {
		t.Fatal("wrong authentication/TLS defaults")
	}
	for key, value := range map[string]string{"SECONDARIES": "-1", "HTTPS_PORT": "0", "VERIFY_TLS": "invalid", "ALLOW_INITIALIZE": "invalid", "NAMESPACE": "", "POD_NETWORKS": ""} {
		old, present := env[key]
		env[key] = value
		if _, err := ConfigFromEnv(get, false); err == nil {
			t.Errorf("accepted invalid %s", key)
		}
		if present {
			env[key] = old
		} else {
			delete(env, key)
		}
	}
	env["VERIFY_TLS"] = "false"
	env["ALLOW_INITIALIZE"] = "true"
	c, err = ConfigFromEnv(get, false)
	if err != nil || c.Peer.VerifyTLS || !c.AllowInitialize {
		t.Fatal("explicit fixture options ignored")
	}
	env["POD_NETWORKS"] = "10.244.0.0/16, fd00::/64"
	c, err = ConfigFromEnv(get, false)
	if err != nil || c.Networks != "10.244.0.0/16,fd00::/64" {
		t.Fatalf("dual-stack Pod networks = %q, error = %v", c.Networks, err)
	}
	for _, invalid := range []string{"10.244.0.0/99", "10.244.0.0", "10.24 4.0.0/16", ""} {
		env["POD_NETWORKS"] = "10.244.0.0/16," + invalid
		if _, err := ConfigFromEnv(get, false); err == nil || !strings.Contains(err.Error(), "POD_NETWORKS") || !strings.Contains(err.Error(), invalid) {
			t.Errorf("expected a POD_NETWORKS error identifying %q, got %v", invalid, err)
		}
	}
}
