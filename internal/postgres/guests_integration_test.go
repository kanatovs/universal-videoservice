//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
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

func TestGuestAdmissionIntegration(t *testing.T) {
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
		t.Fatal("cannot open guest test database")
	}
	t.Cleanup(pool.Close)
	projects := project.NewService(postgres.NewProjectStore(pool))
	meetings := meeting.NewService(postgres.NewMeetingStore(pool))
	store := postgres.NewAccessStore(pool)
	service := access.NewService(store)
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
	projectID, key := newProject("Guest platform")
	_, foreignKey := newProject("Foreign platform")
	newMeeting := func(title string) string {
		t.Helper()
		room, err := meetings.Create(ctx, projectID, title)
		if err != nil {
			t.Fatal("cannot create meeting")
		}
		return room.ID
	}
	room, otherRoom := newMeeting("Guests"), newMeeting("Other meeting")
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		if err := provider.DeleteRoom(cleanupCtx, room); err != nil && !errors.Is(err, media.ErrNotFound) {
			t.Error("cannot remove the test-owned media room")
		}
	})
	server := httptest.NewServer(httpapi.NewHandler(pool.Ping, project.NewAuthenticator(postgres.NewProjectStore(pool)).Authenticate, meetings, service, nil, mediaService))
	t.Cleanup(server.Close)

	// request checks the status, the error code and the common response contract.
	request := func(method, path, token string, payload any, status int, code string) map[string]any {
		t.Helper()
		data, _ := json.Marshal(payload)
		r, err := http.NewRequestWithContext(ctx, method, server.URL+path, bytes.NewReader(data))
		if err != nil {
			t.Fatal("cannot build request")
		}
		r.Header.Set("Content-Type", "application/json")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := server.Client().Do(r)
		if err != nil {
			t.Fatal("guest request failed")
		}
		defer response.Body.Close()
		data, _ = io.ReadAll(response.Body)
		if response.StatusCode != status || response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("X-Request-ID") == "" {
			t.Fatalf("%s %s: status=%d, want %d", method, path, response.StatusCode, status)
		}
		var body map[string]any
		if status != http.StatusNoContent && json.Unmarshal(data, &body) != nil {
			t.Fatal("response is not JSON")
		}
		if code != "" && body["code"] != code {
			t.Fatalf("%s %s: code=%v, want %s", method, path, body["code"], code)
		}
		return body
	}
	const post, get = http.MethodPost, http.MethodGet
	path := "/v1/meetings/" + room
	invite := func() (id, token string) {
		t.Helper()
		issued := request(post, path+"/invitations", key, nil, 201, "")
		return issued["id"].(string), issued["invitation_token"].(string)
	}
	exchange := func(token, name string, status int, code string) map[string]any {
		t.Helper()
		return request(post, "/v1/access/guest/exchange", "", map[string]string{"invitation_token": token, "display_name": name}, status, code)
	}
	join := func(token, name string) (id, session string) {
		t.Helper()
		issued := exchange(token, name, 201, "")
		guest := issued["participant"].(map[string]any)
		if len(issued) != 3 || guest["role"] != "participant" || guest["admission"] != "waiting" || guest["display_name"] != name || guest["meeting_id"] != room {
			t.Fatal("guest did not start as a waiting participant")
		}
		return guest["id"].(string), issued["session_token"].(string)
	}
	mediaAccess := func(session, attempt string, status int, code string) map[string]any {
		t.Helper()
		return request(post, "/v1/session/media-access", session, map[string]string{"connection_attempt_id": attempt}, status, code)
	}
	organizer := func(meetingID string) access.IssuedSession {
		t.Helper()
		ticket, err := service.IssueOrganizer(ctx, access.OrganizerInput{ProjectID: projectID, MeetingID: meetingID, ExternalSubject: "user-1", DisplayName: "Organizer"})
		if err != nil {
			t.Fatal("cannot issue organizer ticket")
		}
		session, err := service.ExchangeOrganizer(ctx, ticket.Token)
		if err != nil {
			t.Fatal("cannot exchange organizer ticket")
		}
		return session
	}
	meetingState := func() (state string, activated *time.Time) {
		t.Helper()
		if err := pool.QueryRow(ctx, "SELECT state,activated_at FROM app.meetings WHERE id=$1", room).Scan(&state, &activated); err != nil {
			t.Fatal("cannot read meeting state")
		}
		return state, activated
	}
	execute := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal("cannot prepare scratch data")
		}
	}

	// Invitations belong to one project and one meeting.
	absent := "/v1/meetings/mtg_" + strings.Repeat("f", 32)
	missing := request(post, absent+"/invitations", key, nil, 404, "not_found")
	foreign := request(post, path+"/invitations", foreignKey, nil, 404, "not_found")
	if missing["message"] != foreign["message"] {
		t.Fatal("foreign and absent meetings were distinguishable")
	}
	invitationID, invitation := invite()
	var digest []byte
	var stored string
	var lifetime bool
	err = pool.QueryRow(ctx, `SELECT secret_hash,row_to_json(i)::text,expires_at=created_at+interval '24 hours'
		FROM app.invitations i WHERE id=$1`, invitationID).Scan(&digest, &stored, &lifetime)
	want := sha256.Sum256([]byte(invitation))
	if err != nil || !lifetime || !bytes.Equal(digest, want[:]) || strings.Contains(stored, strings.SplitN(invitation, ".", 2)[1]) {
		t.Fatal("invitation storage exposed a secret or lost its fixed lifetime")
	}

	// The invitation is shared: equal names still create separate guests.
	first, firstSession := join(invitation, "Guest")
	second, secondSession := join(invitation, "Guest")
	third, thirdSession := join(invitation, "Third")
	if first == second {
		t.Fatal("a display name identified an earlier guest")
	}
	wrong := invitation[:100] + "0"
	if wrong == invitation {
		wrong = invitation[:100] + "1"
	}
	for _, token := range []string{wrong, "bad", firstSession, "inv_" + strings.Repeat("f", 32) + "." + strings.Repeat("a", 64)} {
		exchange(token, "Guest", 401, "unauthorized")
	}
	state := request(get, "/v1/session", firstSession, nil, 200, "")
	if state["participant"].(map[string]any)["admission"] != "waiting" || state["meeting"].(map[string]any)["state"] != "created" {
		t.Fatal("guest cannot poll its own waiting state")
	}
	mediaAccess(firstSession, "guest-attempt-0001", 403, "not_admitted")

	// Revocation and expiry block only new exchanges.
	revoke := path + "/invitations/" + invitationID
	request(http.MethodDelete, revoke, foreignKey, nil, 404, "not_found")
	request(http.MethodDelete, "/v1/meetings/"+otherRoom+"/invitations/"+invitationID, key, nil, 404, "not_found")
	exchange(invitation, "", 400, "invalid_request")
	request(http.MethodDelete, revoke, key, nil, 204, "")
	request(http.MethodDelete, revoke, key, nil, 204, "")
	exchange(invitation, "Late", 401, "unauthorized")
	expiredID, expired := invite()
	execute(`UPDATE app.invitations SET created_at=created_at-interval '25 hours', expires_at=expires_at-interval '25 hours' WHERE id=$1`, expiredID)
	exchange(expired, "Late", 401, "unauthorized")
	request(get, "/v1/session", firstSession, nil, 200, "")

	// Only the organizer of this meeting sees the lobby and decides.
	host := organizer(room)
	stranger := organizer(otherRoom)
	waiting := path + "/waiting-participants"
	admit := func(id string) string { return path + "/participants/" + id + "/admit" }
	reject := func(id string) string { return path + "/participants/" + id + "/reject" }
	list := func() []any {
		t.Helper()
		return request(get, waiting, host.Token, nil, 200, "")["participants"].([]any)
	}
	if guests := list(); len(guests) != 3 || guests[0].(map[string]any)["id"] != first {
		t.Fatal("waiting list is incomplete or not in arrival order")
	}
	for _, target := range []struct{ method, path string }{{get, waiting}, {post, admit(second)}, {post, reject(second)}} {
		request(target.method, target.path, firstSession, nil, 403, "organizer_required")
		request(target.method, target.path, stranger.Token, nil, 404, "not_found")
		request(target.method, target.path, key, nil, 401, "unauthorized")
	}

	// Before the organizer is really in the call, guests keep waiting.
	request(post, admit(first), host.Token, nil, 409, "organizer_absent")
	request(post, reject(first), host.Token, nil, 409, "organizer_absent")
	issued := mediaAccess(host.Token, "host-attempt-00001", 200, "")
	request(post, admit(first), host.Token, nil, 409, "organizer_absent")
	if state, _ := meetingState(); state != "created" {
		t.Fatal("meeting started without the organizer")
	}
	connection := joinSignal(t, ctx, issued["server_url"].(string), issued["token"].(string))
	waitPresence(t, ctx, provider, room, host.State.Participant.ID, true)

	request(post, admit("par_"+strings.Repeat("f", 32)), host.Token, nil, 404, "not_found")
	request(post, reject(host.State.Participant.ID), host.Token, nil, 404, "not_found")
	if guest := request(post, admit(first), host.Token, nil, 200, ""); guest["id"] != first || guest["admission"] != "admitted" {
		t.Fatal("admission returned a wrong participant")
	}
	stateName, activated := meetingState()
	if stateName != "active" || activated == nil {
		t.Fatal("confirmed organizer presence did not start the meeting")
	}
	request(post, admit(first), host.Token, nil, 200, "")
	request(post, reject(first), host.Token, nil, 409, "admission_conflict")
	request(post, reject(second), host.Token, nil, 200, "")
	request(post, admit(second), host.Token, nil, 409, "admission_conflict")
	if _, again := meetingState(); !again.Equal(*activated) {
		t.Fatal("a later decision moved the activation time")
	}
	if guests := list(); len(guests) != 1 || guests[0].(map[string]any)["id"] != third {
		t.Fatal("decided guests stayed in the waiting list")
	}

	// Opposite concurrent decisions must have one winner.
	results := make(chan error, 2)
	for _, decision := range []access.AdmissionDecision{access.DecisionAdmit, access.DecisionReject} {
		go func() {
			_, err := mediaService.DecideAdmission(ctx, host.State, room, third, decision)
			results <- err
		}()
	}
	wins, conflicts := 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			wins++
		case errors.Is(err, access.ErrAdmissionConflict):
			conflicts++
		default:
			t.Fatal("concurrent decision failed unexpectedly")
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("concurrent decisions: wins=%d conflicts=%d", wins, conflicts)
	}
	request(get, "/v1/session", thirdSession, nil, 200, "")

	// Only the admitted guest enters, and may return while the organizer is away.
	mediaAccess(secondSession, "guest-attempt-0002", 403, "not_admitted")
	issued = mediaAccess(firstSession, "guest-attempt-0001", 200, "")
	guestConnection := joinSignal(t, ctx, issued["server_url"].(string), issued["token"].(string))
	waitPresence(t, ctx, provider, room, first, true)
	leaveSignal(t, connection)
	waitPresence(t, ctx, provider, room, host.State.Participant.ID, false)
	leaveSignal(t, guestConnection)
	waitPresence(t, ctx, provider, room, first, false)
	mediaAccess(firstSession, "guest-attempt-0001", 200, "")
	_, invitation = invite()
	late, _ := join(invitation, "Late")
	request(post, admit(late), host.Token, nil, 409, "organizer_absent")

	// The decision transaction rechecks what may change after authentication.
	decide := access.AdmissionRequest{ProjectID: projectID, MeetingID: room, SessionID: host.State.SessionID, OrganizerID: host.State.Participant.ID, ParticipantID: late, Decision: access.DecisionAdmit}
	execute("UPDATE app.participant_sessions SET revoked_at=clock_timestamp() WHERE id=$1", host.State.SessionID)
	if _, err := store.DecideAdmission(ctx, decide); !errors.Is(err, access.ErrUnauthorized) {
		t.Fatal("revoked organizer session admitted a guest")
	}
	decide.SessionID = organizer(room).State.SessionID

	// The lobby is bounded, also under concurrent exchanges; dead sessions free it.
	execute(`INSERT INTO app.participants (id,project_id,meeting_id,display_name,role,admission)
		SELECT 'par_'||lpad(to_hex(n),32,'0'),$1,$2,'Bulk','participant','waiting' FROM generate_series(1,$3::int) n`, projectID, room, access.MaxWaitingGuests-2)
	execute(`INSERT INTO app.participant_sessions (id,project_id,meeting_id,participant_id,secret_hash,created_at,expires_at)
		SELECT 'ses_'||substr(id,5),project_id,meeting_id,id,decode(repeat('00',32),'hex'),now(),now()+interval '24 hours'
		FROM app.participants WHERE meeting_id=$1 AND display_name='Bulk'`, room)
	for range 2 {
		go func() {
			_, err := service.ExchangeInvitation(ctx, invitation, "Racer")
			results <- err
		}()
	}
	wins, conflicts = 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			wins++
		case errors.Is(err, access.ErrLobbyFull):
			conflicts++
		default:
			t.Fatal("concurrent exchange failed unexpectedly")
		}
	}
	if wins != 1 || conflicts != 1 {
		t.Fatalf("lobby limit: wins=%d refused=%d", wins, conflicts)
	}
	exchange(invitation, "Extra", 409, "lobby_full")
	execute("UPDATE app.participant_sessions SET revoked_at=clock_timestamp() WHERE participant_id IN (SELECT id FROM app.participants WHERE display_name='Bulk')")
	join(invitation, "Extra")

	// A closing meeting takes no new invitations, guests or decisions.
	execute("UPDATE app.meetings SET state='ending' WHERE id=$1", room)
	request(post, path+"/invitations", key, nil, 409, "meeting_closed")
	exchange(invitation, "Guest", 401, "unauthorized")
	mediaAccess(firstSession, "guest-attempt-0001", 409, "meeting_closed")
	if _, err := store.DecideAdmission(ctx, decide); !errors.Is(err, access.ErrClosed) {
		t.Fatal("a closing meeting admitted a guest")
	}
	goose(t, databaseURL, "down-to", "5")
	goose(t, databaseURL, "up")
}
