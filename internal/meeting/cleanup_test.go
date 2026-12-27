package meeting

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/kanatovs/universal-videoservice/internal/media"
)

type cleanupStub struct {
	due       []string
	confirmed map[string]bool
	err       error
}

func (s *cleanupStub) ClaimCleanup(context.Context) (string, error) {
	if len(s.due) == 0 {
		return "", nil
	}
	id := s.due[0]
	s.due = s.due[1:]
	return id, nil
}

func (s *cleanupStub) ConfirmRoomAbsent(_ context.Context, id string, deleted bool) error {
	s.confirmed[id] = deleted
	return s.err
}

type roomsStub map[string]error

func (s roomsStub) DeleteRoom(_ context.Context, name string) error { return s[name] }

func TestCleanDueConfirmsOnlyAbsentRooms(t *testing.T) {
	store := &cleanupStub{due: []string{"open", "gone", "failing", "later"}, confirmed: map[string]bool{}}
	rooms := roomsStub{"gone": media.ErrNotFound, "failing": media.ErrUnavailable}
	cleaner := NewCleaner(store, rooms, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if _, err := cleaner.CleanDue(context.Background()); !errors.Is(err, media.ErrUnavailable) {
		t.Fatalf("outage was not reported: %v", err)
	}
	if len(store.confirmed) != 2 || !store.confirmed["open"] || store.confirmed["gone"] || len(store.due) != 1 {
		t.Fatalf("unexpected confirmations %v, left %v", store.confirmed, store.due)
	}
	if _, err := cleaner.CleanDue(context.Background()); err != nil || len(store.due) != 0 {
		t.Fatalf("next pass did not continue: %v", err)
	}
	store.due, store.err = []string{"open"}, ErrStorage
	if _, err := cleaner.CleanDue(context.Background()); !errors.Is(err, ErrStorage) {
		t.Fatalf("storage failure was not reported: %v", err)
	}
}

func TestCleanerLogsOnlyChanges(t *testing.T) {
	var output strings.Builder
	cleaner := NewCleaner(nil, nil, slog.New(slog.NewTextHandler(&output, nil)))
	for _, pass := range []struct {
		cleaned int
		err     error
	}{{0, nil}, {0, media.ErrUnavailable}, {0, nil}, {0, media.ErrUnavailable}, {1, nil}, {1, nil}} {
		cleaner.report(pass.cleaned, pass.err)
	}
	if strings.Count(output.String(), "failed") != 1 || strings.Count(output.String(), "recovered") != 1 {
		t.Fatalf("unexpected log:\n%s", output.String())
	}
}

func TestCleanerStopsWithContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	NewCleaner(&cleanupStub{}, roomsStub{}, slog.New(slog.NewTextHandler(io.Discard, nil))).Run(ctx)
}

func TestEndValidatesIdentifiers(t *testing.T) {
	repository := &repositoryStub{}
	service := NewService(repository)
	project, id := "prj_"+strings.Repeat("1", 32), "mtg_"+strings.Repeat("2", 32)
	if _, err := service.End(context.Background(), project, "mtg_bad"); !errors.Is(err, ErrInvalidID) || repository.id != "" {
		t.Fatalf("invalid meeting reached storage: %v", err)
	}
	if value, err := service.End(context.Background(), project, id); err != nil || value.State != StateEnding || repository.projectID != project {
		t.Fatalf("end failed: %v", err)
	}
}
