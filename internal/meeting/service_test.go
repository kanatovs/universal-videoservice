package meeting

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type repositoryStub struct {
	created   []Meeting
	projectID string
	id        string
	err       error
}

func (r *repositoryStub) CreateMeeting(ctx context.Context, value Meeting) (Meeting, error) {
	r.created = append(r.created, value)
	return value, r.err
}

func (r *repositoryStub) GetMeeting(ctx context.Context, projectID, id string) (Meeting, error) {
	r.projectID, r.id = projectID, id
	return Meeting{ID: id, ProjectID: projectID}, r.err
}

func (r *repositoryStub) EndMeeting(ctx context.Context, projectID, id string) (Meeting, error) {
	r.projectID, r.id = projectID, id
	return Meeting{ID: id, ProjectID: projectID, State: StateEnding}, r.err
}

func TestCreateNormalizesTitleAndGeneratesIndependentMeetings(t *testing.T) {
	repository := &repositoryStub{}
	service := NewService(repository)
	projectID := "prj_" + strings.Repeat("1", 32)
	first, err := service.Create(context.Background(), projectID, "  Planning 🙂  ")
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Create(context.Background(), projectID, first.Title)
	if err != nil || first.ID == second.ID || !validID(first.ID, "mtg_") || first.ProjectID != projectID || first.Title != "Planning 🙂" || first.State != StateCreated || first.ActivatedAt != nil || first.EndedAt != nil {
		t.Fatal("meeting creation violated the title, scope, identity or initial-state contract")
	}
	if _, err := service.Create(context.Background(), projectID, strings.Repeat("界", 200)); err != nil {
		t.Fatal("title limit must count Unicode characters, not bytes")
	}
}

func TestInvalidInputDoesNotReachStorage(t *testing.T) {
	repository := &repositoryStub{}
	service := NewService(repository)
	projectID := "prj_" + strings.Repeat("1", 32)
	for _, title := range []string{"", "  ", strings.Repeat("界", 201), "a\nb", "a\x00b", string([]byte{0xff})} {
		if _, err := service.Create(context.Background(), projectID, title); !errors.Is(err, ErrInvalidTitle) {
			t.Fatal("invalid title was accepted")
		}
	}
	if _, err := service.Create(context.Background(), "forged-project", "Title"); !errors.Is(err, ErrInvalidID) {
		t.Fatal("invalid project identifier was accepted")
	}
	if _, err := service.Get(context.Background(), projectID, "invalid"); !errors.Is(err, ErrInvalidID) {
		t.Fatal("invalid meeting identifier was accepted")
	}
	if len(repository.created) != 0 || repository.projectID != "" {
		t.Fatal("invalid input reached storage")
	}
}

func TestGetScopesStorageAndPreservesFailures(t *testing.T) {
	projectID := "prj_" + strings.Repeat("1", 32)
	id := "mtg_" + strings.Repeat("2", 32)
	for _, failure := range []error{nil, ErrNotFound, ErrStorage, context.Canceled, context.DeadlineExceeded} {
		repository := &repositoryStub{err: failure}
		_, err := NewService(repository).Get(context.Background(), projectID, id)
		if !errors.Is(err, failure) || repository.projectID != projectID || repository.id != id {
			t.Fatal("meeting lookup lost project scope or failure identity")
		}
	}
}
