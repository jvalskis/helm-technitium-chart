// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

// Package smoke is restricted to the disposable one-member CI fixture.
package smoke

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jvalskis/helm-technitium-chart/observer/internal/observer"
	"golang.org/x/net/dns/dnsmessage"
	"k8s.io/apimachinery/pkg/util/uuid"
	"k8s.io/apimachinery/pkg/util/wait"
)

func resolve(ctx context.Context, name string) (string, error) {
	addresses, err := (&net.Resolver{PreferGo: true}).LookupIPAddr(ctx, name)
	if err != nil {
		return "", errors.New("cannot resolve smoke Service")
	}
	for _, address := range addresses {
		if ip := address.IP.To4(); ip != nil {
			return ip.String(), nil
		}
	}
	return "", errors.New("smoke Service has no IPv4 address")
}

func checkSOA(ctx context.Context, address, zone, network string) error {
	name, err := dnsmessage.NewName(zone + ".")
	if err != nil {
		return err
	}
	message := dnsmessage.Message{Header: dnsmessage.Header{ID: 0xD150}, Questions: []dnsmessage.Question{{Name: name, Type: dnsmessage.TypeSOA, Class: dnsmessage.ClassINET}}}
	query, err := message.Pack()
	if err != nil {
		return err
	}
	connection, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, address)
	if err != nil {
		return err
	}
	defer connection.Close()
	stop := context.AfterFunc(ctx, func() { _ = connection.Close() })
	defer stop()
	deadline := time.Now().Add(5 * time.Second)
	if end, ok := ctx.Deadline(); ok && end.Before(deadline) {
		deadline = end
	}
	if err := connection.SetDeadline(deadline); err != nil {
		return err
	}
	if network == "tcp" {
		query = append(binary.BigEndian.AppendUint16(nil, uint16(len(query))), query...)
	}
	if _, err := io.Copy(connection, strings.NewReader(string(query))); err != nil {
		return err
	}
	var response []byte
	if network == "tcp" {
		var size [2]byte
		if _, err := io.ReadFull(connection, size[:]); err != nil {
			return err
		}
		response = make([]byte, binary.BigEndian.Uint16(size[:]))
		if _, err := io.ReadFull(connection, response); err != nil {
			return err
		}
	} else {
		response = make([]byte, 65535)
		n, err := connection.Read(response)
		if err != nil {
			return err
		}
		response = response[:n]
	}
	return validateSOA(response, zone)
}

func validateSOA(response []byte, zone string) error {
	var answer dnsmessage.Message
	if err := answer.Unpack(response); err != nil {
		return errors.New("invalid DNS response")
	}
	zoneName := zone + "."
	matchesZone := func(name dnsmessage.Name) bool {
		// The generated zone is ASCII. Equal byte lengths exclude Unicode case-fold equivalents.
		return int(name.Length) == len(zoneName) && strings.EqualFold(name.String(), zoneName)
	}
	if answer.ID != 0xD150 || !answer.Response || !answer.Authoritative || answer.Truncated || answer.RCode != dnsmessage.RCodeSuccess || len(answer.Questions) != 1 {
		return errors.New("DNS did not return an authoritative successful SOA answer")
	}
	question := answer.Questions[0]
	if !matchesZone(question.Name) || question.Type != dnsmessage.TypeSOA || question.Class != dnsmessage.ClassINET {
		return errors.New("DNS response does not match the SOA question")
	}
	for _, record := range answer.Answers {
		if _, ok := record.Body.(*dnsmessage.SOAResource); ok && record.Header.Class == dnsmessage.ClassINET && matchesZone(record.Header.Name) {
			return nil
		}
	}
	return fmt.Errorf("DNS response contains no IN-class SOA record for %s", zoneName)
}

func Run(ctx context.Context, getenv func(string) string, log *slog.Logger) (err error) {
	if getenv("NAMESPACE") != "technitium-smoke" || getenv("SECONDARIES") != "0" {
		return errors.New("smoke check requires the disposable one-member fixture")
	}
	credential, err := os.ReadFile(getenv("PASSWORD_FILE"))
	if err != nil || string(credential) != "synthetic-chart-test-only" {
		return errors.New("smoke check requires the synthetic chart credentials")
	}
	port, err := strconv.Atoi(getenv("HTTPS_PORT"))
	if err != nil || port < 1 || port > 65535 {
		return errors.New("invalid smoke HTTPS port")
	}
	verify, err := strconv.ParseBool(getenv("VERIFY_TLS"))
	if err != nil {
		return errors.New("invalid smoke TLS option")
	}
	cfg := observer.Config{Namespace: getenv("NAMESPACE"), MemberBase: getenv("MEMBER_BASE"), Domain: getenv("CLUSTER_DOMAIN"), Members: 1, Username: getenv("OBSERVER_USER"), Port: port, VerifyTLS: verify, CAFile: getenv("CA_FILE"), RequestTimeout: 5 * time.Second}
	if cfg.MemberBase == "" || cfg.Domain == "" || cfg.Username == "" {
		return errors.New("smoke member identity is required")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	fullname := strings.TrimSuffix(cfg.MemberBase, "-cluster")
	ip, err := resolve(ctx, fullname+"-web")
	if err != nil {
		return err
	}
	client, err := observer.NewMemberClient(cfg, 0, ip, string(credential))
	if err != nil {
		return err
	}
	defer client.Close()
	var state *observer.State
	err = wait.PollUntilContextCancel(ctx, time.Second, true, func(ctx context.Context) (bool, error) {
		var err error
		state, err = client.State(ctx)
		if errors.Is(err, observer.ErrTransport) || errors.Is(err, observer.ErrResponse) || errors.Is(err, observer.ErrInvalidState) {
			return false, nil
		}
		return err == nil, err
	})
	if err != nil {
		return err
	}
	peerIP, err := resolve(ctx, cfg.PodName(0)+"-web")
	if err != nil {
		return err
	}
	if state.Primary() == nil || !state.Initialized || state.Name != cfg.MemberName(0) || state.Domain != cfg.Domain || len(state.Nodes) != 1 || state.Primary().Name != cfg.MemberName(0) || !slices.Contains(state.Primary().Addresses, peerIP) {
		return errors.New("primary Service did not reach the initialized one-member cluster")
	}
	zone := "chart-smoke-" + string(uuid.NewUUID())[:8] + ".example.test"
	if _, err := client.Call(ctx, "/api/zones/create", url.Values{"zone": {zone}, "type": {"Primary"}}, 0); err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, deleteErr := client.Call(cleanup, "/api/zones/delete", url.Values{"zone": {zone}}, 0)
		err = errors.Join(err, deleteErr)
	}()
	dnsIP, err := resolve(ctx, fullname+"-dns")
	if err != nil {
		return err
	}
	for _, network := range []string{"udp", "tcp"} {
		if err := checkSOA(ctx, net.JoinHostPort(dnsIP, "53"), zone, network); err != nil {
			return fmt.Errorf("%s DNS smoke check failed: %w", network, err)
		}
	}
	log.Info("one-member initialization, primary routing and UDP/TCP DNS checks passed")
	return nil
}
