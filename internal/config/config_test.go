package config

import (
	"net/netip"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"BLACKTRAIL_DATABASE_URL": "postgres://db/x"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":8000" || c.CookieSecure || c.MigrateDatabaseURL != "" {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestLoadRejects(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"no database url": {},
		"bad address":     {"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_ADDR": "8000"},
		"bad boolean":     {"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_COOKIE_SECURE": "yes please"},
		// Zero would close sign-in for everybody or leave registration unlimited.
		"zero login limit":    {"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_LOGIN_PER_MINUTE": "0"},
		"zero address limit":  {"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_LOGIN_ADDR_PER_MINUTE": "0"},
		"zero register limit": {"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_REGISTER_PER_HOUR": "0"},
		"too many hash slots": {"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_HASH_CONCURRENCY": "5"},
		"negative limit":      {"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_LOGIN_PER_MINUTE": "-1"},
		"short answer key":    {"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_ANSWER_KEY": "abcd"},
		"non-hex answer key":  {"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_ANSWER_KEY": strings.Repeat("zz", 32)},
		"repeated answer key": {"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_ANSWER_KEY": strings.Repeat("ab", 32)},
	} {
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestTLSSettings(t *testing.T) {
	base := map[string]string{"BLACKTRAIL_DATABASE_URL": "x"}
	with := func(kv ...string) func(string) string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return env(m)
	}

	c, err := Load(with("BLACKTRAIL_TLS", "selfsigned", "BLACKTRAIL_TLS_HOSTS", "203.0.113.5, bt.example.org"))
	if err != nil {
		t.Fatal(err)
	}
	if c.TLS != "selfsigned" || len(c.TLSHosts) != 2 || !c.CookieSecure {
		t.Errorf("selfsigned: %+v (cookies must become Secure on their own)", c)
	}
	// An empty value, as compose passes when the variable is unset, keeps the default.
	if c, err := Load(with("BLACKTRAIL_TLS", "selfsigned", "BLACKTRAIL_TLS_HOSTS", "203.0.113.5", "BLACKTRAIL_COOKIE_SECURE", "")); err != nil || !c.CookieSecure {
		t.Errorf("empty cookie setting: %v, %+v", err, c)
	}
	if c, err := Load(with("BLACKTRAIL_TLS", "files", "BLACKTRAIL_TLS_CERT_FILE", "/c.pem", "BLACKTRAIL_TLS_KEY_FILE", "/k.pem")); err != nil || c.TLS != "files" {
		t.Errorf("files: %v, %+v", err, c)
	}

	for name, f := range map[string]func(string) string{
		"unknown mode":          with("BLACKTRAIL_TLS", "yes"),
		"no hosts":              with("BLACKTRAIL_TLS", "selfsigned"),
		"bad host":              with("BLACKTRAIL_TLS", "selfsigned", "BLACKTRAIL_TLS_HOSTS", "a b"),
		"files without a key":   with("BLACKTRAIL_TLS", "files", "BLACKTRAIL_TLS_CERT_FILE", "/c.pem"),
		"cookies over plain":    with("BLACKTRAIL_TLS", "selfsigned", "BLACKTRAIL_TLS_HOSTS", "203.0.113.5", "BLACKTRAIL_COOKIE_SECURE", "false"),
		"cookie setting broken": with("BLACKTRAIL_TLS", "selfsigned", "BLACKTRAIL_TLS_HOSTS", "203.0.113.5", "BLACKTRAIL_COOKIE_SECURE", "maybe"),
	} {
		if _, err := Load(f); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestLoadProxiesAndLimits(t *testing.T) {
	c, err := Load(env(map[string]string{
		"BLACKTRAIL_DATABASE_URL":      "x",
		"BLACKTRAIL_TRUSTED_PROXIES":   " 10.0.0.0/8, 172.18.0.3 ,fd00::/8",
		"BLACKTRAIL_LOGIN_PER_MINUTE":  "170",
		"BLACKTRAIL_HASH_CONCURRENCY":  "2",
		"BLACKTRAIL_REGISTER_PER_HOUR": "200",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("172.18.0.3/32"), netip.MustParsePrefix("fd00::/8")}
	if len(c.TrustedProxies) != 3 {
		t.Fatalf("proxies %v", c.TrustedProxies)
	}
	for i, p := range want {
		if c.TrustedProxies[i] != p {
			t.Errorf("proxy %d = %v, want %v", i, c.TrustedProxies[i], p)
		}
	}
	if c.LoginPerMinute != 170 || c.LoginAddrPerMinute != 170 || c.HashConcurrency != 2 || c.RegisterPerHour != 200 {
		t.Errorf("limits %+v: one name must not be allowed more than the whole address", c)
	}
}

func TestAnswerKey(t *testing.T) {
	key := "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	c, err := Load(env(map[string]string{"BLACKTRAIL_DATABASE_URL": "x", "BLACKTRAIL_ANSWER_KEY": key}))
	if err != nil || len(c.AnswerKey) != 32 || c.AnswerKey[31] != 0x1f {
		t.Fatalf("key not read: %v %v", c.AnswerKey, err)
	}
	c, err = Load(env(map[string]string{"BLACKTRAIL_DATABASE_URL": "x"}))
	if err != nil || c.AnswerKey != nil {
		t.Fatalf("an unset key must stay empty: %v %v", c.AnswerKey, err)
	}
}

func TestOrphanCleanupSettings(t *testing.T) {
	base := map[string]string{"BLACKTRAIL_DATABASE_URL": "x"}
	with := func(k, v string) map[string]string {
		m := map[string]string{}
		for a, b := range base {
			m[a] = b
		}
		m[k] = v
		return m
	}
	c, err := Load(env(base))
	if err != nil || c.OrphanCleanup != "report" || c.OrphanMinAge != 24*time.Hour {
		t.Fatalf("defaults: %+v %v", c, err)
	}
	for _, mode := range []string{"report", "delete", "off"} {
		if c, err := Load(env(with("BLACKTRAIL_ORPHAN_CLEANUP", mode))); err != nil || c.OrphanCleanup != mode {
			t.Errorf("%s: %+v %v", mode, c.OrphanCleanup, err)
		}
	}
	if c, err := Load(env(with("BLACKTRAIL_ORPHAN_MIN_AGE_HOURS", "72"))); err != nil || c.OrphanMinAge != 72*time.Hour {
		t.Errorf("age: %v %v", c.OrphanMinAge, err)
	}
	for k, v := range map[string]string{"BLACKTRAIL_ORPHAN_CLEANUP": "yes", "BLACKTRAIL_ORPHAN_MIN_AGE_HOURS": "0"} {
		if _, err := Load(env(with(k, v))); err == nil {
			t.Errorf("%s=%s was accepted", k, v)
		}
	}
	if _, err := Load(env(with("BLACKTRAIL_ORPHAN_MIN_AGE_HOURS", "99999"))); err == nil {
		t.Error("a huge age was accepted")
	}
}
