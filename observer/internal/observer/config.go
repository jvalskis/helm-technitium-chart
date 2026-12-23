// Copyright (c) 2026 Shane & Contributors
// SPDX-License-Identifier: MIT

package observer

import (
	"fmt"
	"strconv"
	"time"
)

// Config preserves the chart's existing observer environment interface.
type Config struct {
	Namespace, ReleaseName, MemberBase, Domain, LeaseName, PodUID string
	Username, CredentialFile, CAFile                              string
	Members, Port                                                 int
	TokenAuth, VerifyTLS                                          bool
	PollInterval, RequestTimeout, ObservationTimeout              time.Duration
}

func ConfigFromEnv(getenv func(string) string) (Config, error) {
	c := Config{
		Namespace: getenv("NAMESPACE"), ReleaseName: getenv("RELEASE_NAME"),
		MemberBase: getenv("MEMBER_BASE"), Domain: getenv("CLUSTER_DOMAIN"),
		LeaseName: getenv("LEASE_NAME"), PodUID: getenv("POD_UID"),
		Username: getenv("OBSERVER_USER"), CAFile: getenv("CA_FILE"),
		VerifyTLS: true, RequestTimeout: 5 * time.Second, ObservationTimeout: 15 * time.Second,
	}
	for name, value := range map[string]string{
		"NAMESPACE": c.Namespace, "RELEASE_NAME": c.ReleaseName, "MEMBER_BASE": c.MemberBase,
		"CLUSTER_DOMAIN": c.Domain, "LEASE_NAME": c.LeaseName, "POD_UID": c.PodUID,
		"OBSERVER_USER": c.Username,
	} {
		if value == "" {
			return Config{}, fmt.Errorf("%s is required", name)
		}
	}
	secondaries, err := strconv.Atoi(getenv("SECONDARIES"))
	if err != nil || secondaries < 0 || secondaries > 9 {
		return Config{}, fmt.Errorf("SECONDARIES must be an integer from 0 to 9")
	}
	c.Members = secondaries + 1
	c.Port, err = strconv.Atoi(getenv("HTTPS_PORT"))
	if err != nil || c.Port < 1 || c.Port > 65535 {
		return Config{}, fmt.Errorf("HTTPS_PORT must be an integer from 1 to 65535")
	}
	poll, err := strconv.Atoi(getenv("POLL_SECONDS"))
	if err != nil || poll < 5 || poll > 300 {
		return Config{}, fmt.Errorf("POLL_SECONDS must be an integer from 5 to 300")
	}
	c.PollInterval = time.Duration(poll) * time.Second
	if value := getenv("VERIFY_TLS"); value != "" {
		c.VerifyTLS, err = strconv.ParseBool(value)
		if err != nil {
			return Config{}, fmt.Errorf("VERIFY_TLS must be a boolean")
		}
	}
	password, token := getenv("PASSWORD_FILE"), getenv("TOKEN_FILE")
	if (password == "") == (token == "") {
		return Config{}, fmt.Errorf("set exactly one of PASSWORD_FILE and TOKEN_FILE")
	}
	c.TokenAuth, c.CredentialFile = token != "", password
	if c.TokenAuth {
		c.CredentialFile = token
	}
	return c, nil
}

func (c Config) PodName(ordinal int) string    { return fmt.Sprintf("%s-%d", c.MemberBase, ordinal) }
func (c Config) MemberName(ordinal int) string { return c.PodName(ordinal) + "." + c.Domain }
