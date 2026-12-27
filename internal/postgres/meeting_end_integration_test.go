//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/access"
	"github.com/kanatovs/universal-videoservice/internal/config"
	"github.com/kanatovs/universal-videoservice/internal/httpapi"
	"github.com/kanatovs/universal-videoservice/internal/media"
	medialivekit "github.com/kanatovs/universal-videoservice/internal/media/livekit"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
	"github.com/kanatovs/universal-videoservice/internal/postgres"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

type unavailableRooms struct{}

func (unavailableRooms) DeleteRoom(context.Context, string) error { return media.ErrUnavailable }

func TestMeetingTerminationIntegration(t *testing.T) {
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
		t.Fatal("cannot open termination test database")
	}
	t.Cleanup(pool.Close)
	projects := project.NewService(postgres.NewProjectStore(pool))
	meetingStore := postgres.NewMeetingStore(pool)
	meetings := meeting.NewService(meetingStore)
	store := postgres.NewAccessStore(pool)
	sessions := access.NewService(store)
	mediaService := access.NewMediaService(store, provider, cfg.BrowserURL())
	newProject := func(name string) (id, key string) {
		t.Helper()
		owner, err := projects.CreateProject(ctx, name)
		if err != nil {
			t.Fatal("cannot create project")
		}
		issued, err := projects.IssueKey(ctx, owner.ID, "Backend")
		if err != nil {
			t.Fatal("cannot issue project key")
		}
		return owner.ID, issued.Token
	}
	projectID, key := newProject("Owner")
	_, foreignKey := newProject("Foreign")
	newMeeting := func() string {
		t.Helper()
		value, err := meetings.Create(ctx, projectID, "Termination")
		if err != nil {
			t.Fatal("cannot create meeting")
		}
		return value.ID
	}
	organizer := func(room string) access.IssuedSession {
		t.Helper()
		ticket, err := sessions.IssueOrganizer(ctx, access.OrganizerInput{ProjectID: projectID, MeetingID: room, ExternalSubject: "user-1", DisplayName: "Organizer"})
		if err != nil {
			t.Fatal("cannot issue organizer ticket")
		}
		session, err := sessions.ExchangeOrganizer(ctx, ticket.Token)
		if err != nil {
			t.Fatal("cannot exchange organizer ticket")
		}
		return session
	}
	guest := func(room string) access.IssuedSession {
		t.Helper()
		invitation, err := sessions.CreateInvitation(ctx, projectID, room)
		if err != nil {
			t.Fatal("cannot create invitation")
		}
		session, err := sessions.ExchangeInvitation(ctx, invitation.Token, "Guest")
		if err != nil {
			t.Fatal("cannot exchange invitation")
		}
		return session
	}
	cleaner := func(rooms meeting.RoomDeleter) *meeting.Cleaner {
		return meeting.NewCleaner(meetingStore, rooms, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}
	execute := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal("cannot prepare scratch data")
		}
	}
	makeDue := func() { t.Helper(); execute("UPDATE app.meeting_cleanups SET next_attempt_at=clock_timestamp()") }
	pending := func(room string) (rows int) {
		t.Helper()
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM app.meeting_cleanups WHERE meeting_id=$1", room).Scan(&rows); err != nil {
			t.Fatal("cannot count cleanups")
		}
		return rows
	}
	state := func(room string) meeting.Meeting {
		t.Helper()
		value, err := meetings.Get(ctx, projectID, room)
		if err != nil {
			t.Fatal("cannot read meeting")
		}
		return value
	}
	server := httptest.NewServer(httpapi.NewHandler(pool.Ping, project.NewAuthenticator(postgres.NewProjectStore(pool)).Authenticate, meetings, sessions, nil, mediaService))
	t.Cleanup(server.Close)
	end := func(room, token string, status int, value string) {
		t.Helper()
		r, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL+"/v1/meetings/"+room+"/end", nil)
		if err != nil {
			t.Fatal("cannot build request")
		}
		r.Header.Set("Authorization", "Bearer "+token)
		response, err := server.Client().Do(r)
		if err != nil {
			t.Fatal("end request failed")
		}
		defer response.Body.Close()
		var body struct{ State, Code string }
		if json.NewDecoder(response.Body).Decode(&body) != nil || response.StatusCode != status || body.State+body.Code != value {
			t.Fatalf("end: status=%d body=%+v, want %d %s", response.StatusCode, body, status, value)
		}
	}

	room := newMeeting()
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if err := provider.DeleteRoom(cleanupCtx, room); err != nil && !errors.Is(err, media.ErrNotFound) {
			t.Error("cannot remove the test-owned media room")
		}
	})
	host, waiting := organizer(room), guest(room)
	issued, err := mediaService.Issue(ctx, host.State, "host-attempt-00001")
	if err != nil {
		t.Fatal("cannot issue organizer media access")
	}
	joinSignal(t, ctx, issued.ServerURL, issued.Token)
	waitPresence(t, ctx, provider, room, host.State.Participant.ID, true)

	end(room, foreignKey, 404, "not_found")
	end(room, waiting.Token, 403, "organizer_required")
	end(room, organizer(newMeeting()).Token, 404, "not_found")
	end(room, "bad", 401, "unauthorized")
	if state(room).State != meeting.StateCreated {
		t.Fatal("a refused request changed the meeting")
	}
	end(room, host.Token, 202, "ending")
	end(room, host.Token, 202, "ending")
	end(room, key, 202, "ending")
	if pending(room) != 1 {
		t.Fatal("repeated end requests duplicated the cleanup")
	}

	// New access stops at once, before the media server confirms anything.
	if _, err := mediaService.Issue(ctx, host.State, "host-attempt-00001"); !errors.Is(err, access.ErrClosed) {
		t.Fatal("ending meeting issued media access")
	}
	if _, err := sessions.CreateInvitation(ctx, projectID, room); !errors.Is(err, access.ErrClosed) {
		t.Fatal("ending meeting issued an invitation")
	}
	if current, err := sessions.AuthenticateSession(ctx, waiting.Token); err != nil || current.Meeting.State != meeting.StateEnding {
		t.Fatal("a waiting guest cannot learn that the meeting ended")
	}

	// An outage is not success, and the next attempt is delayed.
	if _, err := cleaner(unavailableRooms{}).CleanDue(ctx); !errors.Is(err, media.ErrUnavailable) {
		t.Fatal("outage was not reported")
	}
	if value := state(room); value.State != meeting.StateEnding || value.EndedAt != nil {
		t.Fatal("outage was recorded as a finished meeting")
	}
	if _, err := cleaner(unavailableRooms{}).CleanDue(ctx); err != nil {
		t.Fatal("failed cleanup was retried without a delay")
	}
	// The retry delay stays bounded after a very long outage.
	execute("UPDATE app.meeting_cleanups SET failures=100000,next_attempt_at=clock_timestamp()")
	_, _ = cleaner(unavailableRooms{}).CleanDue(ctx)
	var bounded bool
	if err := pool.QueryRow(ctx, "SELECT next_attempt_at BETWEEN clock_timestamp()+interval '25 seconds' AND clock_timestamp()+interval '32 seconds' FROM app.meeting_cleanups").Scan(&bounded); err != nil || !bounded {
		t.Fatal("retry delay is not bounded")
	}

	// A new cleaner, as after a restart, continues from the database.
	makeDue()
	if _, err := cleaner(provider).CleanDue(ctx); err != nil {
		t.Fatalf("cleanup failed: %v", err)
	}
	ended := state(room)
	if ended.State != meeting.StateEnded || ended.EndedAt == nil {
		t.Fatal("confirmed cleanup did not end the meeting")
	}
	waitPresence(t, ctx, provider, room, host.State.Participant.ID, false)
	end(room, key, 202, "ended")

	// A cached token recreates the room; the next check removes it again.
	joinSignal(t, ctx, issued.ServerURL, issued.Token)
	waitPresence(t, ctx, provider, room, host.State.Participant.ID, true)
	execute("UPDATE app.meeting_cleanups SET room_absent_since=clock_timestamp()-interval '1 hour'")
	makeDue()
	if _, err := cleaner(provider).CleanDue(ctx); err != nil {
		t.Fatalf("repeated cleanup failed: %v", err)
	}
	waitPresence(t, ctx, provider, room, host.State.Participant.ID, false)
	if pending(room) != 1 || !state(room).EndedAt.Equal(*ended.EndedAt) {
		t.Fatal("a recreated room stopped the checks or moved the end time")
	}
	// An absent room is watched until cached tokens expire, then forgotten.
	makeDue()
	if _, err := cleaner(provider).CleanDue(ctx); err != nil || pending(room) != 1 {
		t.Fatal("cleanup finished while cached tokens may still work")
	}
	execute("UPDATE app.meeting_cleanups SET room_absent_since=clock_timestamp()-interval '12 minutes'")
	makeDue()
	if _, err := cleaner(provider).CleanDue(ctx); err != nil || pending(room) != 0 {
		t.Fatal("finished cleanup was not removed")
	}

	// Ending races with every way to gain access: whoever loses gets nothing.
	for range 10 {
		raced := newMeeting()
		host := organizer(raced)
		applicant := guest(raced)
		invitation, err := sessions.CreateInvitation(ctx, projectID, raced)
		if err != nil {
			t.Fatal("cannot create invitation")
		}
		results := make(chan error, 5)
		for range 2 {
			go func() { _, err := meetings.End(ctx, projectID, raced); results <- err }()
		}
		go func() {
			_, err := store.DecideAdmission(ctx, access.AdmissionRequest{ProjectID: projectID, MeetingID: raced, SessionID: host.State.SessionID,
				OrganizerID: host.State.Participant.ID, ParticipantID: applicant.State.Participant.ID, Decision: access.DecisionAdmit})
			if errors.Is(err, access.ErrClosed) {
				err = nil
			}
			results <- err
		}()
		go func() {
			_, err := store.ClaimMedia(ctx, access.MediaClaimRequest{ProjectID: projectID, MeetingID: raced,
				ParticipantID: host.State.Participant.ID, SessionID: host.State.SessionID, AttemptID: "race-attempt-0001"})
			if errors.Is(err, access.ErrClosed) {
				err = nil
			}
			results <- err
		}()
		go func() {
			_, err := sessions.ExchangeInvitation(ctx, invitation.Token, "Racer")
			if errors.Is(err, access.ErrUnauthorized) {
				err = nil
			}
			results <- err
		}()
		for range 5 {
			if err := <-results; err != nil {
				t.Fatalf("concurrent end failed unexpectedly: %v", err)
			}
		}
		if state(raced).State != meeting.StateEnding || pending(raced) != 1 {
			t.Fatal("a concurrent request reopened the meeting")
		}
	}
	// Two processes share the work without conflicts.
	workers := make(chan error, 2)
	for range 2 {
		go func() { _, err := cleaner(provider).CleanDue(ctx); workers <- err }()
	}
	for range 2 {
		if err := <-workers; err != nil {
			t.Fatalf("parallel cleanup failed: %v", err)
		}
	}
	var unfinished int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM app.meetings WHERE state='ending'").Scan(&unfinished); err != nil || unfinished != 0 {
		t.Fatalf("meetings left ending: %d", unfinished)
	}
	goose(t, databaseURL, "down-to", "6")
	goose(t, databaseURL, "up")
}
