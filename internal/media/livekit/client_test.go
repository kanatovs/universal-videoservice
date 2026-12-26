package livekit_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/livekit/protocol/auth"
	"github.com/twitchtv/twirp"

	"github.com/kanatovs/universal-videoservice/internal/config"
	"github.com/kanatovs/universal-videoservice/internal/media"
	medialivekit "github.com/kanatovs/universal-videoservice/internal/media/livekit"
)

func TestJoinTokensHaveOnlyExplicitRoomPermissions(t *testing.T) {
	cfg := config.LiveKit{URL: "http://127.0.0.1:7880", APIKey: "synthetic-key", APISecret: strings.Repeat("a", 64)}
	client, err := medialivekit.New(cfg)
	if err != nil {
		t.Fatal("cannot configure synthetic token client")
	}
	for _, publish := range []bool{false, true} {
		token, err := client.IssueJoinToken(media.JoinGrant{Room: "room_one", Identity: "participant_one", DisplayName: "Organizer 🙂", CanPublish: publish, CanSubscribe: true, CanPublishData: publish})
		if err != nil || token == "" {
			t.Fatal("cannot issue scoped join token")
		}
		verifier, err := auth.ParseAPIToken(token)
		if err != nil {
			t.Fatal("join token is not valid JWT syntax")
		}
		registered, grants, err := verifier.Verify(cfg.APISecret)
		if err != nil || verifier.APIKey() != cfg.APIKey || grants.Identity != "participant_one" || grants.Name != "Organizer 🙂" || grants.Video == nil {
			t.Fatal("join token signature or identity is incorrect")
		}
		v := grants.Video
		if !v.RoomJoin || v.Room != "room_one" || v.RoomAdmin || v.RoomCreate || v.RoomList || v.RoomRecord || v.IngressAdmin || v.Hidden || v.Recorder || v.Agent || v.DestinationRoom != "" {
			t.Fatal("join token has administrative or unrelated room grants")
		}
		if v.CanPublish == nil || *v.CanPublish != publish || v.CanSubscribe == nil || !*v.CanSubscribe || v.CanPublishData == nil || *v.CanPublishData != publish || v.CanUpdateOwnMetadata == nil || *v.CanUpdateOwnMetadata || v.CanSubscribeMetrics == nil || *v.CanSubscribeMetrics || v.CanManageAgentSession == nil || *v.CanManageAgentSession {
			t.Fatal("optional permissions inherited an SDK default")
		}
		if (publish && len(v.CanPublishSources) != 4) || (!publish && len(v.CanPublishSources) != 0) || grants.SIP != nil || grants.Agent != nil {
			t.Fatal("publish source or credential-class privileges are incorrect")
		}
		if registered.ExpiresAt == nil || registered.NotBefore == nil || registered.ExpiresAt.Sub(registered.NotBefore.Time) != medialivekit.JoinTokenLifetime {
			t.Fatal("join token did not use the explicit five-minute lifetime")
		}
	}
	if token, err := client.IssueJoinToken(media.JoinGrant{Room: "*", Identity: "participant", DisplayName: "Name"}); !errors.Is(err, media.ErrInvalidInput) || token != "" {
		t.Fatal("invalid token input was accepted or returned a secret")
	}
}

func TestSDKFailuresAreSanitizedAndHonorCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		twirp.WriteError(w, twirp.NewError(twirp.Unauthenticated, "private upstream credentials"))
	}))
	t.Cleanup(server.Close)
	cfg := config.LiveKit{URL: server.URL, APIKey: "synthetic-key", APISecret: strings.Repeat("a", 64)}
	client, err := medialivekit.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Check(context.Background()); !errors.Is(err, media.ErrAuthentication) || strings.Contains(err.Error(), "private") {
		t.Fatal("SDK authentication failure was not classified safely")
	}
	stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(stalled.Close)
	cfg.URL = stalled.URL
	client, _ = medialivekit.New(cfg)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := client.Check(ctx); !errors.Is(err, media.ErrTimeout) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("SDK call lost the caller deadline")
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if err := client.Check(canceled); !errors.Is(err, context.Canceled) {
		t.Fatal("SDK call lost cancellation")
	}
}
