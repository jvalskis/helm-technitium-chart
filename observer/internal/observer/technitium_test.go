// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package observer

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func tlsFixture(t *testing.T, c Config, handler http.Handler, names []string, expired bool) (Config, *httptest.Server) {
	t.Helper()
	public, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Synthetic observer test CA"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, public, key)
	if err != nil {
		t.Fatal(err)
	}
	leafPublic, leafKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: names, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if expired {
		leaf.NotBefore = time.Now().Add(-3 * time.Hour)
		leaf.NotAfter = time.Now().Add(-2 * time.Hour)
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leaf, ca, leafPublic, key)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{leafDER, caDER}, PrivateKey: leafKey}}, MinVersion: tls.VersionTLS12}
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	_, port, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	c.Port, _ = strconv.Atoi(port)
	c.CAFile = filepath.Join(t.TempDir(), "ca.crt")
	if err := os.WriteFile(c.CAFile, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0600); err != nil {
		t.Fatal(err)
	}
	c.RequestTimeout = time.Second
	return c, server
}

func okState(w http.ResponseWriter, c Config, ordinal int) {
	indices := make([]int, c.Members)
	ips := make([]string, c.Members)
	for i := range c.Members {
		indices[i] = i
		ips[i] = "127.0.0.1"
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "response": json.RawMessage(stateJSON(testState(c, ordinal, 0, indices, ips)))})
}

func TestTLSIdentityAndTrust(t *testing.T) {
	for _, test := range []struct {
		name                               string
		trusted, matching, expired, verify bool
		want                               error
	}{
		{"trusted name over Service IP", true, true, false, true, nil},
		{"unknown CA", false, true, false, true, ErrCertificate},
		{"wrong member name", true, false, false, true, ErrCertificate},
		{"expired certificate", true, true, true, true, ErrCertificate},
		{"explicit verification opt-out", false, false, true, false, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := testConfig()
			c.Members = 1
			c.TokenAuth = true
			c.VerifyTLS = test.verify
			names := []string{c.MemberName(0)}
			if !test.matching {
				names = []string{"wrong.example.test"}
			}
			var requests atomic.Int32
			c, _ = tlsFixture(t, c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1); okState(w, c, 0) }), names, test.expired)
			if !test.trusted {
				c.CAFile = ""
			}
			client, err := NewMemberClient(c, 0, "127.0.0.1", "synthetic-token")
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			_, err = client.State(context.Background())
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v, want %v", err, test.want)
			}
			if test.want != nil && requests.Load() != 0 {
				t.Fatal("TLS failure sent an HTTP request")
			}
		})
	}
}

func TestSessionsAreReusedAndRefreshed(t *testing.T) {
	c := testConfig()
	c.Members = 1
	var logins, states atomic.Int32
	c, _ = tlsFixture(t, c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/user/login" {
			if r.Method != http.MethodPost {
				t.Error("login must use POST")
			}
			_ = r.ParseForm()
			if r.Form.Get("user") != "admin" || r.Form.Get("pass") != "synthetic-password" {
				t.Error("incorrect login form")
			}
			_, _ = fmt.Fprintf(w, `{"status":"ok","token":"session-%d"}`, logins.Add(1))
			return
		}
		call := states.Add(1)
		if call == 2 {
			_, _ = io.WriteString(w, `{"status":"invalid-token"}`)
			return
		}
		okState(w, c, 0)
	}), []string{c.MemberName(0)}, false)
	client, err := NewMemberClient(c, 0, "127.0.0.1", "synthetic-password")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	for range 3 {
		if _, err := client.State(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if logins.Load() != 2 || states.Load() != 4 {
		t.Fatalf("login/state calls = %d/%d", logins.Load(), states.Load())
	}
}

func TestPermanentAuthenticationFailuresDoNotRelogin(t *testing.T) {
	for _, test := range []struct {
		name   string
		fixed  bool
		status int
		body   string
		want   error
	}{
		{"403 with cached session", false, 403, `{"status":"error"}`, ErrAuth},
		{"fixed token expires", true, 200, `{"status":"invalid-token"}`, ErrSession},
		{"fixed token denied", true, 401, `{"status":"error"}`, ErrAuth},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := testConfig()
			c.Members = 1
			c.TokenAuth = test.fixed
			var logins atomic.Int32
			c, _ = tlsFixture(t, c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/user/login" {
					logins.Add(1)
					_, _ = io.WriteString(w, `{"status":"ok","token":"synthetic-session"}`)
					return
				}
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}), []string{c.MemberName(0)}, false)
			client, err := NewMemberClient(c, 0, "127.0.0.1", "synthetic-credential")
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			_, err = client.State(context.Background())
			if !errors.Is(err, test.want) {
				t.Fatalf("error = %v", err)
			}
			want := int32(1)
			if test.fixed {
				want = 0
			}
			if logins.Load() != want {
				t.Fatal("authentication failure triggered extra login")
			}
		})
	}
}

func TestRedirectCannotForwardCredentials(t *testing.T) {
	var forwarded atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Add(1) }))
	defer target.Close()
	c := testConfig()
	c.Members = 1
	c, _ = tlsFixture(t, c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}), []string{c.MemberName(0)}, false)
	client, err := NewMemberClient(c, 0, "127.0.0.1", "synthetic-password")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_, err = client.State(context.Background())
	if !errors.Is(err, ErrRedirect) || forwarded.Load() != 0 {
		t.Fatal("redirect policy failed")
	}
}

func TestMalformedAndTruncatedResponsesAreSafe(t *testing.T) {
	for _, body := range []string{`{"status":"ok","response":`, `{"status":"ok"} {"extra":true}`, `null`, `{"status":"error","errorMessage":"synthetic-password"}`, strings.Repeat(" ", 1<<20) + `{}`} {
		c := testConfig()
		c.Members = 1
		c.TokenAuth = true
		c, _ = tlsFixture(t, c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, body) }), []string{c.MemberName(0)}, false)
		client, err := NewMemberClient(c, 0, "127.0.0.1", "synthetic-token")
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.State(context.Background())
		client.Close()
		if err == nil || strings.Contains(err.Error(), "synthetic-password") {
			t.Fatal("response was accepted or included unsafe server diagnostics")
		}
	}
}

func TestRequestCancellation(t *testing.T) {
	c := testConfig()
	c.Members = 1
	c.TokenAuth = true
	entered := make(chan struct{})
	release := make(chan struct{})
	c, _ = tlsFixture(t, c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}), []string{c.MemberName(0)}, false)
	defer close(release)
	client, err := NewMemberClient(c, 0, "127.0.0.1", "synthetic-token")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := client.State(ctx); done <- err }()
	<-entered
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled request did not stop")
	}
}

func TestHookTOTPAndMutationTimeout(t *testing.T) {
	c := testConfig()
	c.Members = 1
	c.TOTP = "123456"
	var mutations atomic.Int32
	c, _ = tlsFixture(t, c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/user/login" {
			if err := r.ParseForm(); err != nil || r.Form.Get("totp") != "123456" || r.Form.Get("pass") != "synthetic-password" {
				t.Error("hook login omitted credentials or TOTP")
				w.WriteHeader(403)
				return
			}
			_, _ = io.WriteString(w, `{"status":"ok","token":"synthetic-session"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer synthetic-session" {
			t.Error("mutation omitted its session")
		}
		mutations.Add(1)
		time.Sleep(200 * time.Millisecond)
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	}), []string{c.MemberName(0)}, false)
	c.RequestTimeout = 100 * time.Millisecond
	client, err := NewMemberClient(c, 0, "127.0.0.1", "synthetic-password")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Call(context.Background(), "/api/admin/cluster/init", url.Values{"clusterDomain": {c.Domain}}, time.Second); err != nil {
		t.Fatalf("long-running mutation used the short observation timeout: %v", err)
	}
	if mutations.Load() != 1 {
		t.Fatal("mutation was repeated")
	}
}

func TestAPIErrorsAndUncertainMutationAreNotRetried(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		body   string
		want   error
	}{
		{"explicit API rejection", 200, `{"status":"error","errorMessage":"synthetic-password"}`, ErrAPI},
		{"permanent HTTP error", 400, `{}`, ErrAPI},
		{"unavailable server", 503, `{}`, ErrTransport},
		{"incomplete response", 200, `{"status":"ok"`, ErrResponse},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := testConfig()
			c.Members = 1
			c.TokenAuth = true
			var calls atomic.Int32
			c, _ = tlsFixture(t, c, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			}), []string{c.MemberName(0)}, false)
			client, err := NewMemberClient(c, 0, "127.0.0.1", "synthetic-token")
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			_, err = client.Call(context.Background(), "/api/admin/cluster/initJoin", url.Values{"primaryNodePassword": {"synthetic-password"}}, time.Second)
			if !errors.Is(err, test.want) || calls.Load() != 1 {
				t.Fatalf("mutation calls/error = %d/%v", calls.Load(), err)
			}
			if strings.Contains(err.Error(), "synthetic-password") {
				t.Fatal("API error disclosed a credential")
			}
		})
	}
}
