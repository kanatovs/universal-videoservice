package livekit

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/livekit/protocol/auth"
	lk "github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/twitchtv/twirp"

	"github.com/kanatovs/universal-videoservice/internal/config"
	"github.com/kanatovs/universal-videoservice/internal/media"
)

const JoinTokenLifetime = media.JoinTokenLifetime

type Client struct {
	rooms *lksdk.RoomServiceClient
}

func New(cfg config.LiveKit) (*Client, error) {
	if !cfg.Enabled() || cfg.Validate() != nil {
		return nil, media.ErrInvalidInput
	}
	return &Client{rooms: lksdk.NewRoomServiceClient(cfg.URL, cfg.APIKey, cfg.APISecret)}, nil
}

// Check verifies connectivity AND credentials with an authenticated RoomService call.
func (c *Client) Check(ctx context.Context) error {
	ctx, cancel := operationContext(ctx)
	defer cancel()
	_, err := c.rooms.ListRooms(ctx, &lk.ListRoomsRequest{})
	return operationError(ctx, err)
}

func (c *Client) CreateRoom(ctx context.Context, name string) (media.Room, error) {
	if !validID(name) {
		return media.Room{}, media.ErrInvalidInput
	}
	ctx, cancel := operationContext(ctx)
	defer cancel()
	room, err := c.rooms.CreateRoom(ctx, &lk.CreateRoomRequest{Name: name, EmptyTimeout: 300, DepartureTimeout: 20})
	if err != nil {
		return media.Room{}, operationError(ctx, err)
	}
	return media.Room{ID: room.Sid, Name: room.Name}, nil
}

func (c *Client) GetRoom(ctx context.Context, name string) (media.Room, error) {
	if !validID(name) {
		return media.Room{}, media.ErrInvalidInput
	}
	ctx, cancel := operationContext(ctx)
	defer cancel()
	result, err := c.rooms.ListRooms(ctx, &lk.ListRoomsRequest{Names: []string{name}})
	if err != nil {
		return media.Room{}, operationError(ctx, err)
	}
	for _, room := range result.Rooms {
		if room.Name == name {
			return media.Room{ID: room.Sid, Name: room.Name}, nil
		}
	}
	return media.Room{}, media.ErrNotFound
}

func (c *Client) DeleteRoom(ctx context.Context, name string) error {
	if !validID(name) {
		return media.ErrInvalidInput
	}
	ctx, cancel := operationContext(ctx)
	defer cancel()
	_, err := c.rooms.DeleteRoom(ctx, &lk.DeleteRoomRequest{Room: name})
	return operationError(ctx, err)
}

// ParticipantPresent reports whether an identity is in the room, connecting included.
func (c *Client) ParticipantPresent(ctx context.Context, room, identity string) (bool, error) {
	if !validID(room) || !validID(identity) {
		return false, media.ErrInvalidInput
	}
	ctx, cancel := operationContext(ctx)
	defer cancel()
	participant, err := c.rooms.GetParticipant(ctx, &lk.RoomParticipantIdentity{Room: room, Identity: identity})
	if err := operationError(ctx, err); errors.Is(err, media.ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	return participant.State != lk.ParticipantInfo_DISCONNECTED, nil
}

// IssueJoinToken only signs a grant. access.MediaService authorizes it first.
func (c *Client) IssueJoinToken(grant media.JoinGrant) (string, error) {
	if !validID(grant.Room) || !validID(grant.Identity) || !validName(grant.DisplayName) {
		return "", media.ErrInvalidInput
	}
	deny := false
	video := &auth.VideoGrant{
		RoomJoin: true, Room: grant.Room,
		CanPublish: &grant.CanPublish, CanSubscribe: &grant.CanSubscribe, CanPublishData: &grant.CanPublishData,
		CanUpdateOwnMetadata: &deny, CanSubscribeMetrics: &deny, CanManageAgentSession: &deny,
	}
	// Sources supersede CanPublish in LiveKit, so never set sources on a denied grant.
	if grant.CanPublish {
		video.SetCanPublishSources([]lk.TrackSource{lk.TrackSource_CAMERA, lk.TrackSource_MICROPHONE, lk.TrackSource_SCREEN_SHARE, lk.TrackSource_SCREEN_SHARE_AUDIO})
	}
	token, err := c.rooms.CreateToken().SetIdentity(grant.Identity).SetName(grant.DisplayName).
		SetValidFor(JoinTokenLifetime).SetVideoGrant(video).ToJWT()
	if err != nil {
		return "", media.ErrUnavailable
	}
	return token, nil
}

func operationContext(parent context.Context) (context.Context, context.CancelFunc) {
	// Self-hosted operations have one total budget; SDK cloud failover must not reset it.
	return context.WithTimeout(lksdk.WithFailover(parent, false), 2*time.Second)
}

func operationError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", media.ErrTimeout, context.DeadlineExceeded)
	}
	var rpc twirp.Error
	if errors.As(err, &rpc) {
		switch rpc.Code() {
		case twirp.Unauthenticated, twirp.PermissionDenied:
			return media.ErrAuthentication
		case twirp.NotFound:
			return media.ErrNotFound
		case twirp.DeadlineExceeded:
			return media.ErrTimeout
		}
	}
	// SDK/transport errors may contain URLs or response details; do not wrap them.
	return media.ErrUnavailable
}

func validID(value string) bool {
	if len(value) < 1 || len(value) > 128 {
		return false
	}
	for _, character := range value {
		if !(character >= 'a' && character <= 'z') && !(character >= 'A' && character <= 'Z') &&
			!(character >= '0' && character <= '9') && character != '_' && character != '-' {
			return false
		}
	}
	return true
}

func validName(value string) bool {
	if !utf8.ValidString(value) || strings.TrimSpace(value) != value || utf8.RuneCountInString(value) < 1 || utf8.RuneCountInString(value) > 100 {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}
