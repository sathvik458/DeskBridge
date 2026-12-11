package httpapi

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/sathvik458/deskbridge/backend/internal/store"
)

type fakeMaterialStore struct {
	mu   sync.Mutex
	rows map[string]store.Material
}

func newFakeMaterialStore() *fakeMaterialStore {
	return &fakeMaterialStore{rows: map[string]store.Material{}}
}

func (f *fakeMaterialStore) AddMaterial(_ context.Context, m store.Material) (store.Material, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m.CreatedAt, m.UpdatedAt = fixedNow, fixedNow
	f.rows[m.ID] = m
	return m, nil
}

func (f *fakeMaterialStore) Material(_ context.Context, id string) (store.Material, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if m, ok := f.rows[id]; ok {
		return m, nil
	}
	return store.Material{}, store.ErrNotFound
}

func (f *fakeMaterialStore) Library(context.Context, string, string) ([]store.Shelved, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []store.Shelved{}
	for _, m := range f.rows {
		if m.State == store.StateReady {
			out = append(out, store.Shelved{Material: m, ClassTitle: "Evening", HeldAt: fixedNow})
		}
	}
	return out, nil
}

func (f *fakeMaterialStore) MaterialsFor(_ context.Context, meetingID string) ([]store.Material, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []store.Material{}
	for _, m := range f.rows {
		if m.MeetingID == meetingID {
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *fakeMaterialStore) AddPiece(_ context.Context, id string, n int, size int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.rows[id]
	if m.State != store.StateWriting || m.Pieces != n {
		return store.ErrOutOfStep
	}
	m.Pieces++
	m.SizeBytes += size
	f.rows[id] = m
	return nil
}

func (f *fakeMaterialStore) FinishRecording(_ context.Context, id string) (store.Material, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.rows[id]
	m.State = store.StateReady
	f.rows[id] = m
	return m, nil
}

func (f *fakeMaterialStore) RemoveMaterial(_ context.Context, id string) (store.Material, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, ok := f.rows[id]
	if !ok {
		return store.Material{}, store.ErrNotFound
	}
	delete(f.rows, id)
	return m, nil
}

func startRecording(t *testing.T, s *Server, meetingID string) materialOut {
	t.Helper()

	rec := fire(t, s, asTutor(http.MethodPost, "/api/meetings/"+meetingID+"/recordings", `{"content_type":"video/webm;codecs=vp9,opus"}`))
	if rec.Code != http.StatusCreated {
		t.Fatalf("starting: status %d, body %s", rec.Code, rec.Body)
	}
	return readJSON[materialOut](t, rec)
}

func sendPiece(t *testing.T, s *Server, id string, n int, body string) *httptest.ResponseRecorder {
	t.Helper()
	return fire(t, s, asTutor(http.MethodPut, "/api/materials/"+id+"/pieces/"+strconv.Itoa(n), body))
}

func TestARecordingIsBuiltFromPiecesInOrder(t *testing.T) {
	s, classes, _ := newClassServer(t)
	meeting := liveClass(t, s, classes)
	started := startRecording(t, s, meeting)

	if started.State != store.StateWriting || !strings.Contains(started.Title, "Evening") {
		t.Errorf("started = %+v", started)
	}

	for n, piece := range []string{"aaa", "bbb"} {
		if rec := sendPiece(t, s, started.ID, n, piece); rec.Code != http.StatusOK {
			t.Fatalf("piece %d: status %d, body %s", n, rec.Code, rec.Body)
		}
	}

	// A retry of a piece that already landed is acknowledged, not appended again.
	if rec := sendPiece(t, s, started.ID, 1, "bbb"); rec.Code != http.StatusOK {
		t.Errorf("retried piece: status %d", rec.Code)
	}
	// A gap is refused with the count, so the browser knows where to resume.
	rec := sendPiece(t, s, started.ID, 5, "zzz")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"pieces":2`) {
		t.Errorf("gap: status %d, body %s", rec.Code, rec.Body)
	}

	if rec := fire(t, s, asTutor(http.MethodPost, "/api/materials/"+started.ID+"/finish", "")); rec.Code != http.StatusOK {
		t.Fatalf("finish: status %d, body %s", rec.Code, rec.Body)
	}

	watch := fire(t, s, asStudent(http.MethodGet, "/api/materials/"+started.ID+"/view", ""))
	if watch.Code != http.StatusOK || watch.Body.String() != "aaabbb" {
		t.Fatalf("view: status %d, body %q", watch.Code, watch.Body)
	}

	h := watch.Header()
	if h.Get("Content-Disposition") != "inline" || !strings.Contains(h.Get("Cache-Control"), "no-store") {
		t.Errorf("headers = %v, want inline and not cached", h)
	}

	if rec := sendPiece(t, s, started.ID, 2, "late"); rec.Code != http.StatusConflict {
		t.Errorf("piece after finishing: status %d, want 409", rec.Code)
	}
}

func TestSeekingAsksForARange(t *testing.T) {
	s, classes, _ := newClassServer(t)
	meeting := liveClass(t, s, classes)
	started := startRecording(t, s, meeting)
	sendPiece(t, s, started.ID, 0, "0123456789")
	fire(t, s, asTutor(http.MethodPost, "/api/materials/"+started.ID+"/finish", ""))

	req := asStudent(http.MethodGet, "/api/materials/"+started.ID+"/view", "")
	req.Header.Set("Range", "bytes=4-6")
	rec := fire(t, s, req)

	if rec.Code != http.StatusPartialContent || rec.Body.String() != "456" {
		t.Errorf("range: status %d, body %q", rec.Code, rec.Body)
	}
}

func TestAnEmptyRecordingIsDropped(t *testing.T) {
	s, classes, _ := newClassServer(t)
	meeting := liveClass(t, s, classes)
	started := startRecording(t, s, meeting)

	if rec := fire(t, s, asTutor(http.MethodPost, "/api/materials/"+started.ID+"/finish", "")); rec.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", rec.Code)
	}
	if _, err := s.materials.Material(context.Background(), started.ID); err == nil {
		t.Error("the empty recording is still there")
	}
}

func TestStudentsCannotSeeAnUnfinishedRecording(t *testing.T) {
	s, classes, _ := newClassServer(t)
	meeting := liveClass(t, s, classes)
	started := startRecording(t, s, meeting)
	sendPiece(t, s, started.ID, 0, "abc")

	if rec := fire(t, s, asStudent(http.MethodGet, "/api/materials/"+started.ID+"/view", "")); rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", rec.Code)
	}

	rec := fire(t, s, asStudent(http.MethodGet, "/api/meetings/"+meeting+"/materials", ""))
	if got := readJSON[[]materialOut](t, rec); len(got) != 0 {
		t.Errorf("student sees %+v while it is still recording", got)
	}
}

func upload(t *testing.T, s *Server, meetingID, name, body string) *httptest.ResponseRecorder {
	t.Helper()

	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	form.WriteField("title", "Chapter 4 notes")
	part, _ := form.CreateFormFile("file", name)
	io.WriteString(part, body)
	form.Close()

	req := signedInAs(httptest.NewRequest(http.MethodPost, "/api/meetings/"+meetingID+"/materials", &buf), helperToken)
	req.Header.Set("Content-Type", form.FormDataContentType())
	return fire(t, s, req)
}

func TestAnUploadIsANoteOrARecordingByItsType(t *testing.T) {
	s, classes, _ := newClassServer(t)
	meeting := liveClass(t, s, classes)

	note := upload(t, s, meeting, "chapter4.pdf", "%PDF-1.7 pretend")
	if note.Code != http.StatusCreated {
		t.Fatalf("note: status %d, body %s", note.Code, note.Body)
	}
	if got := readJSON[materialOut](t, note); got.Kind != store.MaterialNote || got.Title != "Chapter 4 notes" {
		t.Errorf("note = %+v", got)
	}

	video := upload(t, s, meeting, "lecture.mp4", "pretend video")
	if got := readJSON[materialOut](t, video); got.Kind != store.MaterialRecording || got.State != store.StateReady {
		t.Errorf("video = %+v", got)
	}

	lib := readJSON[[]materialOut](t, fire(t, s, asStudent(http.MethodGet, "/api/library", "")))
	if len(lib) != 2 {
		t.Errorf("library = %+v, want both", lib)
	}
}

func TestOnlyTheTutorAddsOrRemovesMaterials(t *testing.T) {
	s, classes, _ := newClassServer(t)
	meeting := liveClass(t, s, classes)
	started := startRecording(t, s, meeting)

	if rec := fire(t, s, asStudent(http.MethodPost, "/api/meetings/"+meeting+"/recordings", `{"content_type":"video/webm"}`)); rec.Code != http.StatusForbidden {
		t.Errorf("student recording: status %d, want 403", rec.Code)
	}
	if rec := fire(t, s, asStudent(http.MethodDelete, "/api/materials/"+started.ID, "")); rec.Code != http.StatusForbidden {
		t.Errorf("student delete: status %d, want 403", rec.Code)
	}
	if rec := fire(t, s, asTutor(http.MethodPost, "/api/meetings/"+meeting+"/recordings", `{"content_type":"application/zip"}`)); rec.Code != http.StatusBadRequest {
		t.Errorf("zip recording: status %d, want 400", rec.Code)
	}
}
