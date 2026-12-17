package httpapi

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sathvik458/deskbridge/backend/internal/live"
	"github.com/sathvik458/deskbridge/backend/internal/store"
	"github.com/sathvik458/deskbridge/backend/internal/vault"
)

const (
	maxNoteBytes      = 25 << 20
	maxRecordingBytes = 2 << 30
	// The browser sends a piece every few seconds; at about 1 Mbit/s that is well
	// under a megabyte, so 8 MB leaves room for a sharper camera.
	maxPieceBytes = 8 << 20
	// A two-hour lecture over a home connection takes a while to go up.
	videoUploadWindow = time.Hour
)

// Recordings the browser can make or a phone can export. Anything else is a note.
var playable = []string{"video/webm", "video/mp4", "audio/webm", "audio/mp4", "audio/mpeg", "video/quicktime"}

// Split by hand: a browser's "video/webm;codecs=vp9,opus" has an unquoted comma
// that mime.ParseMediaType rejects.
func isPlayable(contentType string) bool {
	base, _, _ := strings.Cut(contentType, ";")
	return slices.Contains(playable, strings.ToLower(strings.TrimSpace(base)))
}

var codecsShape = regexp.MustCompile(`^codecs="?[a-z0-9.,]{1,60}"?$`)

// cleanPlayable keeps the type a browser sent only if it is one we serve, with at
// most a codecs list; it is echoed back as Content-Type later.
func cleanPlayable(contentType string) (string, bool) {
	base, params, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(contentType, " ", "")), ";")
	if !slices.Contains(playable, base) {
		return "", false
	}
	if params == "" {
		return base, true
	}
	if !codecsShape.MatchString(params) {
		return base, true
	}
	return base + ";" + params, true
}

// Notes open in the page only if the browser can show them without running
// anything; HTML, SVG and the rest are handed over as a download instead.
var inlineNotes = []string{"application/pdf", "image/png", "image/jpeg", "image/gif", "image/webp", "text/plain"}

func isInlineSafe(base string) bool {
	return slices.Contains(inlineNotes, base)
}

type materialOut struct {
	ID          string `json:"id"`
	MeetingID   string `json:"meeting_id"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	Pieces      int    `json:"pieces"`
	State       string `json:"state"`
	CreatedAt   string `json:"created_at"`
	ClassTitle  string `json:"class_title,omitempty"`
	HeldAt      string `json:"held_at,omitempty"`
}

func dressMaterial(m store.Material) materialOut {
	return materialOut{
		ID: m.ID, MeetingID: m.MeetingID, Kind: m.Kind, Title: m.Title, ContentType: m.ContentType,
		SizeBytes: m.SizeBytes, Pieces: m.Pieces, State: m.State, CreatedAt: m.CreatedAt.Format(time.RFC3339),
	}
}

func (s *Server) handleLibrary(w http.ResponseWriter, r *http.Request) {
	me := userOf(r)

	list, err := s.materials.Library(r.Context(), me.ID, me.Role)
	if err != nil {
		s.log.Error("reading the library", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not read the library")
		return
	}

	out := make([]materialOut, 0, len(list))
	for _, m := range list {
		row := dressMaterial(m.Material)
		row.ClassTitle, row.HeldAt = m.ClassTitle, m.HeldAt.Format(time.RFC3339)
		out = append(out, row)
	}
	s.writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleMeetingMaterials(w http.ResponseWriter, r *http.Request) {
	m, ok := s.reachMeeting(w, r)
	if !ok {
		return
	}

	list, err := s.materials.MaterialsFor(r.Context(), m.ID)
	if err != nil {
		s.log.Error("listing materials", "meeting_id", m.ID, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not list the materials")
		return
	}

	tutor := userOf(r).Role == store.RoleTutor
	out := make([]materialOut, 0, len(list))
	for _, mt := range list {
		if tutor || mt.State == store.StateReady {
			out = append(out, dressMaterial(mt))
		}
	}
	s.writeJSON(w, http.StatusOK, out)
}

// handleUploadMaterial takes one file for a meeting. A video or audio file becomes a
// recording (for the tutor who records on their phone instead), anything else a note.
func (s *Server) handleUploadMaterial(w http.ResponseWriter, r *http.Request) {
	m, ok := s.reachMeeting(w, r)
	if !ok {
		return
	}

	if err := s.stretchFor(w, videoUploadWindow); err != nil {
		s.log.Error("extending the upload deadlines", "error", err)
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRecordingBytes+(1<<20))

	parts, err := r.MultipartReader()
	if err != nil {
		s.writeError(w, http.StatusBadRequest, "expected a multipart/form-data body")
		return
	}

	title := ""
	for {
		part, err := parts.NextPart()
		if errors.Is(err, io.EOF) {
			s.writeError(w, http.StatusBadRequest, "no file part in the request")
			return
		}
		if err != nil {
			s.writeError(w, http.StatusBadRequest, "the upload body ended early")
			return
		}

		if part.FormName() == "title" {
			title, _ = readShortField(part)
			part.Close()
			continue
		}
		if part.FormName() != uploadField {
			part.Close()
			continue
		}

		saved, status, err := s.keepMaterial(r, m, part, title)
		part.Close()
		if err != nil {
			if status == http.StatusInternalServerError {
				s.log.Error("storing a class material", "meeting_id", m.ID, "error", err)
				err = errors.New("could not store the file")
			}
			s.writeError(w, status, err.Error())
			return
		}

		s.tellMaterial(r, saved)
		s.writeJSON(w, http.StatusCreated, dressMaterial(saved))
		return
	}
}

func (s *Server) keepMaterial(r *http.Request, m store.Sitting, part *multipart.Part, title string) (store.Material, int, error) {
	name := tidyName(part.FileName())
	if name == "" {
		return store.Material{}, http.StatusBadRequest, errors.New("the file needs a name")
	}

	kind, limit, contentType := store.MaterialNote, int64(maxNoteBytes), guessType(name)
	if isPlayable(contentType) {
		kind, limit = store.MaterialRecording, maxRecordingBytes
	}

	id := newID()
	receipt, err := s.vault.Keep(id, part, limit)
	if errors.Is(err, vault.ErrTooBig) {
		return store.Material{}, http.StatusRequestEntityTooLarge, fmt.Errorf("that file is over the %d MB limit", limit>>20)
	}
	if err != nil {
		return store.Material{}, http.StatusInternalServerError, err
	}
	if receipt.Size == 0 {
		s.vault.Discard(receipt.Path)
		return store.Material{}, http.StatusBadRequest, errors.New("the file is empty")
	}

	if title = strings.TrimSpace(title); title == "" {
		title = name
	}

	saved, err := s.materials.AddMaterial(r.Context(), store.Material{
		ID: id, MeetingID: m.ID, Kind: kind, Title: title, StoredPath: receipt.Path, ContentType: contentType,
		SizeBytes: receipt.Size, State: store.StateReady, CreatedBy: userOf(r).ID,
	})
	if err != nil {
		s.vault.Discard(receipt.Path)
		return store.Material{}, http.StatusInternalServerError, err
	}
	return saved, 0, nil
}

type recordingIn struct {
	Title       string `json:"title"`
	ContentType string `json:"content_type"`
}

// handleStartRecording opens an empty recording the browser fills piece by piece,
// so a crash mid-class loses seconds, not the lecture.
func (s *Server) handleStartRecording(w http.ResponseWriter, r *http.Request) {
	m, ok := s.reachMeeting(w, r)
	if !ok {
		return
	}

	var in recordingIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	contentType, ok := cleanPlayable(in.ContentType)
	if !ok {
		s.writeError(w, http.StatusBadRequest, "record as webm or mp4")
		return
	}
	if strings.TrimSpace(in.Title) == "" {
		in.Title = m.Title + " — " + m.StartsAt.Format("2 Jan")
	}

	id := newID()
	path, err := s.vault.Begin(id)
	if err == nil {
		var saved store.Material
		saved, err = s.materials.AddMaterial(r.Context(), store.Material{
			ID: id, MeetingID: m.ID, Kind: store.MaterialRecording, Title: strings.TrimSpace(in.Title),
			StoredPath: path, ContentType: contentType, State: store.StateWriting, CreatedBy: userOf(r).ID,
		})
		if err == nil {
			s.writeJSON(w, http.StatusCreated, dressMaterial(saved))
			return
		}
		s.vault.Discard(path)
	}

	s.log.Error("starting a recording", "meeting_id", m.ID, "error", err)
	s.writeError(w, http.StatusInternalServerError, "could not start the recording")
}

// handlePiece adds piece n. Sending a piece that is already in is answered with 200
// and the count, so a browser that lost a reply can simply carry on.
func (s *Server) handlePiece(w http.ResponseWriter, r *http.Request) {
	mt, ok := s.ownRecording(w, r)
	if !ok {
		return
	}

	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil || n < 0 {
		s.writeError(w, http.StatusBadRequest, "pieces are numbered from 0")
		return
	}

	// One recording at a time is the whole of a tutor's day, so one lock is plenty
	// to keep two retries of the same piece from both being appended.
	s.recording.Lock()
	defer s.recording.Unlock()

	if fresh, err := s.materials.Material(r.Context(), mt.ID); err == nil {
		mt = fresh
	}

	switch {
	case mt.State != store.StateWriting:
		s.writeError(w, http.StatusConflict, "this recording is already finished")
		return
	case n < mt.Pieces:
		s.writeJSON(w, http.StatusOK, map[string]int{"pieces": mt.Pieces})
		return
	case n > mt.Pieces:
		s.writeJSON(w, http.StatusConflict, map[string]any{"error": "a piece is missing", "pieces": mt.Pieces})
		return
	}

	if mt.SizeBytes >= maxRecordingBytes {
		s.writeError(w, http.StatusRequestEntityTooLarge, "this recording has reached its 2 GB limit")
		return
	}

	written, err := s.vault.Append(mt.StoredPath, http.MaxBytesReader(w, r.Body, maxPieceBytes+1), maxPieceBytes)
	if errors.Is(err, vault.ErrTooBig) {
		s.writeError(w, http.StatusRequestEntityTooLarge, "send pieces of 8 MB or less")
		return
	}
	if err == nil {
		err = s.materials.AddPiece(r.Context(), mt.ID, n, written)
	}
	if err != nil {
		s.log.Error("adding a recording piece", "material_id", mt.ID, "piece", n, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save that piece")
		return
	}

	s.writeJSON(w, http.StatusOK, map[string]int{"pieces": n + 1})
}

func (s *Server) handleFinishRecording(w http.ResponseWriter, r *http.Request) {
	mt, ok := s.ownRecording(w, r)
	if !ok {
		return
	}

	// Nothing was recorded: drop it rather than leave a 0-second video in the library.
	if mt.SizeBytes == 0 {
		s.dropMaterial(r, mt)
		w.WriteHeader(http.StatusNoContent)
		return
	}

	done, err := s.materials.FinishRecording(r.Context(), mt.ID)
	if err != nil {
		s.log.Error("finishing a recording", "material_id", mt.ID, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not finish the recording")
		return
	}

	s.tellMaterial(r, done)
	s.writeJSON(w, http.StatusOK, dressMaterial(done))
}

// handleView streams a material to people in that class: inline, never cached.
// It can't stop a screen recorder; the player's watermark is what traces a leak.
func (s *Server) handleView(w http.ResponseWriter, r *http.Request) {
	mt, ok := s.reachMaterial(w, r)
	if !ok {
		return
	}
	if mt.State != store.StateReady && userOf(r).Role != store.RoleTutor {
		s.writeError(w, http.StatusNotFound, "no such material")
		return
	}

	handle, err := s.vault.Read(mt.StoredPath)
	if err != nil {
		s.log.Error("opening a material", "material_id", mt.ID, "error", err)
		s.writeError(w, http.StatusInternalServerError, "the file is missing from disk")
		return
	}
	defer handle.Close()

	h := w.Header()
	h.Set("Content-Type", mt.ContentType)
	h.Set("Content-Disposition", "inline")
	h.Set("Cache-Control", "private, no-store")
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	h.Set("X-Content-Type-Options", "nosniff")
	if mt.Kind == store.MaterialNote {
		base, _, _ := strings.Cut(mt.ContentType, ";")
		if isInlineSafe(base) {
			h.Set("Content-Disposition", inlineHeader(mt.Title))
		} else {
			h.Set("Content-Type", "application/octet-stream")
			h.Set("Content-Disposition", attachmentHeader(mt.Title))
		}
	}

	if err := s.stretch(w); err != nil {
		s.log.Error("extending the view deadlines", "material_id", mt.ID, "error", err)
	}

	// ServeContent answers the Range requests a video element makes when you seek.
	http.ServeContent(w, r, "", mt.UpdatedAt, handle)
}

func (s *Server) handleDeleteMaterial(w http.ResponseWriter, r *http.Request) {
	mt, ok := s.reachMaterial(w, r)
	if !ok {
		return
	}

	s.dropMaterial(r, mt)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) dropMaterial(r *http.Request, mt store.Material) {
	if _, err := s.materials.RemoveMaterial(r.Context(), mt.ID); err != nil {
		s.log.Error("removing a material", "material_id", mt.ID, "error", err)
		return
	}
	if err := s.vault.Discard(mt.StoredPath); err != nil {
		s.log.Error("discarding a material's file", "material_id", mt.ID, "error", err)
	}
}

func (s *Server) tellMaterial(r *http.Request, mt store.Material) {
	people, err := s.classes.Audience(r.Context(), mt.MeetingID)
	if err != nil {
		s.log.Error("working out who to tell about a material", "material_id", mt.ID, "error", err)
		return
	}
	s.tell(r, live.MaterialAdded, map[string]any{"material_id": mt.ID, "meeting_id": mt.MeetingID, "name": mt.Title, "kind": mt.Kind}, people)
}

// reachMaterial applies the meeting's rules to a material: whoever may open the
// meeting may open what was shared from it.
func (s *Server) reachMaterial(w http.ResponseWriter, r *http.Request) (store.Material, bool) {
	mt, err := s.materials.Material(r.Context(), r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		s.writeError(w, http.StatusNotFound, "no such material")
		return store.Material{}, false
	}
	if err != nil {
		s.log.Error("finding a material", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not find that material")
		return store.Material{}, false
	}

	if _, ok := s.reachMeetingID(w, r, mt.MeetingID); !ok {
		return store.Material{}, false
	}
	return mt, true
}

func (s *Server) ownRecording(w http.ResponseWriter, r *http.Request) (store.Material, bool) {
	mt, ok := s.reachMaterial(w, r)
	if ok && (mt.Kind != store.MaterialRecording || mt.CreatedBy != userOf(r).ID) {
		s.writeError(w, http.StatusNotFound, "no such recording")
		return store.Material{}, false
	}
	return mt, ok
}

func inlineHeader(name string) string {
	return strings.Replace(attachmentHeader(name), "attachment", "inline", 1)
}
