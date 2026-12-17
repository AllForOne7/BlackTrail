// Package config reads the settings from BLACKTRAIL_ environment variables.
package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AllForOne7/BlackTrail/internal/tlscert"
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
	// TrustedProxies are the networks of reverse proxies whose X-Forwarded-For
	// header is believed. Empty means the address of the connection is used.
	TrustedProxies []netip.Prefix
	// DataDir holds the files of tasks (in its "files" subdirectory).
	DataDir string
	// TLS is how the server itself speaks HTTPS: "" (plain HTTP, for a proxy or a
	// local machine), "selfsigned" (a certificate made and kept in DataDir/tls for
	// TLSHosts) or "files" (TLSCertFile and TLSKeyFile).
	TLS         string
	TLSHosts    []string
	TLSCertFile string
	TLSKeyFile  string
	// AnswerKey keys the HMAC of the answers. It lives only in the environment:
	// a copy of the database alone does not reveal the answers. Empty when unset;
	// the commands that check or store answers refuse to start without it.
	AnswerKey []byte

	// Limits of sign-in and registration; see docs/auth.md.
	LoginPerMinute     int // per address and name
	LoginAddrPerMinute int // per address
	RegisterPerHour    int // per address
	RegisterBurst      int // accounts one address may make at once
	// RegistrationClosed stops the sign-up page; RegistrationCode, when set, is
	// asked from everybody who signs up.
	RegistrationClosed bool
	RegistrationCode   string
	// OrphanCleanup is what the daily sweep of the file storage does with files
	// that have no record: "report" (the default) only logs them, "delete"
	// removes them after the waiting period, "off" does not run.
	OrphanCleanup string
	// OrphanMinAge is the waiting period: younger files are never judged.
	OrphanMinAge time.Duration
	// HashConcurrency is how many passwords may be hashed at once. Zero means
	// the number of processors, at most four.
	HashConcurrency int
}

// Load builds the configuration from getenv, which is os.Getenv outside tests.
func Load(getenv func(string) string) (Config, error) {
	c := Config{
		Addr:               getenv("BLACKTRAIL_ADDR"),
		DatabaseURL:        getenv("BLACKTRAIL_DATABASE_URL"),
		MigrateDatabaseURL: getenv("BLACKTRAIL_MIGRATE_DATABASE_URL"),
		DataDir:            getenv("BLACKTRAIL_DATA_DIR"),
	}
	if c.Addr == "" {
		c.Addr = ":8000"
	}
	if c.DataDir == "" {
		c.DataDir = "/data"
	}
	if _, _, err := net.SplitHostPort(c.Addr); err != nil {
		return Config{}, fmt.Errorf("BLACKTRAIL_ADDR: %w", err)
	}
	if c.DatabaseURL == "" {
		return Config{}, errors.New("BLACKTRAIL_DATABASE_URL is required")
	}
	var err error
	switch mode := getenv("BLACKTRAIL_TLS"); mode {
	case "":
	case "selfsigned":
		c.TLS = mode
		if c.TLSHosts, err = tlscert.Hosts(getenv("BLACKTRAIL_TLS_HOSTS")); err != nil {
			return Config{}, fmt.Errorf("BLACKTRAIL_TLS_HOSTS: %w", err)
		}
		if len(c.TLSHosts) == 0 {
			return Config{}, errors.New("BLACKTRAIL_TLS_HOSTS: name the address or host the site is opened by, e.g. 203.0.113.5")
		}
	case "files":
		c.TLS = mode
		c.TLSCertFile, c.TLSKeyFile = getenv("BLACKTRAIL_TLS_CERT_FILE"), getenv("BLACKTRAIL_TLS_KEY_FILE")
		if c.TLSCertFile == "" || c.TLSKeyFile == "" {
			return Config{}, errors.New("BLACKTRAIL_TLS_CERT_FILE and BLACKTRAIL_TLS_KEY_FILE are required with BLACKTRAIL_TLS=files")
		}
	default:
		return Config{}, errors.New(`BLACKTRAIL_TLS: must be empty, "selfsigned" or "files"`)
	}
	// Speaking HTTPS itself, the server has no reason to send cookies over plain HTTP.
	c.CookieSecure = c.TLS != ""
	if v := getenv("BLACKTRAIL_COOKIE_SECURE"); v != "" {
		secure, err := strconv.ParseBool(v)
		if err != nil {
			return Config{}, fmt.Errorf("BLACKTRAIL_COOKIE_SECURE: %w", err)
		}
		if c.TLS != "" && !secure {
			return Config{}, errors.New("BLACKTRAIL_COOKIE_SECURE=false cannot be combined with BLACKTRAIL_TLS")
		}
		c.CookieSecure = secure
	}
	if c.AnswerKey, err = answerKey(getenv("BLACKTRAIL_ANSWER_KEY")); err != nil {
		return Config{}, fmt.Errorf("BLACKTRAIL_ANSWER_KEY: %w", err)
	}
	if c.TrustedProxies, err = proxies(getenv("BLACKTRAIL_TRUSTED_PROXIES")); err != nil {
		return Config{}, fmt.Errorf("BLACKTRAIL_TRUSTED_PROXIES: %w", err)
	}
	for _, n := range []struct {
		name          string
		dst           *int
		def, min, max int
	}{
		{"BLACKTRAIL_LOGIN_PER_MINUTE", &c.LoginPerMinute, 10, 1, 1000},
		{"BLACKTRAIL_LOGIN_ADDR_PER_MINUTE", &c.LoginAddrPerMinute, 120, 1, 10000},
		{"BLACKTRAIL_REGISTER_PER_HOUR", &c.RegisterPerHour, 120, 1, 100000},
		{"BLACKTRAIL_REGISTER_BURST", &c.RegisterBurst, 100, 1, 10000},
		// Each check holds 46 MiB and the container has 512 MiB: more than four at once would risk running out.
		{"BLACKTRAIL_HASH_CONCURRENCY", &c.HashConcurrency, 0, 0, 4},
	} {
		if *n.dst, err = number(getenv(n.name), n.def, n.min, n.max); err != nil {
			return Config{}, fmt.Errorf("%s: %w", n.name, err)
		}
	}
	switch mode := getenv("BLACKTRAIL_REGISTRATION"); mode {
	case "", "open":
	case "closed":
		c.RegistrationClosed = true
	default:
		return Config{}, errors.New(`BLACKTRAIL_REGISTRATION: must be "open" or "closed"`)
	}
	c.RegistrationCode = strings.TrimSpace(getenv("BLACKTRAIL_REGISTRATION_CODE"))
	if n := utf8.RuneCountInString(c.RegistrationCode); n != 0 && (n < 6 || n > 64) {
		return Config{}, errors.New("BLACKTRAIL_REGISTRATION_CODE: must be from 6 to 64 characters")
	}
	switch mode := getenv("BLACKTRAIL_ORPHAN_CLEANUP"); mode {
	case "", "report":
		c.OrphanCleanup = "report"
	case "delete", "off":
		c.OrphanCleanup = mode
	default:
		return Config{}, errors.New(`BLACKTRAIL_ORPHAN_CLEANUP: must be "report", "delete" or "off"`)
	}
	hours, err := number(getenv("BLACKTRAIL_ORPHAN_MIN_AGE_HOURS"), 24, 1, 24*90)
	if err != nil {
		return Config{}, fmt.Errorf("BLACKTRAIL_ORPHAN_MIN_AGE_HOURS: %w", err)
	}
	c.OrphanMinAge = time.Duration(hours) * time.Hour
	if c.LoginPerMinute > c.LoginAddrPerMinute {
		c.LoginAddrPerMinute = c.LoginPerMinute // one name cannot be allowed more than the whole address
	}
	return c, nil
}

// answerKey reads the key as 64 hexadecimal characters (32 bytes). An empty
// value means no key; an obviously weak one (one repeated byte) is refused.
func answerKey(v string) ([]byte, error) {
	if v == "" {
		return nil, nil
	}
	key, err := hex.DecodeString(v)
	if err != nil || len(key) != 32 {
		return nil, errors.New("must be 64 hexadecimal characters (32 random bytes)")
	}
	same := true
	for _, b := range key[1:] {
		same = same && b == key[0]
	}
	if same {
		return nil, errors.New("must be random, not one repeated byte")
	}
	return key, nil
}

// number reads a whole number from 0 to max; an empty value gives def.
func number(v string, def, min, max int) (int, error) {
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < min || n > max {
		return 0, fmt.Errorf("must be a whole number from %d to %d", min, max)
	}
	return n, nil
}

// proxies reads a comma separated list of networks or single addresses. A list
// that would trust the whole internet is refused: it would let anybody choose
// the address they are seen from.
func proxies(v string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for item := range strings.SplitSeq(v, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		p, err := netip.ParsePrefix(item)
		if err != nil {
			a, aerr := netip.ParseAddr(item)
			if aerr != nil {
				return nil, fmt.Errorf("%q is not an address or a network", item)
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		if p.Bits() == 0 {
			return nil, fmt.Errorf("%q would trust every address", item)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}
