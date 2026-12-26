package media

import (
	"errors"
	"time"
)

// JoinTokenLifetime bounds when an issued join token can first be used.
const JoinTokenLifetime = 5 * time.Minute

var (
	ErrInvalidInput   = errors.New("invalid media input")
	ErrAuthentication = errors.New("media authentication failed")
	ErrUnavailable    = errors.New("media service unavailable")
	ErrTimeout        = errors.New("media operation timed out")
	ErrNotFound       = errors.New("media room not found")
)

type Room struct {
	ID   string
	Name string
}

// JoinGrant is internal server policy, never decoded from a browser request.
type JoinGrant struct {
	Room           string
	Identity       string
	DisplayName    string
	CanPublish     bool
	CanSubscribe   bool
	CanPublishData bool
}
