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
	"strings"
	"testing"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/access"
	"github.com/kanatovs/universal-videoservice/internal/httpapi"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
	"github.com/kanatovs/universal-videoservice/internal/postgres"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

func TestOrganizerAccessIntegration(t *testing.T) {
	_, databaseURL, _ := testDatabase(t)
	goose(t, databaseURL, "up")
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal("cannot open access test database")
	}
	t.Cleanup(pool.Close)
	projects := project.NewService(postgres.NewProjectStore(pool))
	first, err := projects.CreateProject(ctx, "First access platform")
	if err != nil {
		t.Fatal("cannot create first access project")
	}
	second, err := projects.CreateProject(ctx, "Second access platform")
	if err != nil {
		t.Fatal("cannot create second access project")
	}
	keyA, err := projects.IssueKey(ctx, first.ID, "First backend")
	if err != nil {
		t.Fatal("cannot issue first access key")
	}
	keyB, err := projects.IssueKey(ctx, second.ID, "Second backend")
	if err != nil {
		t.Fatal("cannot issue second access key")
	}
	meetings := meeting.NewService(postgres.NewMeetingStore(pool))
	room, err := meetings.Create(ctx, first.ID, "Organizer access")
	if err != nil {
		t.Fatal("cannot create access meeting")
	}
	store := postgres.NewAccessStore(pool)
	service := access.NewService(store)
	authenticator := project.NewAuthenticator(postgres.NewProjectStore(pool))
	server := httptest.NewServer(httpapi.NewHandler(pool.Ping, authenticator.Authenticate, meetings, service, nil, nil))
	t.Cleanup(server.Close)
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 5 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	request := func(method, path, payload, token string, expected int) map[string]any {
		t.Helper()
		r, err := http.NewRequestWithContext(ctx, method, server.URL+path, strings.NewReader(payload))
		if err != nil {
			t.Fatal("cannot create access request")
		}
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Request-ID", "untrusted-id")
		r.Header.Set("X-Project-ID", second.ID)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := client.Do(r)
		if err != nil {
			t.Fatal("access request failed")
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal("cannot read access response")
		}
		var body map[string]any
		if err := json.Unmarshal(data, &body); err != nil || response.StatusCode != expected || response.Header.Get("Content-Type") != "application/json" || response.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("access response status=%d, want %d", response.StatusCode, expected)
		}
		if id := response.Header.Get("X-Request-ID"); id == "" || id == "untrusted-id" || (expected >= 400 && (len(body) != 3 || body["request_id"] != id)) {
			t.Fatal("access response violated the request ID/error contract")
		}
		if expected >= 400 && ((token != "" && bytes.Contains(data, []byte(token))) || bytes.Contains(data, []byte("secret_hash")) || bytes.Contains(data, []byte(databaseURL))) {
			t.Fatal("access failure exposed sensitive data")
		}
		return body
	}
	issuePath := "/v1/meetings/" + room.ID + "/organizer-access"
	input := access.OrganizerInput{ProjectID: first.ID, MeetingID: room.ID, ExternalSubject: "external-user-1", DisplayName: "Organizer 🙂"}
	payload := `{"external_subject":"external-user-1","display_name":"  Organizer 🙂  "}`
	request(http.MethodPost, issuePath, payload, "", 401)
	foreign := request(http.MethodPost, issuePath, payload, keyB.Token, 404)
	missing := request(http.MethodPost, "/v1/meetings/mtg_"+strings.Repeat("f", 32)+"/organizer-access", payload, keyA.Token, 404)
	if foreign["message"] != missing["message"] || foreign["code"] != missing["code"] {
		t.Fatal("foreign and absent access targets were distinguishable")
	}
	request(http.MethodPost, issuePath, `{"external_subject":"user","display_name":"Name","role":"organizer"}`, keyA.Token, 400)
	ticketA := request(http.MethodPost, issuePath, payload, keyA.Token, 201)["ticket"].(string)
	request(http.MethodPost, issuePath, `{"external_subject":"different-user","display_name":"Other"}`, keyA.Token, 409)
	ticketB := request(http.MethodPost, issuePath, payload, keyA.Token, 201)["ticket"].(string)
	exchange := func(ticket string, expected int) map[string]any {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"ticket": ticket})
		return request(http.MethodPost, "/v1/access/organizer/exchange", string(body), "", expected)
	}
	exchange(ticketA, 401)
	wrong := ticketB[:100] + "0"
	if wrong == ticketB {
		wrong = ticketB[:100] + "1"
	}
	exchange(wrong, 401)
	exchange("malformed", 401)
	exchange("otk_"+strings.Repeat("f", 32)+"."+strings.Repeat("a", 64), 401)
	issued := exchange(ticketB, 201)
	sessionA := issued["session_token"].(string)
	participant := issued["participant"].(map[string]any)
	if len(issued) != 3 || len(participant) != 5 || participant["role"] != "organizer" || participant["admission"] != "admitted" || participant["display_name"] != "Organizer 🙂" || participant["meeting_id"] != room.ID {
		t.Fatal("organizer session metadata was not server-bound")
	}
	state := request(http.MethodGet, "/v1/session?meeting_id=forged&project_id="+second.ID, "", sessionA, 200)
	if len(state) != 4 || state["organizer_presence"] != "unknown" || state["meeting"].(map[string]any)["id"] != room.ID || state["meeting"].(map[string]any)["state"] != "created" {
		t.Fatal("session selectors changed scope or falsely activated media")
	}
	exchange(ticketB, 401)
	for _, token := range []string{keyA.Token, ticketB, "ses_" + strings.Repeat("f", 32) + "." + strings.Repeat("a", 64)} {
		request(http.MethodGet, "/v1/session", "", token, 401)
	}
	exchange(sessionA, 401)
	exchange(keyA.Token, 401)
	request(http.MethodGet, "/v1/project", "", sessionA, 401)
	wrongSession := sessionA[:100] + "0"
	if wrongSession == sessionA {
		wrongSession = sessionA[:100] + "1"
	}
	request(http.MethodGet, "/v1/session", "", wrongSession, 401)
	var digest []byte
	var storedJSON string
	var lifetime bool
	err = pool.QueryRow(ctx, `SELECT secret_hash,row_to_json(t)::text,expires_at=created_at+interval '60 seconds'
		FROM app.organizer_tickets t WHERE id=$1`, strings.SplitN(ticketB, ".", 2)[0]).Scan(&digest, &storedJSON, &lifetime)
	wantDigest := sha256.Sum256([]byte(ticketB))
	if err != nil || !lifetime || !bytes.Equal(digest, wantDigest[:]) || strings.Contains(storedJSON, ticketB) || strings.Contains(storedJSON, strings.SplitN(ticketB, ".", 2)[1]) {
		t.Fatal("ticket storage exposed a secret or lost its fixed lifetime")
	}
	err = pool.QueryRow(ctx, `SELECT secret_hash,row_to_json(s)::text,expires_at=created_at+interval '24 hours'
		FROM app.participant_sessions s WHERE id=$1`, strings.SplitN(sessionA, ".", 2)[0]).Scan(&digest, &storedJSON, &lifetime)
	wantDigest = sha256.Sum256([]byte(sessionA))
	if err != nil || !lifetime || !bytes.Equal(digest, wantDigest[:]) || strings.Contains(storedJSON, sessionA) || strings.Contains(storedJSON, strings.SplitN(sessionA, ".", 2)[1]) {
		t.Fatal("session storage exposed a secret or lost its fixed lifetime")
	}
	// Two consumers of one ticket must create exactly one new session.
	fresh, err := service.IssueOrganizer(ctx, input)
	if err != nil {
		t.Fatal("cannot issue concurrency fixture")
	}
	request(http.MethodGet, "/v1/session", "", sessionA, 200)
	type exchangeResult struct {
		issued access.IssuedSession
		err    error
	}
	results := make(chan exchangeResult, 2)
	start := make(chan struct{})
	for range 2 {
		go func() {
			<-start
			issued, err := service.ExchangeOrganizer(ctx, fresh.Token)
			results <- exchangeResult{issued, err}
		}()
	}
	close(start)
	successes, rejections := 0, 0
	var sessionB string
	for range 2 {
		result := <-results
		if result.err == nil {
			successes++
			sessionB = result.issued.Token
			if result.issued.State.Participant.ID != participant["id"] {
				t.Fatal("repeated access created another organizer")
			}
		} else if errors.Is(result.err, access.ErrUnauthorized) {
			rejections++
		} else {
			t.Fatal("concurrent exchange failed unexpectedly")
		}
	}
	if successes != 1 || rejections != 1 {
		t.Fatal("concurrent exchange was not single-use")
	}
	// Concurrent issuance serializes revocation; only the last ticket remains usable.
	type issueResult struct {
		issued access.IssuedTicket
		err    error
	}
	tickets := make(chan issueResult, 2)
	for range 2 {
		go func() {
			issued, err := service.IssueOrganizer(ctx, input)
			tickets <- issueResult{issued, err}
		}()
	}
	successes, rejections = 0, 0
	var issuedTickets []string
	for range 2 {
		result := <-tickets
		if result.err != nil {
			t.Fatal("concurrent ticket issuance failed")
		}
		// Collect both issuances before consuming either result.
		if result.issued.Token == "" {
			t.Fatal("issued fixture has no credential")
		}
		issuedTickets = append(issuedTickets, result.issued.Token)
	}
	for _, ticket := range issuedTickets {
		_, err := service.ExchangeOrganizer(ctx, ticket)
		if err == nil {
			successes++
		} else if errors.Is(err, access.ErrUnauthorized) {
			rejections++
		} else {
			t.Fatal("concurrently issued ticket could not be checked")
		}
	}
	if successes != 1 || rejections != 1 {
		t.Fatal("issuance did not preserve exactly one usable ticket")
	}
	request(http.MethodGet, "/v1/session", "", sessionA, 200)
	request(http.MethodGet, "/v1/session", "", sessionB, 200)
	// A failed session INSERT must roll back ticket consumption.
	rollbackTicket, err := service.IssueOrganizer(ctx, input)
	if err != nil {
		t.Fatal("cannot issue rollback fixture")
	}
	_, err = store.ExchangeOrganizerTicket(ctx,
		access.Credential{ID: strings.SplitN(rollbackTicket.Token, ".", 2)[0], Digest: sha256.Sum256([]byte(rollbackTicket.Token))},
		access.Credential{ID: strings.SplitN(sessionA, ".", 2)[0], Digest: sha256.Sum256([]byte("synthetic collision"))})
	if !errors.Is(err, access.ErrStorage) {
		t.Fatal("duplicate session fixture did not reject persistence")
	}
	finalSession := exchange(rollbackTicket.Token, 201)["session_token"].(string)
	expired, err := service.IssueOrganizer(ctx, input)
	if err != nil {
		t.Fatal("cannot issue expiry fixture")
	}
	_, err = pool.Exec(ctx, `UPDATE app.organizer_tickets SET created_at=created_at-interval '2 minutes',
		expires_at=expires_at-interval '2 minutes' WHERE id=$1`, strings.SplitN(expired.Token, ".", 2)[0])
	if err != nil {
		t.Fatal("cannot expire scratch ticket")
	}
	exchange(expired.Token, 401)
	_, err = pool.Exec(ctx, `UPDATE app.participant_sessions SET created_at=created_at-interval '25 hours',
		expires_at=expires_at-interval '25 hours' WHERE id=$1`, strings.SplitN(sessionB, ".", 2)[0])
	if err != nil {
		t.Fatal("cannot expire scratch session")
	}
	request(http.MethodGet, "/v1/session", "", sessionB, 401)
	if _, err := pool.Exec(ctx, "UPDATE app.participant_sessions SET revoked_at=clock_timestamp() WHERE id=$1", strings.SplitN(sessionA, ".", 2)[0]); err != nil {
		t.Fatal("cannot revoke scratch session")
	}
	request(http.MethodGet, "/v1/session", "", sessionA, 401)
	_, err = pool.Exec(ctx, `INSERT INTO app.participants (id,project_id,meeting_id,display_name,role,admission)
		VALUES ($1,$2,$3,'Foreign','participant','waiting')`, "par_"+strings.Repeat("f", 32), second.ID, room.ID)
	assertSQLState(t, err, "23503")
	closedTicket, err := service.IssueOrganizer(ctx, input)
	if err != nil {
		t.Fatal("cannot issue closure fixture")
	}
	if _, err := pool.Exec(ctx, "UPDATE app.meetings SET state='ending' WHERE id=$1", room.ID); err != nil {
		t.Fatal("cannot prepare closing scratch meeting")
	}
	request(http.MethodPost, issuePath, payload, keyA.Token, 409)
	exchange(closedTicket.Token, 401)
	state = request(http.MethodGet, "/v1/session", "", finalSession, 200)
	if state["meeting"].(map[string]any)["state"] != "ending" {
		t.Fatal("valid self-state could not observe a closing meeting")
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM app.participants WHERE meeting_id=$1 AND role='organizer'", room.ID).Scan(&count); err != nil || count != 1 {
		t.Fatal("meeting does not have exactly one organizer")
	}
	goose(t, databaseURL, "down-to", "3")
	request(http.MethodGet, "/v1/session", "", finalSession, 503)
	goose(t, databaseURL, "up")
	request(http.MethodGet, "/v1/session", "", finalSession, 401)
	if _, err := meetings.Get(ctx, first.ID, room.ID); err != nil {
		t.Fatal("access migration round trip damaged meeting metadata")
	}
}
