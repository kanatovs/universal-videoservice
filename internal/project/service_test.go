package project

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
)

type memoryRepository struct {
	calls   int
	project Project
	key     APIKey
	digest  [sha256.Size]byte
	err     error
}

func (r *memoryRepository) CreateProject(ctx context.Context, value Project) (Project, error) {
	r.calls++
	r.project = value
	return value, r.err
}

func (r *memoryRepository) CreateAPIKey(ctx context.Context, value APIKey, digest [sha256.Size]byte) (APIKey, error) {
	r.calls++
	r.key, r.digest = value, digest
	return value, r.err
}

func (r *memoryRepository) RevokeAPIKey(ctx context.Context, projectID, keyID string) (APIKey, error) {
	r.calls++
	r.key = APIKey{ID: keyID, ProjectID: projectID}
	return r.key, r.err
}

func TestCreateProjectNormalizesNameAndGeneratesID(t *testing.T) {
	repository := &memoryRepository{}
	value, err := NewService(repository).CreateProject(context.Background(), "  Demo platform  ")
	if err != nil {
		t.Fatal(err)
	}
	if value.Name != "Demo platform" || !validID(value.ID, "prj_") || repository.calls != 1 {
		t.Fatal("project name or generated identity is invalid")
	}
}

func TestIssueKeyBindsDigestToFullToken(t *testing.T) {
	repository := &memoryRepository{}
	service := NewService(repository)
	projectID := "prj_" + strings.Repeat("1", 32)
	first, err := service.IssueKey(context.Background(), projectID, "  Backend  ")
	if err != nil {
		t.Fatal(err)
	}
	id, secret, ok := strings.Cut(first.Token, ".")
	decoded, err := hex.DecodeString(secret)
	if !ok || err != nil || len(decoded) != 32 || id != first.Key.ID || !validID(id, "key_") {
		t.Fatal("invalid generated key format or secret size")
	}
	if first.Key.ProjectID != projectID || first.Key.Name != "Backend" || repository.digest != sha256.Sum256([]byte(first.Token)) {
		t.Fatal("key metadata or bound digest is incorrect")
	}
	second, err := service.IssueKey(context.Background(), projectID, "Backend")
	if err != nil {
		t.Fatal(err)
	}
	if second.Token == first.Token || second.Key.ID == first.Key.ID {
		t.Fatal("separate issuance reused a key")
	}
}

func TestIssueFailureReturnsNoToken(t *testing.T) {
	repository := &memoryRepository{err: ErrStorage}
	issued, err := NewService(repository).IssueKey(context.Background(), "prj_"+strings.Repeat("1", 32), "Backend")
	if !errors.Is(err, ErrStorage) || issued.Token != "" || issued.Key.ID != "" {
		t.Fatal("failed persistence exposed an issued token")
	}
}

func TestInvalidNamesDoNotReachStorage(t *testing.T) {
	for _, name := range []string{"", "  ", strings.Repeat("a", 101), "line\nbreak", string([]byte{0xff})} {
		repository := &memoryRepository{}
		service := NewService(repository)
		if _, err := service.CreateProject(context.Background(), name); !errors.Is(err, ErrInvalidName) {
			t.Error("invalid project name accepted")
		}
		if _, err := service.IssueKey(context.Background(), "prj_"+strings.Repeat("1", 32), name); !errors.Is(err, ErrInvalidName) {
			t.Error("invalid key name accepted")
		}
		if repository.calls != 0 {
			t.Fatal("invalid input reached storage")
		}
	}
}

func TestRevokeValidatesScopeAndForwardsNotFound(t *testing.T) {
	repository := &memoryRepository{err: ErrNotFound}
	service := NewService(repository)
	projectID, keyID := "prj_"+strings.Repeat("1", 32), "key_"+strings.Repeat("2", 32)
	if _, err := service.RevokeKey(context.Background(), "wrong", keyID); !errors.Is(err, ErrInvalidID) || repository.calls != 0 {
		t.Fatal("invalid project ID reached storage")
	}
	if _, err := service.IssueKey(context.Background(), "wrong", "Backend"); !errors.Is(err, ErrInvalidID) || repository.calls != 0 {
		t.Fatal("invalid issuance scope reached storage")
	}
	if _, err := service.RevokeKey(context.Background(), projectID, keyID); !errors.Is(err, ErrNotFound) {
		t.Fatal("not-found result was lost")
	}
	if repository.key.ProjectID != projectID || repository.key.ID != keyID {
		t.Fatal("revocation changed the requested scope")
	}
}
