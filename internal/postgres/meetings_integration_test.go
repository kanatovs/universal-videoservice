//go:build integration

package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kanatovs/universal-videoservice/internal/httpapi"
	"github.com/kanatovs/universal-videoservice/internal/meeting"
	"github.com/kanatovs/universal-videoservice/internal/postgres"
	"github.com/kanatovs/universal-videoservice/internal/project"
)

func TestMeetingAPIIntegration(t *testing.T) {
	_, databaseURL, _ := testDatabase(t)
	goose(t, databaseURL, "up")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := postgres.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal("cannot open meeting test database")
	}
	t.Cleanup(pool.Close)
	projects := project.NewService(postgres.NewProjectStore(pool))
	first, err := projects.CreateProject(ctx, "First platform")
	if err != nil {
		t.Fatal("cannot create first meeting fixture project")
	}
	second, err := projects.CreateProject(ctx, "Second platform")
	if err != nil {
		t.Fatal("cannot create second meeting fixture project")
	}
	keyA, err := projects.IssueKey(ctx, first.ID, "First backend")
	if err != nil {
		t.Fatal("cannot issue first meeting fixture key")
	}
	keyB, err := projects.IssueKey(ctx, second.ID, "Second backend")
	if err != nil {
		t.Fatal("cannot issue second meeting fixture key")
	}
	service := meeting.NewService(postgres.NewMeetingStore(pool))
	authenticator := project.NewAuthenticator(postgres.NewProjectStore(pool))
	server := httptest.NewServer(httpapi.NewHandler(pool.Ping, authenticator.Authenticate, service, nil, nil, nil))
	t.Cleanup(server.Close)
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 5 * time.Second}
	t.Cleanup(client.CloseIdleConnections)
	request := func(method, path, payload, token string, status int) map[string]any {
		t.Helper()
		r, err := http.NewRequestWithContext(ctx, method, server.URL+path, strings.NewReader(payload))
		if err != nil {
			t.Fatal("cannot create meeting request")
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		r.Header.Set("X-Project-ID", second.ID)
		response, err := client.Do(r)
		if err != nil {
			t.Fatal("meeting HTTP request failed")
		}
		defer response.Body.Close()
		data, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal("cannot read meeting response")
		}
		var body map[string]any
		if err := json.Unmarshal(data, &body); err != nil || response.StatusCode != status || response.Header.Get("Content-Type") != "application/json" || response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("X-Request-ID") == "" {
			t.Fatalf("unexpected meeting response: status=%d", response.StatusCode)
		}
		if status == http.StatusCreated && response.Header.Get("Location") != "/v1/meetings/"+body["id"].(string) {
			t.Fatal("creation response is missing its resource location")
		}
		if status >= 400 && (len(body) != 3 || body["request_id"] != response.Header.Get("X-Request-ID")) {
			t.Fatal("meeting error violated the public error contract")
		}
		for _, token := range []string{keyA.Token, keyB.Token, databaseURL} {
			if strings.Contains(string(data), token) {
				t.Fatal("meeting response exposed credentials")
			}
		}
		return body
	}
	payload := `{"title":"  Planning '); DROP TABLE app.projects; -- 🙂  "}`
	firstMeeting := request(http.MethodPost, "/v1/meetings?project_id="+second.ID, payload, keyA.Token, 201)
	id, ok := firstMeeting["id"].(string)
	if !ok || !strings.HasPrefix(id, "mtg_") || len(id) != 36 || firstMeeting["title"] != "Planning '); DROP TABLE app.projects; -- 🙂" || firstMeeting["state"] != "created" || firstMeeting["activated_at"] != nil || firstMeeting["ended_at"] != nil || len(firstMeeting) != 6 {
		t.Fatal("created meeting metadata does not match the contract")
	}
	createdAt, ok := firstMeeting["created_at"].(string)
	if parsed, err := time.Parse(time.RFC3339Nano, createdAt); !ok || err != nil || parsed.IsZero() || !strings.HasSuffix(createdAt, "Z") {
		t.Fatal("meeting creation timestamp is not a UTC instant")
	}
	path := "/v1/meetings/" + id
	got := request(http.MethodGet, path+"?project_id="+second.ID, "", keyA.Token, 200)
	if got["id"] != id || got["title"] != firstMeeting["title"] || got["created_at"] != createdAt {
		t.Fatal("meeting retrieval changed stored metadata")
	}
	foreign := request(http.MethodGet, path, "", keyB.Token, 404)
	missing := request(http.MethodGet, "/v1/meetings/mtg_"+strings.Repeat("f", 32), "", keyA.Token, 404)
	if foreign["code"] != missing["code"] || foreign["message"] != missing["message"] {
		t.Fatal("foreign and missing meetings can be distinguished")
	}
	duplicate := request(http.MethodPost, "/v1/meetings", payload, keyA.Token, 201)
	if duplicate["id"] == id {
		t.Fatal("repeated creation reused a meeting identity")
	}
	request(http.MethodPost, "/v1/meetings", payload, "", 401)
	request(http.MethodGet, path, "", "", 401)
	request(http.MethodGet, "/v1/meetings/invalid", "", keyA.Token, 400)
	request(http.MethodPost, "/v1/meetings", `{"title":"Meeting","project_id":"forged"}`, keyA.Token, 400)
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM app.meetings WHERE project_id=$1", first.ID).Scan(&count); err != nil || count != 2 {
		t.Fatal("creation used the wrong project or invalid requests persisted meetings")
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	if _, err := service.Create(canceled, first.ID, "Canceled"); !errors.Is(err, context.Canceled) {
		t.Fatal("meeting storage lost context cancellation")
	}
	_, err = pool.Exec(ctx, "INSERT INTO app.meetings (id,project_id,title) VALUES ($1,$2,$3)",
		"mtg_"+strings.Repeat("a", 32), "prj_"+strings.Repeat("f", 32), "Orphan")
	assertSQLState(t, err, "23503")
	_, err = pool.Exec(ctx, "INSERT INTO app.meetings (id,project_id,title) VALUES ($1,$2,$3)",
		"mtg_"+strings.Repeat("b", 32), first.ID, " ")
	assertSQLState(t, err, "23514")
	_, err = pool.Exec(ctx, "INSERT INTO app.meetings (id,project_id,title,state) VALUES ($1,$2,$3,$4)",
		"mtg_"+strings.Repeat("c", 32), first.ID, "Not activated", "active")
	assertSQLState(t, err, "23514")
	goose(t, databaseURL, "down-to", "2")
	var removed bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('app.meetings') IS NULL").Scan(&removed); err != nil || !removed {
		t.Fatal("meeting migration rollback did not remove its table")
	}
	request(http.MethodGet, path, "", keyA.Token, 503)
	goose(t, databaseURL, "up")
	request(http.MethodGet, path, "", keyA.Token, 404)
}
