package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
)

// A device token says that this browser has signed in to one account before. It
// is signed by the server and names no account: it is checked against the name
// that is being signed in to. With it the sign-in has limits of its own, so that
// somebody behind the same address (a classroom, a shared gateway) cannot lock
// the owner out by failing on purpose.
//
// It is not a session and opens nothing without the password.

// deviceToken makes a token for the account of this name.
func (s *Service) deviceToken(name string) string {
	id := make([]byte, 12)
	if _, err := rand.Read(id); err != nil {
		return "" // without a token the ordinary limits apply
	}
	body := hex.EncodeToString(id) + "." + strconv.FormatInt(s.now().Add(knownFor).Unix(), 10)
	return body + "." + s.deviceMAC(name, body)
}

// trustedDevice returns the identifier of the device when token was made here
// for this name and has not expired.
func (s *Service) trustedDevice(token, name string) (string, bool) {
	i := strings.LastIndexByte(token, '.')
	if i < 0 || len(token) > 128 {
		return "", false
	}
	body, mac := token[:i], token[i+1:]
	if !hmac.Equal([]byte(mac), []byte(s.deviceMAC(name, body))) {
		return "", false
	}
	id, until, ok := strings.Cut(body, ".")
	if !ok {
		return "", false
	}
	seconds, err := strconv.ParseInt(until, 10, 64)
	if err != nil || s.now().Unix() >= seconds {
		return "", false
	}
	return id, true
}

func (s *Service) deviceMAC(name, body string) string {
	m := hmac.New(sha256.New, s.deviceKey)
	m.Write([]byte(strings.ToLower(name) + "\n" + body))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
