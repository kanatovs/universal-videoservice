//go:build livekit_security

package livekit_test

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/livekit/protocol/auth"
	"github.com/livekit/protocol/livekit"
	lksdk "github.com/livekit/server-sdk-go/v2"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
	"github.com/twitchtv/twirp"
)

func TestLiveKitSecurity(t *testing.T) {
	for _, server := range securityEnvironment(t) {
		name := "baseline"
		if server.revocation {
			name = "revocation"
		}
		t.Run(name, func(t *testing.T) {
			t.Run("grants_and_real_media", func(t *testing.T) { testSecurityGrants(t, server) })
			t.Run("expiry_refresh_and_reconnect", func(t *testing.T) { testSecurityRefresh(t, server) })
			t.Run("duplicate_identity", func(t *testing.T) { testSecurityDuplicate(t, server) })
			t.Run("default_remove", func(t *testing.T) { testSecurityRemove(t, server, false) })
			t.Run("explicit_remove", func(t *testing.T) { testSecurityRemove(t, server, true) })
			t.Run("permission_refresh", func(t *testing.T) { testSecurityPermissions(t, server) })
			t.Run("room_deletion_and_recreation", func(t *testing.T) { testSecurityDelete(t, server) })
			if server.revocation {
				t.Run("revocation_survives_room_recreation", func(t *testing.T) { testSecurityRecreateRevoked(t, server) })
				t.Run("absent_identity_revocation", func(t *testing.T) { testSecurityAbsent(t, server) })
			}
		})
	}
}

func testSecurityGrants(t *testing.T, server securityServer) {
	f := newSecurityFixture(t, server)
	publisher := f.join(f.token("publisher", true, true, true), nil, "")
	deniedPackets := make(chan struct{}, 1)
	deniedMedia := make(chan struct{}, 1)
	denied := f.join(f.token("denied", false, false, false), &lksdk.RoomCallback{
		ParticipantCallback: lksdk.ParticipantCallback{
			OnDataReceived: func([]byte, lksdk.DataReceiveParams) { securitySend(deniedPackets, struct{}{}) },
			OnTrackSubscribed: func(*webrtc.TrackRemote, *lksdk.RemoteTrackPublication, *lksdk.RemoteParticipant) {
				securitySend(deniedMedia, struct{}{})
			},
		},
	}, "")
	permission := denied.LocalParticipant.Permissions()
	if permission == nil || permission.CanPublish || permission.CanSubscribe || permission.CanPublishData || permission.CanUpdateMetadata {
		t.Fatal("server did not apply the explicit denied grants")
	}
	packets := make(chan []byte, 16)
	mediaPackets := make(chan struct{}, 1)
	f.join(f.token("observer", true, true, true), &lksdk.RoomCallback{
		ParticipantCallback: lksdk.ParticipantCallback{
			OnDataReceived: func(data []byte, _ lksdk.DataReceiveParams) {
				securitySend(packets, bytes.Clone(data))
			},
			OnTrackSubscribed: func(track *webrtc.TrackRemote, _ *lksdk.RemoteTrackPublication, _ *lksdk.RemoteParticipant) {
				go func() {
					if _, _, err := track.ReadRTP(); err == nil {
						securitySend(mediaPackets, struct{}{})
					}
				}()
			},
		},
	}, "")
	track, err := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus}, "silence", "v09")
	if err != nil {
		t.Fatal("cannot create synthetic audio track")
	}
	if _, err := publisher.LocalParticipant.PublishTrack(track, &lksdk.TrackPublicationOptions{
		Name: "v09-synthetic-silence", Source: livekit.TrackSource_MICROPHONE,
	}); err != nil {
		t.Fatal("allowed track publication failed")
	}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				// Opus silence; no hardware input or recorded user data.
				_ = track.WriteSample(media.Sample{Data: []byte{0xf8, 0xff, 0xfe}, Duration: 20 * time.Millisecond})
			}
		}
	}()
	t.Cleanup(func() { close(stop); <-stopped })
	securityAwait(t, mediaPackets, "allowed subscriber received no real RTP")
	if err := publisher.LocalParticipant.PublishData([]byte("allowed"), lksdk.WithDataPublishReliable(true)); err != nil {
		t.Fatal("allowed data publication failed")
	}
	if got := securityAwait(t, packets, "allowed data was not delivered"); string(got) != "allowed" {
		t.Fatal("unexpected positive-control data")
	}
	// Bypass UI policy using the actual SDK. No denied publication may appear
	// on the server, and no forbidden data may reach the allowed observer.
	_ = denied.LocalParticipant.PublishData([]byte("forbidden"), lksdk.WithDataPublishReliable(true))
	blockedTrack, _ := webrtc.NewTrackLocalStaticSample(webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeOpus}, "blocked", "v09")
	if _, err := denied.LocalParticipant.PublishTrack(blockedTrack, &lksdk.TrackPublicationOptions{Source: livekit.TrackSource_MICROPHONE}); err == nil {
		t.Fatal("server accepted a forbidden media publication")
	}
	ctx, cancel := f.context()
	defer cancel()
	info, err := f.api.GetParticipant(ctx, &livekit.RoomParticipantIdentity{Room: f.name, Identity: "denied"})
	if err != nil || len(info.GetTracks()) != 0 {
		t.Fatal("forbidden media publication reached server state")
	}
	for _, participant := range denied.GetRemoteParticipants() {
		for _, publication := range participant.TrackPublications() {
			if remote, ok := publication.(*lksdk.RemoteTrackPublication); ok {
				_ = remote.SetSubscribed(true)
			}
		}
	}
	// The positive controls already delivered actual data and RTP. Keep the
	// bounded negative observation explicit; this is not proof for all networks.
	select {
	case <-deniedMedia:
		t.Fatal("subscribe=false participant subscribed to media")
	case <-time.After(time.Second):
	}
	select {
	case data := <-packets:
		if string(data) == "forbidden" {
			t.Fatal("publishData=false participant sent data to another participant")
		}
	default:
	}
	// Data reception is not controlled by CanSubscribe (media subscription).
	select {
	case <-deniedPackets:
		t.Log("CanSubscribe=false still permits receiving data messages")
	default:
		t.Log("no data observed on denied participant within this run")
	}
	// A join JWT is not a RoomService administrator token.
	unprivileged, err := lksdk.NewLiveKitAPI(lksdk.WithURL(f.cfg.URL), lksdk.WithToken(f.token("not-admin", true, true, true)))
	if err != nil {
		t.Fatal("cannot configure join-token API client")
	}
	_, err = unprivileged.Room().ListRooms(ctx, &livekit.ListRoomsRequest{})
	var rpcErr twirp.Error
	if !errors.As(err, &rpcErr) || (rpcErr.Code() != twirp.Unauthenticated && rpcErr.Code() != twirp.PermissionDenied) {
		t.Fatal("join token unexpectedly authorized room administration")
	}
}

func testSecurityRefresh(t *testing.T, server securityServer) {
	f := newSecurityFixture(t, server)
	token := f.token("refresh", true, true, true)
	now := time.Now()
	f.rejected(f.retime(token, now.Add(-10*time.Minute), now.Add(-2*time.Minute)), "")
	f.rejected(f.retime(token, now.Add(2*time.Minute), now.Add(7*time.Minute)), "")
	// Room name is in the verified grant, not a freely selectable query value.
	f.roomBound(f.token("room-scope", true, true, true))
	// Join near the end of the verifier's one-minute expiry tolerance, then
	// cross even that tolerance without a minute-long sleep per experiment.
	expires := now.Add(-50 * time.Second)
	short := f.retime(token, now.Add(-2*time.Minute), expires)
	endpoint, refreshes := securityRefreshRelay(t, f.cfg.URL)
	reconnected := make(chan struct{}, 4)
	r := f.join(short, &lksdk.RoomCallback{OnReconnected: func() { securitySend(reconnected, struct{}{}) }}, endpoint)
	refreshed := securityAwait(t, refreshes, "server did not provide a refreshed JWT")
	verifier, err := auth.ParseAPIToken(refreshed)
	if err != nil {
		t.Fatal("server refresh was not a JWT")
	}
	claims, grants, err := verifier.Verify(f.cfg.APISecret)
	if err != nil || grants.Identity != "refresh" || grants.Video == nil || grants.Video.Room != f.name {
		t.Fatal("server refreshed token lost the room/participant scope")
	}
	if claims.ExpiresAt == nil || claims.ExpiresAt.Time.Before(time.Now().Add(9*time.Minute)) {
		t.Fatal("server refresh did not extend the short-lived token to its own lifetime")
	}
	if claims.NotBefore == nil || claims.ExpiresAt.Time.Sub(claims.NotBefore.Time) != 10*time.Minute {
		t.Fatal("server refresh lifetime differs from the expected ten minutes")
	}
	// Cross the original expiry; it does not disconnect an established session.
	if wait := time.Until(expires.Add(62 * time.Second)); wait > 0 {
		time.Sleep(wait)
	}
	if r.ConnectionState() != lksdk.ConnectionStateConnected {
		t.Fatal("original JWT expiry unexpectedly terminated an established session")
	}
	f.rejected(short, "")
	sid := r.LocalParticipant.SID()
	r.Simulate(lksdk.SimulateSignalReconnect)
	securityAwait(t, reconnected, "signalling did not reconnect")
	if r.LocalParticipant.SID() != sid {
		t.Fatal("signalling resume changed participant identity")
	}
	// The newer SDK's LeaveRequestFullReconnect simulator is not handled by
	// server 1.14.0. Its supported node-failure simulator forces resume to fail
	// and exercises the SDK's full rejoin with its cached refreshed JWT.
	r.Simulate(lksdk.SimulateNodeFailure)
	securityAwait(t, reconnected, "full WebRTC reconnection failed")
	if r.LocalParticipant.Identity() != "refresh" || r.LocalParticipant.SID() == sid || r.ConnectionState() != lksdk.ConnectionStateConnected {
		t.Fatal("full reconnection lost the participant identity or connection")
	}
	r.Disconnect()
	f.join(refreshed, nil, "")
	t.Log("expired/future handshakes rejected; existing session survived expiry; server refresh replay and both reconnect paths succeeded")
}

func testSecurityDuplicate(t *testing.T, server securityServer) {
	f := newSecurityFixture(t, server)
	token := f.token("same-identity", true, true, true)
	disconnected := make(chan lksdk.DisconnectionReason, 1)
	first := f.join(token, &lksdk.RoomCallback{OnDisconnectedWithReason: func(reason lksdk.DisconnectionReason) {
		securitySend(disconnected, reason)
	}}, "")
	second := f.join(token, nil, "")
	if reason := securityAwait(t, disconnected, "first connection was not evicted"); reason != lksdk.DuplicateIdentity {
		t.Fatal("first connection did not report duplicate-identity eviction")
	}
	if first.ConnectionState() != lksdk.ConnectionStateDisconnected || second.ConnectionState() != lksdk.ConnectionStateConnected {
		t.Fatal("second connection did not replace the first")
	}
	t.Log("copied JWT replaced the first active connection; LiveKit did not reject the second device")
}

func testSecurityRemove(t *testing.T, server securityServer, explicit bool) {
	f := newSecurityFixture(t, server)
	// An aged, still-valid token distinguishes the default one-minute leeway.
	original := f.token("removed", true, true, true)
	aged := f.retime(original, time.Now().Add(-2*time.Minute), time.Now().Add(3*time.Minute))
	endpoint, refreshes := securityRefreshRelay(t, f.cfg.URL)
	disconnected := make(chan lksdk.DisconnectionReason, 1)
	f.join(aged, &lksdk.RoomCallback{OnDisconnectedWithReason: func(reason lksdk.DisconnectionReason) {
		securitySend(disconnected, reason)
	}}, endpoint)
	refreshed := securityAwait(t, refreshes, "server did not refresh the participant token")
	cutoff := int64(0)
	if explicit {
		// A future cutoff avoids integer-second equality with nbf. It is inside
		// the server's +/-60s bound and deliberately delays legitimate reissue.
		cutoff = time.Now().Add(30 * time.Second).Unix()
	}
	f.remove("removed", cutoff)
	if reason := securityAwait(t, disconnected, "removed participant stayed connected"); reason != lksdk.ParticipantRemoved {
		t.Fatal("unexpected participant-removal disconnect reason")
	}
	if !server.revocation {
		f.join(aged, nil, "").Disconnect()
		f.join(refreshed, nil, "")
		t.Log("revocation disabled: original and server-refreshed tokens both rejoined after removal")
		return
	}
	f.rejected(aged, "")
	if explicit {
		f.rejected(refreshed, "")
		f.rejected(original, "")
		f.rejected(f.token("removed", true, true, true), "")
		t.Log("explicit cutoff rejected original, aged and server-refreshed tokens")
	} else {
		f.join(refreshed, nil, "")
		t.Log("default cutoff rejected aged token but accepted the recent server refresh")
	}
}

func testSecurityPermissions(t *testing.T, server securityServer) {
	f := newSecurityFixture(t, server)
	aged := f.retime(f.token("permissions", true, true, true), time.Now().Add(-2*time.Minute), time.Now().Add(3*time.Minute))
	endpoint, refreshes := securityRefreshRelay(t, f.cfg.URL)
	r := f.join(aged, nil, endpoint)
	previousRefresh := securityAwait(t, refreshes, "initial permission token refresh missing")
	ctx, cancel := f.context()
	defer cancel()
	if _, err := f.api.UpdateParticipant(ctx, &livekit.UpdateParticipantRequest{
		Room: f.name, Identity: "permissions", Permission: &livekit.ParticipantPermission{},
	}); err != nil {
		t.Fatal("permission update failed")
	}
	restricted := securityAwait(t, refreshes, "permission update did not send a refreshed JWT")
	verifier, err := auth.ParseAPIToken(restricted)
	if err != nil {
		t.Fatal("restricted refresh is not a JWT")
	}
	_, grants, err := verifier.Verify(f.cfg.APISecret)
	if err != nil || grants.Video == nil || grants.Video.GetCanPublish() || grants.Video.GetCanSubscribe() || grants.Video.GetCanPublishData() {
		t.Fatal("refreshed JWT did not preserve the permission downgrade")
	}
	r.Disconnect()
	restrictedRoom := f.join(restricted, nil, "")
	if p := restrictedRoom.LocalParticipant.Permissions(); p == nil || p.CanPublish || p.CanSubscribe || p.CanPublishData {
		t.Fatal("restricted JWT regained permissions on rejoin")
	}
	restrictedRoom.Disconnect()
	if server.revocation {
		f.rejected(aged, "")
	} else {
		f.join(aged, nil, "").Disconnect()
	}
	// A cached refresh issued within the default leeway remains replayable in
	// both modes. It restores the original privileges on a new connection.
	old := f.join(previousRefresh, nil, "")
	if p := old.LocalParticipant.Permissions(); p == nil || !p.CanPublish || !p.CanSubscribe || !p.CanPublishData {
		t.Fatal("recent pre-update JWT did not reproduce the permission rollback")
	}
	t.Log("new refresh preserves denied grants; recent pre-update refresh can restore permissions on rejoin")
}

func testSecurityDelete(t *testing.T, server securityServer) {
	f := newSecurityFixture(t, server)
	token := f.token("survivor", true, true, true)
	endpoint, refreshes := securityRefreshRelay(t, f.cfg.URL)
	disconnected := make(chan lksdk.DisconnectionReason, 1)
	r := f.join(token, &lksdk.RoomCallback{OnDisconnectedWithReason: func(reason lksdk.DisconnectionReason) {
		securitySend(disconnected, reason)
	}}, endpoint)
	refreshed := securityAwait(t, refreshes, "server did not refresh the deletion-test token")
	oldSID := r.SID()
	f.delete()
	securityAwait(t, disconnected, "room deletion did not disconnect participant")
	// SDK's coarse reason enum maps ROOM_DELETED to OtherReason.
	if r.DisconnectReason() != livekit.DisconnectReason_ROOM_DELETED {
		t.Fatalf("unexpected room deletion protocol reason: %s", r.DisconnectReason())
	}
	// No explicit CreateRoom: the old token alone can auto-create the same name.
	recreated := f.join(token, nil, "")
	if recreated.SID() == oldSID {
		t.Fatal("room deletion did not produce a new room instance")
	}
	recreated.Disconnect()
	f.delete()
	if f.create() == oldSID {
		t.Fatal("explicit recreation reused the deleted room instance")
	}
	f.join(refreshed, nil, "")
	t.Log("DeleteRoom disconnected clients but old original/refreshed tokens entered a new room with the same name")
}

func testSecurityRecreateRevoked(t *testing.T, server securityServer) {
	f := newSecurityFixture(t, server)
	token := f.token("revoked", true, true, true)
	f.join(token, nil, "")
	f.remove("revoked", time.Now().Add(30*time.Second).Unix())
	f.rejected(token, "")
	f.delete()
	f.create()
	f.rejected(token, "")
	t.Log("explicit participant cutoff survived deletion and recreation of the room name")
}

func testSecurityAbsent(t *testing.T, server securityServer) {
	f := newSecurityFixture(t, server)
	token := f.token("never-connected", true, true, true)
	f.remove("never-connected", time.Now().Add(30*time.Second).Unix())
	f.rejected(token, "")
	ctx, cancel := f.context()
	defer cancel()
	_, err := f.api.RemoveParticipant(ctx, &livekit.RoomParticipantIdentity{
		Room: f.name, Identity: "invalid-cutoff", RevokeTokenTs: time.Now().Add(2 * time.Minute).Unix(),
	})
	var rpcErr twirp.Error
	if !errors.As(err, &rpcErr) || rpcErr.Code() != twirp.InvalidArgument {
		t.Fatal("server did not reject an out-of-range cutoff")
	}
	t.Log("explicit cutoff revoked an identity before first connection; out-of-range cutoff rejected")
}
