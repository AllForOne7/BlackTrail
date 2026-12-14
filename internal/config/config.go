// Package config reads the settings from BLACKTRAIL_ environment variables.
package config

import (
	"errors"
	"fmt"
	"net"
	"strconv"
)

// Config holds everything the process needs to start.
type Config struct {
	// Addr is the listen address of the HTTP server.
	Addr string
	// DatabaseURL connects with the unprivileged application role.
	DatabaseURL string
	// MigrateDatabaseURL connects with the role that owns the schema.
	// It is set only for the migrate command.
	MigrateDatabaseURL string
	// CookieSecure marks cookies as HTTPS only.
	CookieSecure bool
}

// Load builds the configuration from getenv, which is os.Getenv outside tests.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Addr:               getenv("BLACKTRAIL_ADDR"),
		DatabaseURL:        getenv("BLACKTRAIL_DATABASE_URL"),
		MigrateDatabaseURL: getenv("BLACKTRAIL_MIGRATE_DATABASE_URL"),
	}
	if c.Addr == "" {
		c.Addr = ":8000"
	}
	if _, _, err := net.SplitHostPort(c.Addr); err != nil {
		return Config{}, fmt.Errorf("BLACKTRAIL_ADDR: %w", err)
	}
	if c.DatabaseURL == "" {
		return Config{}, errors.New("BLACKTRAIL_DATABASE_URL is required")
	}
	if v := getenv("BLACKTRAIL_COOKIE_SECURE"); v != "" {
		secure, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("BLACKTRAIL_COOKIE_SECURE: %w", err)
		}
		c.CookieSecure = secure
	}
	return c, nil
}
