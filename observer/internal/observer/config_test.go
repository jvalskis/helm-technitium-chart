package observer

import "testing"

func testEnvironment() map[string]string {
	return map[string]string{"NAMESPACE": "test", "RELEASE_NAME": "dns", "MEMBER_BASE": "dns-technitium-cluster", "CLUSTER_DOMAIN": "cluster.example.test", "LEASE_NAME": "observer", "POD_UID": "synthetic-uid", "OBSERVER_USER": "admin", "SECONDARIES": "2", "HTTPS_PORT": "53443", "POLL_SECONDS": "10", "PASSWORD_FILE": "/synthetic/password"}
}

func TestConfig(t *testing.T) {
	env := testEnvironment()
	c, err := ConfigFromEnv(func(key string) string { return env[key] })
	if err != nil || c.Members != 3 || !c.VerifyTLS || c.TokenAuth {
		t.Fatalf("invalid default configuration: %v", err)
	}
	for _, test := range []struct{ key, value string }{
		{"NAMESPACE", ""}, {"SECONDARIES", "-1"}, {"SECONDARIES", "10"}, {"SECONDARIES", "2.5"},
		{"POLL_SECONDS", "0"}, {"POLL_SECONDS", "301"}, {"HTTPS_PORT", "0"}, {"HTTPS_PORT", "65536"},
		{"PASSWORD_FILE", ""}, {"TOKEN_FILE", "/synthetic/token"}, {"VERIFY_TLS", "invalid"},
	} {
		t.Run(test.key+"="+test.value, func(t *testing.T) {
			values := testEnvironment()
			values[test.key] = test.value
			if _, err := ConfigFromEnv(func(key string) string { return values[key] }); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
	delete(env, "PASSWORD_FILE")
	env["TOKEN_FILE"] = "/synthetic/token"
	env["VERIFY_TLS"] = "false"
	c, err = ConfigFromEnv(func(key string) string { return env[key] })
	if err != nil || !c.TokenAuth || c.VerifyTLS {
		t.Fatalf("token configuration rejected: %v", err)
	}
}
