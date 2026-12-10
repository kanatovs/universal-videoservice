package project

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"strings"
	"time"
)

var ErrUnauthorized = errors.New("invalid or missing API key")

type Credential struct {
	Project   Project
	Digest    [sha256.Size]byte
	RevokedAt *time.Time
}

type CredentialRepository interface {
	FindAPIKey(context.Context, string) (Credential, error)
}

type Authenticator struct {
	repository CredentialRepository
}

func NewAuthenticator(repository CredentialRepository) *Authenticator {
	return &Authenticator{repository: repository}
}

func (a *Authenticator) Authenticate(ctx context.Context, token string) (Project, error) {
	if len(token) != 101 {
		return Project{}, ErrUnauthorized
	}
	keyID, secret, ok := strings.Cut(token, ".")
	if !ok || !validID(keyID, "key_") || len(secret) != 64 {
		return Project{}, ErrUnauthorized
	}
	for _, character := range secret {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return Project{}, ErrUnauthorized
		}
	}
	credential, err := a.repository.FindAPIKey(ctx, keyID)
	found := true
	if errors.Is(err, ErrNotFound) {
		credential, found = Credential{}, false
	} else if err != nil {
		return Project{}, err
	}
	digest := sha256.Sum256([]byte(token))
	matched := subtle.ConstantTimeCompare(digest[:], credential.Digest[:])
	if !found || matched != 1 || credential.RevokedAt != nil {
		return Project{}, ErrUnauthorized
	}
	return credential.Project, nil
}
