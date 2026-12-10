package project

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidName = errors.New("name must contain 1 to 100 characters without control characters")
	ErrInvalidID   = errors.New("invalid project or API key identifier")
	ErrNotFound    = errors.New("project or API key not found")
	ErrStorage     = errors.New("project storage operation failed")
)

type Project struct {
	ID        string
	Name      string
	CreatedAt time.Time
}

type APIKey struct {
	ID        string
	ProjectID string
	Name      string
	CreatedAt time.Time
	RevokedAt *time.Time
}

type IssuedKey struct {
	Key   APIKey
	Token string
}

type Repository interface {
	CreateProject(context.Context, Project) (Project, error)
	CreateAPIKey(context.Context, APIKey, [sha256.Size]byte) (APIKey, error)
	RevokeAPIKey(context.Context, string, string) (APIKey, error)
}

type Service struct {
	repository Repository
}

func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) CreateProject(ctx context.Context, name string) (Project, error) {
	name, err := normalizeName(name)
	if err != nil {
		return Project{}, err
	}
	id, err := newID("prj_")
	if err != nil {
		return Project{}, err
	}
	return s.repository.CreateProject(ctx, Project{ID: id, Name: name})
}

func (s *Service) IssueKey(ctx context.Context, projectID, name string) (IssuedKey, error) {
	if !validID(projectID, "prj_") {
		return IssuedKey{}, ErrInvalidID
	}
	name, err := normalizeName(name)
	if err != nil {
		return IssuedKey{}, err
	}
	id, err := newID("key_")
	if err != nil {
		return IssuedKey{}, err
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return IssuedKey{}, errors.New("cannot generate API key")
	}
	token := id + "." + hex.EncodeToString(secret[:])
	digest := sha256.Sum256([]byte(token))
	key, err := s.repository.CreateAPIKey(ctx, APIKey{ID: id, ProjectID: projectID, Name: name}, digest)
	if err != nil {
		return IssuedKey{}, err
	}
	return IssuedKey{Key: key, Token: token}, nil
}

func (s *Service) RevokeKey(ctx context.Context, projectID, keyID string) (APIKey, error) {
	if !validID(projectID, "prj_") || !validID(keyID, "key_") {
		return APIKey{}, ErrInvalidID
	}
	return s.repository.RevokeAPIKey(ctx, projectID, keyID)
}

func normalizeName(value string) (string, error) {
	name := strings.TrimSpace(value)
	if !utf8.ValidString(name) || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 100 {
		return "", ErrInvalidName
	}
	for _, character := range name {
		if unicode.IsControl(character) {
			return "", ErrInvalidName
		}
	}
	return name, nil
}

func newID(prefix string) (string, error) {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "", errors.New("cannot generate identifier")
	}
	return prefix + hex.EncodeToString(data[:]), nil
}

func validID(value, prefix string) bool {
	if !strings.HasPrefix(value, prefix) || len(value) != len(prefix)+32 {
		return false
	}
	for _, character := range value[len(prefix):] {
		if !(character >= '0' && character <= '9') && !(character >= 'a' && character <= 'f') {
			return false
		}
	}
	return true
}
