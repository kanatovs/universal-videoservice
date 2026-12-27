package meeting

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInvalidTitle = errors.New("title must contain 1 to 200 characters without control characters")
	ErrInvalidID    = errors.New("invalid project or meeting identifier")
	ErrNotFound     = errors.New("meeting not found")
	ErrStorage      = errors.New("meeting storage operation failed")
)

type State string

const (
	StateCreated State = "created"
	StateActive  State = "active"
	StateEnding  State = "ending"
	StateEnded   State = "ended"
)

type Meeting struct {
	ID          string
	ProjectID   string
	Title       string
	State       State
	CreatedAt   time.Time
	ActivatedAt *time.Time
	EndedAt     *time.Time
}

type Repository interface {
	CreateMeeting(context.Context, Meeting) (Meeting, error)
	GetMeeting(context.Context, string, string) (Meeting, error)
	EndMeeting(ctx context.Context, projectID, id string) (Meeting, error)
}

type Service struct {
	repository Repository
}

func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

func (s *Service) Create(ctx context.Context, projectID, title string) (Meeting, error) {
	if !validID(projectID, "prj_") {
		return Meeting{}, ErrInvalidID
	}
	title = strings.TrimSpace(title)
	if !utf8.ValidString(title) || utf8.RuneCountInString(title) < 1 || utf8.RuneCountInString(title) > 200 {
		return Meeting{}, ErrInvalidTitle
	}
	for _, character := range title {
		if unicode.IsControl(character) {
			return Meeting{}, ErrInvalidTitle
		}
	}
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		return Meeting{}, errors.New("cannot generate meeting identifier")
	}
	return s.repository.CreateMeeting(ctx, Meeting{
		ID: "mtg_" + hex.EncodeToString(data[:]), ProjectID: projectID,
		Title: title, State: StateCreated,
	})
}

func (s *Service) Get(ctx context.Context, projectID, id string) (Meeting, error) {
	if !validID(projectID, "prj_") || !validID(id, "mtg_") {
		return Meeting{}, ErrInvalidID
	}
	return s.repository.GetMeeting(ctx, projectID, id)
}

// End closes a meeting permanently. The caller authorizes the project or organizer.
// The result stays StateEnding until the Cleaner confirms that the media room is gone.
func (s *Service) End(ctx context.Context, projectID, id string) (Meeting, error) {
	if !validID(projectID, "prj_") || !validID(id, "mtg_") {
		return Meeting{}, ErrInvalidID
	}
	return s.repository.EndMeeting(ctx, projectID, id)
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
