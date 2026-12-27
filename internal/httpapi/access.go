package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kanatovs/universal-videoservice/internal/access"
)

type accessHandlers struct {
	service *access.Service
}

func (h accessHandlers) issueOrganizer(w http.ResponseWriter, r *http.Request) {
	input, ok := readAccessJSON(w, r, "external_subject", "display_name")
	if !ok {
		return
	}
	identity, ok := ProjectFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
		return
	}
	if h.service == nil {
		writeAccessError(w, access.ErrStorage)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	issued, err := h.service.IssueOrganizer(ctx, access.OrganizerInput{
		ProjectID: identity.ID, MeetingID: r.PathValue("meeting_id"),
		ExternalSubject: input["external_subject"], DisplayName: input["display_name"],
	})
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeAccessJSON(w, http.StatusCreated, struct {
		Ticket    string    `json:"ticket"`
		ExpiresAt time.Time `json:"expires_at"`
	}{issued.Token, issued.ExpiresAt.UTC()})
}

func (h accessHandlers) exchangeOrganizer(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Request-ID", rand.Text())
	input, ok := readAccessJSON(w, r, "ticket")
	if !ok {
		return
	}
	if h.service == nil {
		writeAccessError(w, access.ErrStorage)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	issued, err := h.service.ExchangeOrganizer(ctx, input["ticket"])
	if err != nil {
		writeAccessError(w, err)
		return
	}
	writeIssuedSession(w, issued)
}

func writeIssuedSession(w http.ResponseWriter, issued access.IssuedSession) {
	writeAccessJSON(w, http.StatusCreated, struct {
		SessionToken string              `json:"session_token"`
		ExpiresAt    time.Time           `json:"expires_at"`
		Participant  participantResponse `json:"participant"`
	}{issued.Token, issued.State.ExpiresAt.UTC(), publicParticipant(issued.State.Participant)})
}

type sessionContextKey struct{}

func SessionFromContext(ctx context.Context) (access.SessionState, bool) {
	value, ok := ctx.Value(sessionContextKey{}).(access.SessionState)
	return value, ok
}

func RequireSession(service *access.Service, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", rand.Text())
		w.Header().Set("Referrer-Policy", "no-referrer")
		values := r.Header.Values("Authorization")
		if len(values) != 1 || len(values[0]) > 128 {
			writeSessionError(w, access.ErrUnauthorized)
			return
		}
		parts := strings.Fields(values[0])
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			writeSessionError(w, access.ErrUnauthorized)
			return
		}
		if service == nil {
			writeSessionError(w, access.ErrStorage)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		state, err := service.AuthenticateSession(ctx, parts[1])
		cancel()
		if err != nil {
			writeSessionError(w, err)
			return
		}
		ctx = context.WithValue(r.Context(), sessionContextKey{}, state)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func currentSession(w http.ResponseWriter, r *http.Request) {
	state, ok := SessionFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
		return
	}
	writeAccessJSON(w, http.StatusOK, struct {
		Participant       participantResponse `json:"participant"`
		Meeting           meetingResponse     `json:"meeting"`
		OrganizerPresence string              `json:"organizer_presence"`
		SessionExpiresAt  time.Time           `json:"session_expires_at"`
	}{publicParticipant(state.Participant), publicMeeting(state.Meeting), "unknown", state.ExpiresAt.UTC()})
}

func readAccessJSON(w http.ResponseWriter, r *http.Request, fields ...string) (map[string]string, bool) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json.")
		return nil, false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	defer r.Body.Close()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "request_too_large", "Request body exceeds 8192 bytes.")
		} else {
			writeAccessError(w, access.ErrInvalidInput)
		}
		return nil, false
	}
	input, err := decodeAccessJSON(data, fields)
	if err != nil {
		writeAccessError(w, err)
		return nil, false
	}
	return input, true
}

func decodeAccessJSON(data []byte, fields []string) (map[string]string, error) {
	if !utf8.Valid(data) {
		return nil, access.ErrInvalidInput
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return nil, access.ErrInvalidInput
	}
	allowed := make(map[string]bool, len(fields))
	for _, name := range fields {
		allowed[name] = true
	}
	input := make(map[string]string, len(fields))
	for decoder.More() {
		field, err := decoder.Token()
		if err != nil {
			return nil, access.ErrInvalidInput
		}
		name, ok := field.(string)
		if !ok || !allowed[name] {
			return nil, access.ErrInvalidInput
		}
		var value *string
		if err := decoder.Decode(&value); err != nil || value == nil {
			return nil, access.ErrInvalidInput
		}
		input[name], allowed[name] = *value, false
	}
	if token, err = decoder.Token(); err != nil || token != json.Delim('}') || len(input) != len(fields) {
		return nil, access.ErrInvalidInput
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, access.ErrInvalidInput
	}
	return input, nil
}

func writeSessionError(w http.ResponseWriter, err error) {
	if errors.Is(err, access.ErrUnauthorized) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="participant-session"`)
	}
	writeAccessError(w, err)
}

func writeAccessError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, access.ErrInvalidInput):
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "Invalid access request.")
	case errors.Is(err, access.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "not_found", "Meeting not found.")
	case errors.Is(err, access.ErrInvitationNotFound):
		writeAPIError(w, http.StatusNotFound, "not_found", "Invitation not found.")
	case errors.Is(err, access.ErrParticipantNotFound):
		writeAPIError(w, http.StatusNotFound, "not_found", "Participant not found.")
	case errors.Is(err, access.ErrOrganizerRequired):
		writeAPIError(w, http.StatusForbidden, "organizer_required", "Only the meeting organizer may do this.")
	case errors.Is(err, access.ErrOrganizerAbsent):
		writeAPIError(w, http.StatusConflict, "organizer_absent", "Join the meeting before deciding on guests.")
	case errors.Is(err, access.ErrAdmissionConflict):
		writeAPIError(w, http.StatusConflict, "admission_conflict", "A different decision was already made for this participant.")
	case errors.Is(err, access.ErrLobbyFull):
		writeAPIError(w, http.StatusConflict, "lobby_full", "Too many guests are waiting for this meeting.")
	case errors.Is(err, access.ErrClosed):
		writeAPIError(w, http.StatusConflict, "meeting_closed", "Meeting is closed to new access.")
	case errors.Is(err, access.ErrOrganizerConflict):
		writeAPIError(w, http.StatusConflict, "organizer_conflict", "Meeting already has a different organizer.")
	case errors.Is(err, access.ErrUnauthorized):
		if w.Header().Get("WWW-Authenticate") == "" {
			w.Header().Set("WWW-Authenticate", `Bearer realm="organizer-exchange"`)
		}
		writeAPIError(w, http.StatusUnauthorized, "unauthorized", "Invalid or expired access credential.")
	default:
		writeAPIError(w, http.StatusServiceUnavailable, "service_unavailable", "Access operation temporarily unavailable.")
	}
}

func writeAccessJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

type participantResponse struct {
	ID          string `json:"id"`
	MeetingID   string `json:"meeting_id"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	Admission   string `json:"admission"`
}

func publicParticipant(value access.Participant) participantResponse {
	return participantResponse{value.ID, value.MeetingID, value.DisplayName, value.Role, value.Admission}
}
