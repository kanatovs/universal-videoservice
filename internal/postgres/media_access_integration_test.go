//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/livekit/protocol/livekit"
	"google.golang.org/protobuf/proto"

	"github.com/kanatovs/universal-videoservice/internal/access"
	"github.com/kanatovs/universal-videoservice/internal/config"
	"github.com/kanatovs/universal-videoservice/internal/httpapi"
	"github.com/kanatovs/universal-videoservice/internal/media"
	medialivekit "github.com/kanatovs/universal-videoservice/internal/media/livekit"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
	"github.com/kanatovs/universal-videoservice/internal/postgres"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

func TestOrganizerMediaAccessIntegration(t *testing.T) {
	cfg := config.LiveKit{URL: os.Getenv("TEST_LIVEKIT_URL"), APIKey: os.Getenv("TEST_LIVEKIT_API_KEY"), APISecret: os.Getenv("TEST_LIVEKIT_API_SECRET")}
	if !cfg.Enabled() || cfg.Validate() != nil {
		t.Fatal("explicit TEST_LIVEKIT_URL/TEST_LIVEKIT_API_KEY/TEST_LIVEKIT_API_SECRET are required")
	}
	provider, err := medialivekit.New(cfg)
	if err != nil {
		t.Fatal("cannot configure media client")
	}
	_, databaseURL, _ := testDatabase(t)
	goose(t, databaseURL, "up")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal("cannot open media access database")
	}
	t.Cleanup(pool.Close)
	owner, err := project.NewService(postgres.NewProjectStore(pool)).CreateProject(ctx, "Media access platform")
	if err != nil {
		t.Fatal("cannot create project")
	}
	meetings := meeting.NewService(postgres.NewMeetingStore(pool))
	room, err := meetings.Create(ctx, owner.ID, "Media access")
	if err != nil {
		t.Fatal("cannot create meeting")
	}
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if err := provider.DeleteRoom(cleanupCtx, room.ID); err != nil && !errors.Is(err, media.ErrNotFound) {
			t.Error("cannot remove the test-owned media room")
		}
	})
	store := postgres.NewAccessStore(pool)
	sessions := access.NewService(store)
	server := httptest.NewServer(httpapi.NewHandler(pool.Ping, nil, meetings, sessions, nil, access.NewMediaService(store, provider, cfg.BrowserURL())))
	t.Cleanup(server.Close)
	newSession := func() access.IssuedSession {
		t.Helper()
		ticket, err := sessions.IssueOrganizer(ctx, access.OrganizerInput{ProjectID: owner.ID, MeetingID: room.ID, ExternalSubject: "user-1", DisplayName: "Organizer"})
		if err != nil {
			t.Fatal("cannot issue organizer ticket")
		}
		session, err := sessions.ExchangeOrganizer(ctx, ticket.Token)
		if err != nil {
			t.Fatal("cannot exchange organizer ticket")
		}
		return session
	}
	request := func(session, attempt string, status int, code string) map[string]any {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"connection_attempt_id": attempt})
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/session/media-access", strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+session)
		response, err := server.Client().Do(r)
		if err != nil {
			t.Fatal("media access request failed")
		}
		defer response.Body.Close()
		var result map[string]any
		if err := json.NewDecoder(response.Body).Decode(&result); err != nil || response.StatusCode != status || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("media access status=%d, want %d", response.StatusCode, status)
		}
		if code != "" && result["code"] != code {
			t.Fatalf("media access code=%v, want %s", result["code"], code)
		}
		if code == "device_active" && response.Header.Get("Retry-After") == "" {
			t.Fatal("competing device response has no Retry-After")
		}
		return result
	}
	// Move the claim past its connection window without waiting for it.
	ageClaim := func() {
		t.Helper()
		if _, err := pool.Exec(ctx, "UPDATE app.media_claims SET claimed_at=claimed_at-interval '1 minute'"); err != nil {
			t.Fatal("cannot age scratch claim")
		}
	}
	const tabOne, tabTwo, tabThree = "first-tab-attempt-1", "second-tab-attempt-2", "third-tab-attempt-3"

	first := newSession()
	issued := request(first.Token, tabOne, 200, "")
	if len(issued) != 4 || issued["participant_id"] != first.State.Participant.ID || issued["server_url"] != cfg.BrowserURL() {
		t.Fatal("media access response violated its contract")
	}
	if _, err := provider.GetRoom(ctx, room.ID); err != nil {
		t.Fatal("media room does not exist after access was granted")
	}
	request(first.Token, tabOne, 200, "")
	request(first.Token, tabTwo, 409, "device_active")
	request(first.Token, "short", 400, "invalid_request")

	// The issued token must work against the real server.
	connection := joinSignal(t, ctx, issued["server_url"].(string), issued["token"].(string))
	waitPresence(t, ctx, provider, room.ID, first.State.Participant.ID, true)
	ageClaim()
	request(first.Token, tabTwo, 409, "device_active")
	// Another session of the same organizer is still the same participant.
	second := newSession()
	request(second.Token, tabTwo, 409, "device_active")

	leaveSignal(t, connection)
	waitPresence(t, ctx, provider, room.ID, first.State.Participant.ID, false)
	// Concurrent takeovers of one stale claim must have a single winner.
	service := access.NewMediaService(store, provider, cfg.BrowserURL())
	results := make(chan error, 2)
	for _, attempt := range []string{tabTwo, tabThree} {
		go func() {
			_, err := service.Issue(ctx, second.State, attempt)
			results <- err
		}()
	}
	wins, rejected := 0, 0
	for range 2 {
		err := <-results
		var active *access.DeviceActiveError
		switch {
		case err == nil:
			wins++
		case errors.As(err, &active):
			rejected++
		default:
			t.Fatal("concurrent takeover failed unexpectedly")
		}
	}
	if wins != 1 || rejected != 1 {
		t.Fatalf("concurrent takeover: wins=%d rejected=%d", wins, rejected)
	}

	// The claim transaction rechecks a session revoked after authentication.
	if _, err := pool.Exec(ctx, "UPDATE app.participant_sessions SET revoked_at=clock_timestamp() WHERE id=$1", first.State.SessionID); err != nil {
		t.Fatal("cannot revoke scratch session")
	}
	if _, err := service.Issue(ctx, first.State, tabOne); !errors.Is(err, access.ErrUnauthorized) {
		t.Fatal("revoked session claimed media access")
	}
	forged := second.State
	forged.ProjectID = "prj_" + strings.Repeat("f", 32)
	if _, err := service.Issue(ctx, forged, tabOne); !errors.Is(err, access.ErrUnauthorized) {
		t.Fatal("session claimed media outside its project")
	}
	if _, err := pool.Exec(ctx, "UPDATE app.meetings SET state='ending' WHERE id=$1", room.ID); err != nil {
		t.Fatal("cannot close scratch meeting")
	}
	request(second.Token, tabTwo, 409, "meeting_closed")
	goose(t, databaseURL, "down-to", "4")
	goose(t, databaseURL, "up")
}

// joinSignal opens only the signaling connection: that is enough for presence and
// does not depend on UDP reachability between the test process and the container.
func joinSignal(t *testing.T, ctx context.Context, serverURL, token string) *websocket.Conn {
	t.Helper()
	endpoint := strings.TrimSuffix(serverURL, "/") + "/rtc?" + url.Values{"access_token": {token}, "auto_subscribe": {"1"}, "protocol": {"15"}, "sdk": {"go"}}.Encode()
	connection, _, err := websocket.DefaultDialer.DialContext(ctx, endpoint, nil)
	if err != nil {
		t.Fatal("LiveKit rejected the issued media token")
	}
	t.Cleanup(func() { connection.Close() })
	_ = connection.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, data, err := connection.ReadMessage()
	var response livekit.SignalResponse
	if err != nil || proto.Unmarshal(data, &response) != nil || response.GetJoin() == nil {
		t.Fatal("LiveKit did not confirm the join")
	}
	return connection
}

func leaveSignal(t *testing.T, connection *websocket.Conn) {
	t.Helper()
	data, err := proto.Marshal(&livekit.SignalRequest{Message: &livekit.SignalRequest_Leave{Leave: &livekit.LeaveRequest{Reason: livekit.DisconnectReason_CLIENT_INITIATED}}})
	if err != nil || connection.WriteMessage(websocket.BinaryMessage, data) != nil {
		t.Fatal("cannot leave the media room")
	}
}

func waitPresence(t *testing.T, ctx context.Context, provider *medialivekit.Client, room, identity string, want bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if present, err := provider.ParticipantPresent(ctx, room, identity); err == nil && present == want {
			return
		}
	}
	t.Fatalf("participant presence did not become %v", want)
}
