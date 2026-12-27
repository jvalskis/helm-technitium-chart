// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package hooks

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/jvalskis/helm-technitium-chart/observer/internal/observer"
)

type Config struct {
	Peer               observer.Config
	Password, Networks string
	AllowInitialize    bool
}

func ConfigFromEnv(getenv func(string) string, guard bool) (Config, error) {
	c := Config{Peer: observer.Config{Namespace: getenv("NAMESPACE"), Domain: getenv("CLUSTER_DOMAIN"),
		MemberBase: getenv("MEMBER_BASE"), ReleaseName: getenv("RELEASE_NAME"),
		Username: getenv("ADMIN_USER"), TOTP: getenv("PRIMARY_TOTP"), CAFile: getenv("CA_FILE"),
		VerifyTLS: true, RequestTimeout: 5 * time.Second}, Password: getenv("ADMIN_PASSWORD"), Networks: getenv("POD_NETWORKS")}
	if guard {
		c.Peer.MemberBase = getenv("STATEFULSET_NAME")
	}
	for name, value := range map[string]string{"NAMESPACE": c.Peer.Namespace, "CLUSTER_DOMAIN": c.Peer.Domain, "member name": c.Peer.MemberBase} {
		if strings.TrimSpace(value) == "" {
			return Config{}, fmt.Errorf("%s is required", name)
		}
	}
	count, err := strconv.Atoi(getenv("SECONDARIES"))
	if err != nil || count < 0 || count > 9 {
		return Config{}, fmt.Errorf("SECONDARIES must be an integer from 0 to 9")
	}
	c.Peer.Members = count + 1
	if guard {
		if c.Peer.ReleaseName == "" {
			return Config{}, fmt.Errorf("RELEASE_NAME is required")
		}
		return c, nil
	}
	c.Peer.Port, err = strconv.Atoi(getenv("HTTPS_PORT"))
	if err != nil || c.Peer.Port < 1 || c.Peer.Port > 65535 {
		return Config{}, fmt.Errorf("HTTPS_PORT must be an integer from 1 to 65535")
	}
	if c.Peer.Username == "" || c.Password == "" || c.Networks == "" {
		return Config{}, fmt.Errorf("ADMIN_USER, ADMIN_PASSWORD and POD_NETWORKS are required")
	}
	networks := strings.Split(c.Networks, ",")
	for i, entry := range networks {
		networks[i] = strings.TrimSpace(entry)
		if _, err := netip.ParsePrefix(networks[i]); err != nil {
			return Config{}, fmt.Errorf("POD_NETWORKS entry %d (%q) must be a CIDR prefix", i+1, entry)
		}
	}
	c.Networks = strings.Join(networks, ",")
	for name, dest := range map[string]*bool{"VERIFY_TLS": &c.Peer.VerifyTLS, "ALLOW_INITIALIZE": &c.AllowInitialize} {
		if value := getenv(name); value != "" {
			*dest, err = strconv.ParseBool(value)
			if err != nil {
				return Config{}, fmt.Errorf("%s must be a boolean", name)
			}
		}
	}
	return c, nil
}
