package config

import "testing"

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
	} {
		if _, err := Load(env(m)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}
