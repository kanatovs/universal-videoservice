//go:build livekit_security

package livekit_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/golang-jwt/jwt/v5"
	"github.com/gorilla/websocket"
	"github.com/kanatovs/universal-videoservice/internal/config"
	"github.com/kanatovs/universal-videoservice/internal/media"
	medialivekit "github.com/kanatovs/universal-videoservice/internal/media/livekit"
	"github.com/livekit/protocol/livekit"
	"github.com/livekit/protocol/logger"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const securityWait = 20 * time.Second

func init() {
	// PCTransport uses the SDK package logger while creating ICE transports.
	lksdk.SetLogger(logger.LogRLogger(logr.Discard()))
}

type securityServer struct {
	cfg        config.LiveKit
	revocation bool
}

type securityFixture struct {
	t *testing.T
	securityServer
	name    string
	api     *lksdk.RoomServiceClient
	adapter *medialivekit.Client
}

func newSecurityFixture(t *testing.T, server securityServer) *securityFixture {
	t.Helper()
	var random [12]byte
	if _, err := rand.Read(random[:]); err != nil {
		t.Fatal(err)
	}
	f := &securityFixture{t: t, securityServer: server, name: "v09_test_" + hex.EncodeToString(random[:])}
	f.api = lksdk.NewRoomServiceClient(server.cfg.URL, server.cfg.APIKey, server.cfg.APISecret)
	var err error
	f.adapter, err = medialivekit.New(server.cfg)
	if err != nil {
		t.Fatal("invalid security experiment configuration")
	}
	f.create()
	t.Cleanup(func() {
		if !strings.HasPrefix(f.name, "v09_test_") {
			t.Error("refusing cleanup outside the experiment namespace")
			return
		}
		ctx, cancel := f.context()
		defer cancel()
		_, err := f.api.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: f.name})
		if err != nil {
			// Deleting an already deleted room is harmless; confirm absence.
			rooms, listErr := f.api.ListRooms(ctx, &livekit.ListRoomsRequest{Names: []string{f.name}})
			if listErr != nil || len(rooms.GetRooms()) != 0 {
				t.Error("experiment room cleanup failed")
			}
		}
	})
	return f
}

func (f *securityFixture) context() (context.Context, context.CancelFunc) {
	return context.WithTimeout(lksdk.WithFailover(context.Background(), false), 5*time.Second)
}

func (f *securityFixture) create() string {
	f.t.Helper()
	ctx, cancel := f.context()
	defer cancel()
	r, err := f.api.CreateRoom(ctx, &livekit.CreateRoomRequest{Name: f.name, EmptyTimeout: 300, DepartureTimeout: 300})
	if err != nil {
		f.t.Fatal("cannot create experiment room")
	}
	return r.Sid
}

func (f *securityFixture) token(identity string, publish, subscribe, data bool) string {
	f.t.Helper()
	token, err := f.adapter.IssueJoinToken(media.JoinGrant{
		Room: f.name, Identity: identity, DisplayName: identity,
		CanPublish: publish, CanSubscribe: subscribe, CanPublishData: data,
	})
	if err != nil {
		f.t.Fatal("cannot issue experiment token")
	}
	return token
}

// Change only the clock claims of a legitimately signed application token. This
// avoids sleeping for five minutes and keeps the production issuer unchanged.
func (f *securityFixture) retime(token string, notBefore, expires time.Time) string {
	f.t.Helper()
	parsed, err := jwt.Parse(token, func(*jwt.Token) (any, error) {
		return []byte(f.cfg.APISecret), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithoutClaimsValidation())
	if err != nil {
		f.t.Fatal("cannot verify experiment token before changing its clock")
	}
	claims := parsed.Claims.(jwt.MapClaims)
	claims["iat"], claims["nbf"], claims["exp"] = notBefore.Unix(), notBefore.Unix(), expires.Unix()
	result, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(f.cfg.APISecret))
	if err != nil {
		f.t.Fatal("cannot sign experiment clock claims")
	}
	return result
}

func (f *securityFixture) join(token string, callback *lksdk.RoomCallback, endpoint string) *lksdk.Room {
	f.t.Helper()
	if endpoint == "" {
		endpoint = f.cfg.URL
	}
	r := lksdk.NewRoom(callback)
	// SDK diagnostics may contain credential-bearing signalling URLs. These
	// experiments report only fixed assertions, never raw SDK errors or tokens.
	r.SetLogger(logger.LogRLogger(logr.Discard()))
	f.t.Cleanup(r.Disconnect)
	ctx, cancel := context.WithTimeout(context.Background(), securityWait)
	defer cancel()
	if err := r.JoinWithContextAndToken(ctx, endpoint, token,
		lksdk.WithConnectTimeout(8*time.Second), lksdk.WithDisableRegionDiscovery()); err != nil {
		f.t.Fatal("real WebRTC participant failed to join")
	}
	if info := r.ServerInfo(); info == nil || info.Version != "1.14.0" {
		f.t.Fatal("experiment requires the pinned LiveKit 1.14.0 server")
	}
	return r
}

// A denied handshake is not confused with a media/ICE timeout: require HTTP 401.
func (f *securityFixture) rejected(token string, extraQuery string) {
	f.t.Helper()
	u, err := url.Parse(f.cfg.URL)
	if err != nil {
		f.t.Fatal("invalid experiment URL")
	}
	u.Scheme = strings.Replace(u.Scheme, "http", "ws", 1)
	u.Path = "/rtc"
	u.RawQuery = "protocol=15&auto_subscribe=1" + extraQuery
	headers := http.Header{"Authorization": []string{"Bearer " + token}}
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second, Proxy: nil}
	conn, response, err := dialer.Dial(u.String(), headers)
	if conn != nil {
		conn.Close()
	}
	if response != nil && response.Body != nil {
		response.Body.Close()
	}
	if err == nil || response == nil || response.StatusCode != http.StatusUnauthorized {
		f.t.Fatal("expected an authentication rejection (HTTP 401), not an ICE/transport error")
	}
}

func (f *securityFixture) roomBound(token string) {
	f.t.Helper()
	u, _ := url.Parse(f.cfg.URL)
	u.Scheme = strings.Replace(u.Scheme, "http", "ws", 1)
	u.Path = "/rtc"
	u.RawQuery = "protocol=15&auto_subscribe=0&room=" + f.name + "_other"
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second, Proxy: nil}
	conn, response, err := dialer.Dial(u.String(), http.Header{"Authorization": []string{"Bearer " + token}})
	if response != nil && response.Body != nil {
		response.Body.Close()
	}
	if err != nil {
		if response != nil && response.StatusCode == http.StatusUnauthorized {
			return
		}
		f.t.Fatal("room-scope experiment failed before authentication")
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	kind, payload, err := conn.ReadMessage()
	if err != nil {
		f.t.Fatal("room-scope experiment received no join response")
	}
	var message livekit.SignalResponse
	if kind == websocket.BinaryMessage {
		err = proto.Unmarshal(payload, &message)
	} else {
		err = protojson.Unmarshal(payload, &message)
	}
	if err != nil || message.GetJoin().GetRoom().GetName() != f.name {
		f.t.Fatal("query override escaped the JWT room grant")
	}
}

func (f *securityFixture) remove(identity string, cutoff int64) {
	f.t.Helper()
	ctx, cancel := f.context()
	defer cancel()
	if _, err := f.api.RemoveParticipant(ctx, &livekit.RoomParticipantIdentity{
		Room: f.name, Identity: identity, RevokeTokenTs: cutoff,
	}); err != nil {
		f.t.Fatal("experiment participant removal failed")
	}
}

func (f *securityFixture) delete() {
	f.t.Helper()
	ctx, cancel := f.context()
	defer cancel()
	if _, err := f.api.DeleteRoom(ctx, &livekit.DeleteRoomRequest{Room: f.name}); err != nil {
		f.t.Fatal("experiment room deletion failed")
	}
}

func securityAwait[T any](t *testing.T, ch <-chan T, message string) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(securityWait):
		t.Fatal(message)
		var zero T
		return zero
	}
}

func securitySend[T any](ch chan<- T, value T) {
	select {
	case ch <- value:
	default:
	}
}

func securityEnvironment(t *testing.T) []securityServer {
	t.Helper()
	key, secret := os.Getenv("TEST_LIVEKIT_API_KEY"), os.Getenv("TEST_LIVEKIT_API_SECRET")
	servers := []securityServer{
		{cfg: config.LiveKit{URL: os.Getenv("TEST_LIVEKIT_URL"), APIKey: key, APISecret: secret}},
		{cfg: config.LiveKit{URL: os.Getenv("TEST_LIVEKIT_REVOCATION_URL"), APIKey: key, APISecret: secret}, revocation: true},
	}
	for _, server := range servers {
		if !server.cfg.Enabled() || server.cfg.Validate() != nil {
			t.Fatal("explicit TEST_LIVEKIT_URL, TEST_LIVEKIT_REVOCATION_URL, TEST_LIVEKIT_API_KEY and TEST_LIVEKIT_API_SECRET are required")
		}
		u, _ := url.Parse(server.cfg.URL)
		if u.Hostname() != "127.0.0.1" && u.Hostname() != "localhost" &&
			u.Hostname() != "livekit-v09-baseline" && u.Hostname() != "livekit-v09-revocation" {
			t.Fatal("security experiments are restricted to loopback or the isolated V09 Compose services")
		}
	}
	if servers[0].cfg.URL == servers[1].cfg.URL {
		t.Fatal("baseline and revocation experiments require separate servers")
	}
	return servers
}

// The SDK keeps refreshed JWTs private. A test-only loopback signalling relay
// copies actual server messages without changing them and captures refreshes in
// memory. WebRTC still connects directly to LiveKit. No reflection or SDK fork.
func securityRefreshRelay(t *testing.T, endpoint string) (string, <-chan string) {
	t.Helper()
	upstream, _ := url.Parse(endpoint)
	refreshes := make(chan string, 16)
	transport := &http.Transport{Proxy: nil}
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	proxy.Transport = transport
	proxy.ErrorLog = log.New(io.Discard, "", 0)
	var mu sync.Mutex
	connections := make(map[*websocket.Conn]bool)
	closing := false
	var workers sync.WaitGroup
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !websocket.IsWebSocketUpgrade(r) {
			proxy.ServeHTTP(w, r)
			return
		}
		target := *upstream
		target.Scheme = strings.Replace(target.Scheme, "http", "ws", 1)
		target.Path, target.RawQuery = r.URL.Path, r.URL.RawQuery
		dialer := websocket.Dialer{Proxy: nil, HandshakeTimeout: 5 * time.Second}
		remote, response, err := dialer.Dial(target.String(), http.Header{"Authorization": r.Header.Values("Authorization")})
		if response != nil && response.Body != nil {
			response.Body.Close()
		}
		if err != nil {
			http.Error(w, "upstream handshake failed", http.StatusBadGateway)
			return
		}
		local, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			remote.Close()
			return
		}
		mu.Lock()
		if closing {
			mu.Unlock()
			remote.Close()
			local.Close()
			return
		}
		connections[remote], connections[local] = true, true
		workers.Add(2)
		mu.Unlock()
		defer func() {
			remote.Close()
			local.Close()
			mu.Lock()
			delete(connections, remote)
			delete(connections, local)
			mu.Unlock()
		}()
		copyMessages := func(dst, src *websocket.Conn, capture bool) {
			defer workers.Done()
			defer dst.Close()
			defer src.Close()
			for {
				kind, payload, err := src.ReadMessage()
				if err != nil {
					return
				}
				if capture {
					var message livekit.SignalResponse
					if kind == websocket.BinaryMessage {
						err = proto.Unmarshal(payload, &message)
					} else {
						err = protojson.Unmarshal(payload, &message)
					}
					if err == nil && message.GetRefreshToken() != "" {
						securitySend(refreshes, message.GetRefreshToken())
					}
				}
				if err := dst.WriteMessage(kind, payload); err != nil {
					return
				}
			}
		}
		go copyMessages(remote, local, false)
		copyMessages(local, remote, true)
	}))
	t.Cleanup(func() {
		server.Close()
		mu.Lock()
		closing = true
		for conn := range connections {
			conn.Close()
		}
		mu.Unlock()
		workers.Wait()
		transport.CloseIdleConnections()
	})
	return server.URL, refreshes
}
