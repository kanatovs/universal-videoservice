package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/kanatovs/universal-videoservice/internal/meeting"
)

const maxMeetingBodyBytes = 8 << 10

type meetingHandlers struct {
	service *meeting.Service
}

func (h meetingHandlers) create(w http.ResponseWriter, r *http.Request) {
	identity, ok := ProjectFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeAPIError(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "Content-Type must be application/json.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxMeetingBodyBytes)
	defer r.Body.Close()
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeAPIError(w, http.StatusRequestEntityTooLarge, "request_too_large", "Request body exceeds 8192 bytes.")
		} else {
			writeAPIError(w, http.StatusBadRequest, "invalid_request", "Request body could not be read.")
		}
		return
	}
	title, err := decodeMeetingTitle(data)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "Expected one JSON object with a string title field only.")
		return
	}
	if h.service == nil {
		writeMeetingError(w, meeting.ErrStorage)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	value, err := h.service.Create(ctx, identity.ID, title)
	if err != nil {
		writeMeetingError(w, err)
		return
	}
	w.Header().Set("Location", "/v1/meetings/"+value.ID)
	writeMeeting(w, http.StatusCreated, value)
}

func (h meetingHandlers) get(w http.ResponseWriter, r *http.Request) {
	identity, ok := ProjectFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "Request could not be completed.")
		return
	}
	if h.service == nil {
		writeMeetingError(w, meeting.ErrStorage)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	value, err := h.service.Get(ctx, identity.ID, r.PathValue("meeting_id"))
	if err != nil {
		writeMeetingError(w, err)
		return
	}
	writeMeeting(w, http.StatusOK, value)
}

// decodeMeetingTitle accepts exactly one case-sensitive field, with no duplicates.
func decodeMeetingTitle(data []byte) (string, error) {
	invalid := errors.New("invalid meeting JSON")
	if !utf8.Valid(data) {
		return "", invalid
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') || !decoder.More() {
		return "", invalid
	}
	field, err := decoder.Token()
	if err != nil || field != "title" {
		return "", invalid
	}
	var title *string
	if err := decoder.Decode(&title); err != nil || title == nil || decoder.More() {
		return "", invalid
	}
	if token, err = decoder.Token(); err != nil || token != json.Delim('}') {
		return "", invalid
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return "", invalid
	}
	return *title, nil
}

func writeMeetingError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, meeting.ErrInvalidTitle):
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "Title must contain 1 to 200 characters without control characters.")
	case errors.Is(err, meeting.ErrInvalidID):
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "Invalid meeting identifier.")
	case errors.Is(err, meeting.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "not_found", "Meeting not found.")
	default:
		writeAPIError(w, http.StatusServiceUnavailable, "service_unavailable", "Meeting operation temporarily unavailable.")
	}
}

func writeMeeting(w http.ResponseWriter, status int, value meeting.Meeting) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(publicMeeting(value))
}

type meetingResponse struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	State       meeting.State `json:"state"`
	CreatedAt   time.Time     `json:"created_at"`
	ActivatedAt *time.Time    `json:"activated_at"`
	EndedAt     *time.Time    `json:"ended_at"`
}

func publicMeeting(value meeting.Meeting) meetingResponse {
	return meetingResponse{value.ID, value.Title, value.State, value.CreatedAt.UTC(), utcTime(value.ActivatedAt), utcTime(value.EndedAt)}
}

func utcTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	result := value.UTC()
	return &result
}
