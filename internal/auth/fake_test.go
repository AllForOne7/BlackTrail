package auth

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

// fakeStore keeps everything in memory and follows the rules of the SQL store.
type fakeStore struct {
	mu       sync.Mutex
	nextID   int64
	users    map[int64]*fakeUser
	sessions map[string]*fakeSession

	audit   []string
	lookups int // AccountByHandle calls
	touches int
}

type fakeUser struct {
	Account
	lang, theme, about string
}

type fakeSession struct {
	userID            int64
	created, lastSeen time.Time
	expires           time.Time
	hash              []byte
	createdSeq        int
}

func newFakeStore() *fakeStore {
	return &fakeStore{users: map[int64]*fakeUser{}, sessions: map[string]*fakeSession{}}
}

func (f *fakeStore) CreateUser(_ context.Context, handle, hash string, s NewSession) (User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if strings.EqualFold(u.Handle, handle) {
			return User{}, ErrHandleTaken
		}
	}
	f.nextID++
	u := &fakeUser{Account: Account{User: User{ID: f.nextID, Handle: handle, Role: "student", Active: true, CreatedAt: s.Now}, PasswordHash: hash}}
	f.users[u.ID] = u
	f.addSession(u.ID, s)
	return u.User, nil
}

func (f *fakeStore) addSession(userID int64, s NewSession) {
	f.sessions[string(s.TokenHash)] = &fakeSession{userID: userID, created: s.Now, lastSeen: s.Now, expires: s.ExpiresAt,
		hash: s.TokenHash, createdSeq: len(f.sessions) + int(s.Now.UnixNano()%1000)}
}

func (f *fakeStore) AccountByHandle(_ context.Context, handle string) (Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lookups++
	for _, u := range f.users {
		if strings.EqualFold(u.Handle, handle) {
			return u.Account, nil
		}
	}
	return Account{}, ErrNotFound
}

func (f *fakeStore) AccountByID(_ context.Context, id int64) (Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.users[id]; ok {
		return u.Account, nil
	}
	return Account{}, ErrNotFound
}

func (f *fakeStore) StartSession(_ context.Context, userID int64, hash string, s NewSession) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[userID]
	if !ok || u.PasswordHash != hash || !u.Active {
		return false, nil
	}
	f.addSession(userID, s)
	// Keep the newest MaxSessions.
	var mine []*fakeSession
	for _, se := range f.sessions {
		if se.userID == userID {
			mine = append(mine, se)
		}
	}
	sort.Slice(mine, func(i, j int) bool { return mine[i].created.Before(mine[j].created) })
	for len(mine) > MaxSessions {
		delete(f.sessions, string(mine[0].hash))
		mine = mine[1:]
	}
	return true, nil
}

func (f *fakeStore) SessionByHash(_ context.Context, h []byte, now time.Time) (SessionInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	se, ok := f.sessions[string(h)]
	if !ok || !se.expires.After(now) {
		return SessionInfo{}, ErrNotFound
	}
	u := f.users[se.userID]
	if u == nil || !u.Active {
		return SessionInfo{}, ErrNotFound
	}
	return SessionInfo{User: u.User, Lang: u.lang, Theme: u.theme, LastSeenAt: se.lastSeen, ExpiresAt: se.expires}, nil
}

func (f *fakeStore) TouchSession(_ context.Context, h []byte, now time.Time, gap time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if se, ok := f.sessions[string(h)]; ok && se.lastSeen.Before(now.Add(-gap)) {
		se.lastSeen = now
		f.touches++
	}
	return nil
}

func (f *fakeStore) EndSession(_ context.Context, h []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.sessions, string(h))
	return nil
}

func (f *fakeStore) EndUserSessions(_ context.Context, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dropUser(id, nil)
	return nil
}

func (f *fakeStore) dropUser(id int64, keep []byte) {
	for k, se := range f.sessions {
		if se.userID == id && string(se.hash) != string(keep) {
			delete(f.sessions, k)
		}
	}
}

func (f *fakeStore) ChangePassword(_ context.Context, id int64, oldHash, newHash string, keep []byte, _ time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u, ok := f.users[id]
	if !ok || u.PasswordHash != oldHash {
		return false, nil
	}
	u.PasswordHash = newHash
	u.MustChange = false
	f.dropUser(id, keep)
	return true, nil
}

func (f *fakeStore) RotateHash(_ context.Context, id int64, oldHash, newHash string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.users[id]; ok && u.PasswordHash == oldHash {
		u.PasswordHash = newHash
	}
	return nil
}

func (f *fakeStore) DeleteStaleSessions(_ context.Context, now time.Time, maxIdle time.Duration) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n int64
	for k, se := range f.sessions {
		if !se.expires.After(now) || se.lastSeen.Before(now.Add(-maxIdle)) {
			delete(f.sessions, k)
			n++
		}
	}
	return n, nil
}

// sessionsOf counts the sessions of a user.
func (f *fakeStore) sessionsOf(id int64) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, se := range f.sessions {
		if se.userID == id {
			n++
		}
	}
	return n
}

func (f *fakeStore) user(handle string) *fakeUser {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if strings.EqualFold(u.Handle, handle) {
			return u
		}
	}
	return nil
}

func (f *fakeStore) set(handle string, change func(*fakeUser)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if strings.EqualFold(u.Handle, handle) {
			change(u)
		}
	}
}

func (f *fakeStore) ProfileByID(_ context.Context, id int64) (Profile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[id]
	if u == nil {
		return Profile{}, ErrNotFound
	}
	return Profile{Lang: u.lang, Theme: u.theme, About: u.about}, nil
}

func (f *fakeStore) UpdateProfile(_ context.Context, id int64, p Profile, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[id]
	if u == nil {
		return ErrNotFound
	}
	u.lang, u.theme, u.about = p.Lang, p.Theme, p.About
	return nil
}

func (f *fakeStore) CreateStaff(_ context.Context, handle, hash, role, actor string) (User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if strings.EqualFold(u.Handle, handle) {
			return User{}, ErrHandleTaken
		}
	}
	f.nextID++
	u := &fakeUser{Account: Account{User: User{ID: f.nextID, Handle: handle, Role: role, Active: true, MustChange: true}, PasswordHash: hash}}
	f.users[u.ID] = u
	f.audit = append(f.audit, actor+" user.create "+handle)
	return u.User, nil
}

func (f *fakeStore) SetTemporaryPassword(_ context.Context, id int64, hash, actor string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[id]
	if u == nil {
		return ErrNotFound
	}
	u.PasswordHash, u.MustChange = hash, true
	f.dropUser(id, nil)
	f.audit = append(f.audit, actor+" user.password_reset "+u.Handle)
	return nil
}
