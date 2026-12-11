package service

import (
	"crypto/ed25519"
	"errors"
	"testing"

	"2L1nk/internal/gate"
	infradb "2L1nk/internal/infrastructure/db"
	"2L1nk/internal/session"
)

type fakeUserRepo struct {
	users map[string]*infradb.UserRecord
}

func (f *fakeUserRepo) GetByFingerprint(fp string) (*infradb.UserRecord, error) {
	return f.users[fp], nil
}
func (f *fakeUserRepo) GetAllUsers() ([]infradb.UserRecord, error) { return nil, nil }
func (f *fakeUserRepo) Create(u *infradb.UserRecord) error         { f.users[u.Fingerprint] = u; return nil }
func (f *fakeUserRepo) UpdateUsername(fp, name string) error {
	f.users[fp].Username = name
	return nil
}
func (f *fakeUserRepo) UsernameExists(name string) (bool, error) {
	for _, u := range f.users {
		if u.Username == name {
			return true, nil
		}
	}
	return false, nil
}

// A taken username must not use up a single-use invite, and must not be
// revealed to someone without a valid key.
func TestAuthorizeTakenUsernameKeepsInvite(t *testing.T) {
	g, err := gate.New(1) // single-use invite
	if err != nil {
		t.Fatal(err)
	}
	repo := &fakeUserRepo{users: map[string]*infradb.UserRecord{"other": {Fingerprint: "other", Username: "bob"}}}
	svc := NewGateService(g, session.NewStore(), repo, nil)
	pub, _, _ := ed25519.GenerateKey(nil)
	key := g.Key()

	if _, err := svc.Authorize(GateRequest{GateToken: "wrong", PublicKey: pub, Username: "bob"}); !errors.Is(err, ErrInvalidGateKey) {
		t.Fatalf("wrong key + taken name: got %v, want ErrInvalidGateKey", err)
	}
	if _, err := svc.Authorize(GateRequest{GateToken: key, PublicKey: pub, Username: "bob"}); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("valid key + taken name: got %v, want ErrUsernameTaken", err)
	}
	if g.Key() != key || g.UseCount() != 0 {
		t.Fatal("taken username consumed the invite")
	}
	if _, err := svc.Authorize(GateRequest{GateToken: key, PublicKey: pub, Username: "carol"}); err != nil {
		t.Fatalf("retry with free name: %v", err)
	}
	if g.Key() == key {
		t.Fatal("single-use key should rotate after a successful login")
	}
}
