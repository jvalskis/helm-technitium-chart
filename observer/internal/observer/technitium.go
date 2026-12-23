// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package observer

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrTransport   = errors.New("Technitium request failed")
	ErrAuth        = errors.New("Technitium authentication denied")
	ErrResponse    = errors.New("invalid Technitium response")
	ErrRedirect    = errors.New("Technitium API redirects are not permitted")
	ErrSession     = errors.New("Technitium session expired")
	ErrCertificate = errors.New("peer TLS certificate verification failed")
	ErrAPI         = errors.New("Technitium API rejected the operation")
)

type MemberClient struct {
	http            *http.Client
	base, username  string
	password, token string
	totp            string
	timeout         time.Duration
	fixedToken      bool
	mu              sync.Mutex
}

func NewMemberClient(c Config, ordinal int, ip, credential string) (*MemberClient, error) {
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, errors.New("cannot load system CA trust")
	}
	if c.CAFile != "" {
		pem, err := os.ReadFile(c.CAFile)
		if err != nil || !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("cannot load peer CA bundle")
		}
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // Peer traffic must connect directly to the stable Service IP.
	transport.TLSClientConfig = &tls.Config{
		RootCAs: roots, ServerName: c.MemberName(ordinal), MinVersion: tls.VersionTLS12,
		InsecureSkipVerify: !c.VerifyTLS, // Explicit chart opt-out, primarily for disposable fixtures.
	}
	client := &MemberClient{
		http: &http.Client{Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return ErrRedirect }},
		base: "https://" + net.JoinHostPort(ip, strconv.Itoa(c.Port)), username: c.Username,
		password: credential, fixedToken: c.TokenAuth, totp: c.TOTP, timeout: c.RequestTimeout,
	}
	if c.TokenAuth {
		client.password, client.token = "", credential
	}
	return client, nil
}

func (c *MemberClient) Close() { c.http.CloseIdleConnections() }

type apiResponse struct {
	Status   string          `json:"status"`
	Token    string          `json:"token"`
	Response json.RawMessage `json:"response"`
}

func (c *MemberClient) request(ctx context.Context, path string, form url.Values, token string, timeout time.Duration) (apiResponse, error) {
	requestCtx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		requestCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method, body = http.MethodPost, strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(requestCtx, method, c.base+path, body)
	if err != nil {
		return apiResponse{}, ErrTransport
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return apiResponse{}, ctx.Err()
		}
		if errors.Is(err, ErrRedirect) {
			return apiResponse{}, ErrRedirect
		}
		var certificate *tls.CertificateVerificationError
		if errors.As(err, &certificate) {
			return apiResponse{}, ErrCertificate
		}
		return apiResponse{}, ErrTransport
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return apiResponse{}, ErrAuth
	}
	if response.StatusCode != http.StatusOK {
		if response.StatusCode == 408 || response.StatusCode == 429 || response.StatusCode >= 500 {
			return apiResponse{}, ErrTransport
		}
		return apiResponse{}, ErrAPI
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	var result apiResponse
	if err != nil || len(payload) > 1<<20 || json.Unmarshal(payload, &result) != nil {
		return apiResponse{}, ErrResponse
	}
	if result.Status == "invalid-token" {
		return apiResponse{}, ErrSession
	}
	if result.Status != "ok" {
		if path == "/api/user/login" {
			return apiResponse{}, ErrAuth
		}
		if result.Status == "" {
			return apiResponse{}, ErrResponse
		}
		return apiResponse{}, ErrAPI
	}
	return result, nil
}

func (c *MemberClient) login(ctx context.Context) error {
	if c.token != "" {
		return nil
	}
	if c.fixedToken {
		return ErrAuth
	}
	form := url.Values{
		"user": {c.username}, "pass": {c.password}, "includeInfo": {"false"},
	}
	if c.totp != "" {
		form.Set("totp", c.totp)
	}
	result, err := c.request(ctx, "/api/user/login", form, "", c.timeout)
	if err != nil {
		return err
	}
	if result.Token == "" {
		return ErrResponse
	}
	c.token = result.Token
	return nil
}

func (c *MemberClient) State(ctx context.Context) (*State, error) {
	data, err := c.Call(ctx, "/api/admin/cluster/state", nil, 0)
	if err != nil {
		return nil, err
	}
	return ParseState(data)
}

// Call shares the observer's TLS and session handling with the one-shot hooks.
// Mutations are never retried after uncertain transport or response failures.
func (c *MemberClient) Call(ctx context.Context, path string, form url.Values, timeout time.Duration) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if timeout == 0 {
		timeout = c.timeout
	}
	if err := c.login(ctx); err != nil {
		return nil, err
	}
	result, err := c.request(ctx, path, form, c.token, timeout)
	if errors.Is(err, ErrSession) && !c.fixedToken {
		c.token = ""
		if err = c.login(ctx); err != nil {
			return nil, err
		}
		result, err = c.request(ctx, path, form, c.token, timeout)
	}
	if err != nil {
		return nil, err
	}
	return result.Response, nil
}
