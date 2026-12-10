package project

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"
)

type credentialRepository struct {
	credential Credential
	err        error
	calls      int
	keyID      string
}

func (r *credentialRepository) FindAPIKey(ctx context.Context, keyID string) (Credential, error) {
	r.calls++
	r.keyID = keyID
	return r.credential, r.err
}

func TestAuthenticateSelectsStoredProject(t *testing.T) {
	token := "key_" + strings.Repeat("1", 32) + "." + strings.Repeat("a", 64)
	identity := Project{ID: "prj_" + strings.Repeat("2", 32), Name: "Demo"}
	repository := &credentialRepository{credential: Credential{Project: identity, Digest: sha256.Sum256([]byte(token))}}
	result, err := NewAuthenticator(repository).Authenticate(context.Background(), token)
	if err != nil || result != identity || repository.keyID != strings.SplitN(token, ".", 2)[0] {
		t.Fatal("authentication did not resolve the stored project by public key ID")
	}
}

func TestAuthenticateRejectsMalformedTokensBeforeStorage(t *testing.T) {
	valid := "key_" + strings.Repeat("1", 32) + "." + strings.Repeat("a", 64)
	for _, token := range []string{"", "bad", valid + " ", "bad_" + valid[4:], valid[:37] + strings.Repeat("A", 64), valid[:100] + "!"} {
		repository := &credentialRepository{}
		_, err := NewAuthenticator(repository).Authenticate(context.Background(), token)
		if !errors.Is(err, ErrUnauthorized) || repository.calls != 0 {
			t.Fatal("malformed credential was accepted or reached storage")
		}
	}
}

func TestAuthenticateUsesUniformCredentialFailure(t *testing.T) {
	token := "key_" + strings.Repeat("1", 32) + "." + strings.Repeat("a", 64)
	now := time.Now()
	for _, repository := range []*credentialRepository{
		{err: ErrNotFound},
		{credential: Credential{Digest: sha256.Sum256([]byte(token + "different"))}},
		{credential: Credential{Digest: sha256.Sum256([]byte(token)), RevokedAt: &now}},
	} {
		identity, err := NewAuthenticator(repository).Authenticate(context.Background(), token)
		if !errors.Is(err, ErrUnauthorized) || identity != (Project{}) {
			t.Fatal("failed authentication exposed an identity or nonuniform credential error")
		}
	}
}

func TestAuthenticatePreservesOperationalFailures(t *testing.T) {
	token := "key_" + strings.Repeat("1", 32) + "." + strings.Repeat("a", 64)
	for _, failure := range []error{ErrStorage, context.Canceled, context.DeadlineExceeded} {
		repository := &credentialRepository{err: failure}
		identity, err := NewAuthenticator(repository).Authenticate(context.Background(), token)
		if !errors.Is(err, failure) || identity != (Project{}) {
			t.Fatal("operational failure was hidden as a credential rejection")
		}
	}
}
