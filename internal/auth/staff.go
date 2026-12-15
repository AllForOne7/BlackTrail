package auth

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
)

// ErrRoleInvalid is returned for a role that cannot be given from the command line.
var ErrRoleInvalid = errors.New("role must be student, author or admin")

// tempAlphabet has no letters that look alike (l, o) or digits 0, 1.
const (
	tempAlphabet = "abcdefghijkmnpqrstuvwxyz23456789" // 32 characters: five bits each
	tempLen      = 20                                 // 100 bits
)

// TemporaryPassword makes a random password that is written down once and
// changed at the first sign-in, in groups of four: abcd-efgh-jkmn-pqrs-tuvw.
func TemporaryPassword() (string, error) {
	raw := make([]byte, tempLen)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	var b strings.Builder
	for i, v := range raw {
		if i > 0 && i%4 == 0 {
			b.WriteByte('-')
		}
		b.WriteByte(tempAlphabet[int(v)%len(tempAlphabet)]) // 256 is a multiple of 32: no bias
	}
	return b.String(), nil
}

// NewTemporary makes a temporary password together with its hash, for code
// that stores the hash itself, as the administrator's pages do.
func (s *Service) NewTemporary(ctx context.Context) (password, hash string, err error) {
	if password, err = TemporaryPassword(); err != nil {
		return "", "", err
	}
	if hash, err = s.hasher.Hash(ctx, password); err != nil {
		return "", "", err
	}
	return password, hash, nil
}

// CreateStaff adds an account with the given role and a temporary password,
// which is returned once. The account must change it at the first sign-in.
// actor says who did it, for the audit log: the command line has no account.
func (s *Service) CreateStaff(ctx context.Context, handle, role, actor string) (string, error) {
	if !ValidHandle(handle) {
		return "", ErrHandleInvalid
	}
	if role != "student" && role != "author" && role != "admin" {
		return "", ErrRoleInvalid
	}
	password, err := TemporaryPassword()
	if err != nil {
		return "", err
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return "", err
	}
	if _, err := s.store.CreateStaff(ctx, handle, hash, role, actor); err != nil {
		return "", err
	}
	return password, nil
}

// ResetPassword gives an account a new temporary password and ends all its
// sessions. It is what an administrator does when somebody has forgotten theirs.
func (s *Service) ResetPassword(ctx context.Context, handle, actor string) (string, error) {
	acc, err := s.store.AccountByHandle(ctx, handle)
	if err != nil {
		return "", err
	}
	password, err := TemporaryPassword()
	if err != nil {
		return "", err
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		return "", err
	}
	if err := s.store.SetTemporaryPassword(ctx, acc.ID, hash, actor, s.now()); err != nil {
		return "", err
	}
	s.log.Info("password reset", "user", acc.ID, "by", actor)
	return password, nil
}
