// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package observer

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	jsonpatch "gopkg.in/evanphx/json-patch.v4"
	coordv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
)

// testKube exercises the real generated clients over HTTP. Generic JSON Patch
// application independently validates UID, resourceVersion and term tests.
type testKube struct {
	mu           sync.Mutex
	server       *httptest.Server
	pods         map[string]*corev1.Pod
	lease        *coordv1.Lease
	patches      []string
	failPatch    bool
	beforePatch  func(string)
	patchStatus  chan int
	leaseReaders map[string]int
}

func testPod(c Config, i int, primary bool, term string) *corev1.Pod {
	controller := true
	pod := &corev1.Pod{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"}, ObjectMeta: metav1.ObjectMeta{
		Name: c.PodName(i), Namespace: c.Namespace, UID: types.UID("pod-" + strconv.Itoa(i)), ResourceVersion: "1",
		Labels:          map[string]string{"app.kubernetes.io/instance": c.ReleaseName, "app.kubernetes.io/component": "cluster-member"},
		Annotations:     map[string]string{TermKey: term},
		OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "StatefulSet", Name: c.MemberBase, UID: "statefulset", Controller: &controller}},
	}}
	if primary {
		pod.Labels[RoleKey] = "primary"
	}
	return pod
}

func newTestKube(t *testing.T, c Config) *testKube {
	t.Helper()
	k := &testKube{pods: map[string]*corev1.Pod{}, lease: &coordv1.Lease{TypeMeta: metav1.TypeMeta{APIVersion: "coordination.k8s.io/v1", Kind: "Lease"}, ObjectMeta: metav1.ObjectMeta{Name: c.LeaseName, Namespace: c.Namespace, UID: "lease", ResourceVersion: "1"}}, patchStatus: make(chan int, 100), leaseReaders: map[string]int{}}
	for i := range c.Members {
		k.pods[c.PodName(i)] = testPod(c, i, false, "test")
	}
	k.server = httptest.NewServer(http.HandlerFunc(k.serveHTTP))
	t.Cleanup(k.server.Close)
	return k
}

func (k *testKube) config() *rest.Config {
	return &rest.Config{Host: k.server.URL, ContentConfig: rest.ContentConfig{ContentType: "application/json", AcceptContentTypes: "application/json"}}
}
func (k *testKube) pod(name string) *corev1.Pod {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.pods[name].DeepCopy()
}
func (k *testKube) holder() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.lease.Spec.HolderIdentity == nil {
		return ""
	}
	return *k.lease.Spec.HolderIdentity
}
func (k *testKube) patchCount() int { k.mu.Lock(); defer k.mu.Unlock(); return len(k.patches) }
func (k *testKube) patchNames() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string(nil), k.patches...)
}
func (k *testKube) reads(agent string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.leaseReaders[agent]
}
func (k *testKube) forceHolder(holder string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.lease.Spec.HolderIdentity = &holder
	k.lease.ResourceVersion = nextVersion(k.lease.ResourceVersion)
}
func nextVersion(value string) string {
	number, _ := strconv.Atoi(value)
	return strconv.Itoa(number + 1)
}

func jsonResponse(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func statusResponse(w http.ResponseWriter, status int, reason metav1.StatusReason) {
	jsonResponse(w, status, &metav1.Status{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Status"}, Status: "Failure", Reason: reason, Code: int32(status)})
}

func (k *testKube) serveHTTP(w http.ResponseWriter, r *http.Request) {
	prefix := "/api/v1/namespaces/test/pods/"
	if strings.HasPrefix(r.URL.Path, prefix) {
		name := strings.TrimPrefix(r.URL.Path, prefix)
		var data []byte
		if r.Method == http.MethodPatch {
			data, _ = io.ReadAll(r.Body)
			k.mu.Lock()
			hook := k.beforePatch
			k.mu.Unlock()
			if hook != nil {
				hook(name)
			}
		}
		k.mu.Lock()
		defer k.mu.Unlock()
		pod := k.pods[name]
		if pod == nil {
			statusResponse(w, 404, metav1.StatusReasonNotFound)
			return
		}
		if r.Method == http.MethodGet {
			jsonResponse(w, 200, pod)
			return
		}
		if r.Method == http.MethodPatch {
			k.patches = append(k.patches, name)
			if k.failPatch {
				k.failPatch = false
				statusResponse(w, 503, metav1.StatusReasonServiceUnavailable)
				return
			}
			patch, err := jsonpatch.DecodePatch(data)
			original, _ := json.Marshal(pod)
			var updated []byte
			if err == nil {
				updated, err = patch.Apply(original)
			}
			if err != nil {
				k.patchStatus <- 409
				statusResponse(w, 409, metav1.StatusReasonConflict)
				return
			}
			var next corev1.Pod
			if json.Unmarshal(updated, &next) != nil {
				statusResponse(w, 400, metav1.StatusReasonBadRequest)
				return
			}
			next.ResourceVersion = nextVersion(pod.ResourceVersion)
			k.pods[name] = &next
			k.patchStatus <- 200
			jsonResponse(w, 200, &next)
			return
		}
	}
	if r.URL.Path == "/apis/coordination.k8s.io/v1/namespaces/test/leases/observer" {
		k.mu.Lock()
		defer k.mu.Unlock()
		if r.Method == http.MethodGet {
			k.leaseReaders[r.UserAgent()]++
			jsonResponse(w, 200, k.lease)
			return
		}
		if r.Method == http.MethodPut {
			var next coordv1.Lease
			if json.NewDecoder(r.Body).Decode(&next) != nil {
				statusResponse(w, 400, metav1.StatusReasonBadRequest)
				return
			}
			if next.ResourceVersion != k.lease.ResourceVersion || next.UID != k.lease.UID {
				statusResponse(w, 409, metav1.StatusReasonConflict)
				return
			}
			next.ResourceVersion = nextVersion(k.lease.ResourceVersion)
			k.lease = &next
			jsonResponse(w, 200, k.lease)
			return
		}
	}
	statusResponse(w, 403, metav1.StatusReasonForbidden)
}
