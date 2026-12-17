package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"github.com/sathvik458/deskbridge/backend/internal/module"
)

// Words a workspace can rename. A music school says "teacher" and "pupil", a
// coaching centre "coach" and "athlete"; the screens follow.
var renamable = map[string]string{
	"name":    "Deskbridge",
	"teacher": "Tutor",
	"student": "Student",
}

// switches caches which modules are on. Every gated request asks, and the answer
// only changes when the tutor flips a switch, which also clears the cache.
type switches struct {
	mu sync.RWMutex
	on map[string]bool
}

func (s *Server) moduleOn(ctx context.Context, key string) bool {
	s.switches.mu.RLock()
	on := s.switches.on
	s.switches.mu.RUnlock()

	if on == nil {
		saved, err := s.workspace.ModuleSwitches(ctx)
		if err != nil {
			s.log.Error("reading module switches", "error", err)
			return true
		}
		on = module.Resolve(saved)
		s.switches.mu.Lock()
		s.switches.on = on
		s.switches.mu.Unlock()
	}
	return on[key]
}

// within puts a route inside a module: switched off, it answers as if it was
// never there.
func (s *Server) within(key string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.moduleOn(r.Context(), key) {
			s.writeError(w, http.StatusNotFound, "that part of the app is switched off")
			return
		}
		next(w, r)
	}
}

type moduleOut struct {
	Key   string   `json:"key"`
	Name  string   `json:"name"`
	About string   `json:"about"`
	On    bool     `json:"on"`
	Needs []string `json:"needs"`
}

type workspaceOut struct {
	Words   map[string]string `json:"words"`
	Modules []moduleOut       `json:"modules"`
}

func (s *Server) handleWorkspace(w http.ResponseWriter, r *http.Request) {
	saved, err := s.workspace.Settings(r.Context())
	if err != nil {
		s.log.Error("reading settings", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not read the workspace")
		return
	}

	out := workspaceOut{Words: map[string]string{}, Modules: []moduleOut{}}
	for k, fallback := range renamable {
		out.Words[k] = fallback
		if v := saved[k]; v != "" {
			out.Words[k] = v
		}
	}

	for _, m := range module.Catalog() {
		needs := m.Needs
		if needs == nil {
			needs = []string{}
		}
		out.Modules = append(out.Modules, moduleOut{Key: m.Key, Name: m.Name, About: m.About, On: s.moduleOn(r.Context(), m.Key), Needs: needs})
	}

	s.writeJSON(w, http.StatusOK, out)
}

type switchIn struct {
	On bool `json:"on"`
}

func (s *Server) handleSwitchModule(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if _, ok := module.Find(key); !ok {
		s.writeError(w, http.StatusNotFound, "no such module")
		return
	}

	var in switchIn
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.workspace.SetModule(r.Context(), key, in.On); err != nil {
		s.log.Error("switching a module", "module", key, "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not switch that")
		return
	}

	s.switches.mu.Lock()
	s.switches.on = nil
	s.switches.mu.Unlock()

	s.feed.Announce("workspace.changed", map[string]any{"module": key, "on": in.On})
	s.handleWorkspace(w, r)
}

func (s *Server) handleRename(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if err := decodeBody(w, r, &in); err != nil {
		s.writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	clean := map[string]string{}
	for k, v := range in {
		if _, ok := renamable[k]; !ok {
			s.writeError(w, http.StatusBadRequest, "unknown setting "+k)
			return
		}
		v = strings.TrimSpace(v)
		if len([]rune(v)) > 40 {
			s.writeError(w, http.StatusBadRequest, k+" is too long")
			return
		}
		clean[k] = v
	}

	if err := s.workspace.SaveSettings(r.Context(), clean); err != nil {
		s.log.Error("saving settings", "error", err)
		s.writeError(w, http.StatusInternalServerError, "could not save that")
		return
	}

	s.feed.Announce("workspace.changed", nil)
	s.handleWorkspace(w, r)
}

// mount hands back a way to register routes that all live inside one module.
func (s *Server) mount(mux *http.ServeMux, key string) func(pattern string, h http.HandlerFunc) {
	return func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, s.within(key, h))
	}
}
