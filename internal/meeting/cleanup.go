package meeting

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/media"
)

// TokenAuthority is how long a cached media token may still recreate a deleted room:
// LiveKit refreshes tokens to ten minutes and tolerates one minute of clock skew.
const TokenAuthority = 11 * time.Minute

const (
	cleanupInterval = time.Second
	// Covers one LiveKit request and two short database operations.
	cleanupTimeout = 10 * time.Second
)

// CleanupRepository keeps the durable media work of ended meetings.
type CleanupRepository interface {
	// ClaimCleanup returns one due meeting, or an empty ID. It schedules the next
	// attempt first, so a failure or a crash needs no further write to be retried.
	ClaimCleanup(context.Context) (meetingID string, err error)
	// ConfirmRoomAbsent ends the meeting and keeps watching its room until it has been
	// absent for TokenAuthority. deleted reports that the room existed until now.
	ConfirmRoomAbsent(ctx context.Context, meetingID string, deleted bool) error
}

type RoomDeleter interface {
	DeleteRoom(ctx context.Context, name string) error
}

// Cleaner disconnects participants of ended meetings and retries until it succeeds.
type Cleaner struct {
	repository CleanupRepository
	rooms      RoomDeleter
	logger     *slog.Logger
	failing    bool
}

func NewCleaner(repository CleanupRepository, rooms RoomDeleter, logger *slog.Logger) *Cleaner {
	return &Cleaner{repository: repository, rooms: rooms, logger: logger}
}

// Run works until the context is canceled. Several processes may run it at once.
func (c *Cleaner) Run(ctx context.Context) {
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for {
		cleaned, err := c.CleanDue(ctx)
		if ctx.Err() != nil {
			return
		}
		c.report(cleaned, err)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// report logs changes only: an outage would otherwise repeat the same line. A pass
// without due work proves nothing about recovery.
func (c *Cleaner) report(cleaned int, err error) {
	switch {
	case err != nil && !c.failing:
		c.failing = true
		c.logger.Warn("Meeting cleanup failed, retrying", "error", err)
	case err == nil && cleaned > 0 && c.failing:
		c.failing = false
		c.logger.Info("Meeting cleanup recovered")
	}
}

// CleanDue handles all due meetings and returns their number. It stops at the first failure, because an
// outage affects every room and each attempt may wait for a timeout.
func (c *Cleaner) CleanDue(ctx context.Context) (cleaned int, err error) {
	for {
		found, err := c.cleanNext(ctx)
		if err != nil || !found {
			return cleaned, err
		}
		cleaned++
	}
}

func (c *Cleaner) cleanNext(ctx context.Context) (found bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, cleanupTimeout)
	defer cancel()
	id, err := c.repository.ClaimCleanup(ctx)
	if err != nil || id == "" {
		return false, err
	}
	err = c.rooms.DeleteRoom(ctx, id)
	absent := errors.Is(err, media.ErrNotFound)
	if err != nil && !absent {
		return true, err
	}
	return true, c.repository.ConfirmRoomAbsent(ctx, id, !absent)
}
