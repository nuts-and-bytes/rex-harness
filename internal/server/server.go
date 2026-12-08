package server

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/nuts-and-bytes/rex-harness/internal/canvas"
	"github.com/nuts-and-bytes/rex-harness/internal/model"
	"github.com/nuts-and-bytes/rex-harness/internal/provider"
	"github.com/nuts-and-bytes/rex-harness/internal/rexctl"
	"github.com/nuts-and-bytes/rex-harness/internal/store"
	"github.com/nuts-and-bytes/rex-harness/internal/superagent"
)

//go:embed web/index.html
var webFS embed.FS

type Server struct {
	mu       sync.RWMutex
	rex      *rexctl.Controller
	registry *provider.Registry
	engine   *canvas.Engine
	sa       *superagent.Runtime
	hubPath  string
	hubState *model.HubState
	convs    []model.Conversation
	lastSync time.Time
}

func New() *Server {
	rex := rexctl.New()
	stPath := store.DefaultPath()
	st, _ := store.Load(stPath)
	eng := canvas.NewEngine(rex)
	s := &Server{
		rex:      rex,
		registry: provider.DefaultRegistry(),
		engine:   eng,
		sa:       superagent.NewRuntime(rex, eng),
		hubPath:  stPath,
		hubState: st,
	}
	if len(st.Cache) > 0 {
		s.convs = s.applyOverlay(st.Cache, nil)
	}
	// Background live poller for canvas + Super-Agent Watchdog
	go func() {
		s.refreshHub()
		tick := 0
		for {
			s.engine.Poll()
			tick++
			if tick%8 == 0 {
				s.sa.WatchdogTick()
			}
			time.Sleep(1800 * time.Millisecond)
		}
	}()
	return s
}

func (s *Server) Start(addr string) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)

	// Canvas API (Read-only Control Room + Auto-Discovery Roster)
	mux.HandleFunc("/api/canvas/state", s.handleCanvasState)
	mux.HandleFunc("/api/canvas/panes", s.handleCanvasPanes)
	mux.HandleFunc("/api/canvas/roster", s.handleCanvasRoster)
	mux.HandleFunc("/api/canvas/node/update", s.handleCanvasUpdate)
	mux.HandleFunc("/api/canvas/node/bind", s.handleCanvasBind)
	mux.HandleFunc("/api/canvas/node/focus", s.handleCanvasFocus)
	mux.HandleFunc("/api/canvas/node/capture", s.handleCanvasCapture)

	// Super-Agent (Router-Worker Event Bus) API
	mux.HandleFunc("/api/sa/status", s.handleSAStatus)
	mux.HandleFunc("/api/sa/dispatch", s.handleSADispatch)
	mux.HandleFunc("/api/sa/report", s.handleSAReport)
	mux.HandleFunc("/api/sa/steer", s.handleSASteer)

	// Hub API
	mux.HandleFunc("/api/hub/state", s.handleHubState)
	mux.HandleFunc("/api/hub/refresh", s.handleHubRefresh)
	mux.HandleFunc("/api/hub/open", s.handleHubOpen)
	mux.HandleFunc("/api/hub/new", s.handleHubNew)
	mux.HandleFunc("/api/hub/folder/add", s.handleHubFolderAdd)
	mux.HandleFunc("/api/hub/folder/delete", s.handleHubFolderDelete)
	mux.HandleFunc("/api/hub/move", s.handleHubMove)
	mux.HandleFunc("/api/hub/rename", s.handleHubRename)
	mux.HandleFunc("/api/hub/pin", s.handleHubPin)
	mux.HandleFunc("/api/hub/archive", s.handleHubArchive)
	mux.HandleFunc("/api/hub/delete", s.handleHubDelete)

	fmt.Printf("RexStudio backend listening on http://%s\n", addr)
	return http.ListenAndServe(addr, withCORS(mux))
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	data, err := webFS.ReadFile("web/index.html")
	if err != nil {
		http.Error(w, "UI missing", 500)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(data)
}

// --- Canvas Handlers ---

func (s *Server) handleCanvasState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.engine.Snapshot())
}

func (s *Server) handleCanvasPanes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"panes": s.engine.ListLiveRexPanes()})
}

func (s *Server) handleCanvasRoster(w http.ResponseWriter, r *http.Request) {
	var req canvas.BotNode
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	n := s.engine.RegisterOrUpdate(req)
	writeJSON(w, n)
}

func (s *Server) handleCanvasUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string   `json:"id"`
		Name        *string  `json:"name"`
		Codename    *string  `json:"codename"`
		Project     *string  `json:"project"`
		Agent       *string  `json:"agent"`
		LoopGoal    *string  `json:"loop_goal"`
		LoopTrigger *string  `json:"loop_trigger"`
		Cwd         *string  `json:"cwd"`
		X           *float64 `json:"x"`
		Y           *float64 `json:"y"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	n, err := s.engine.UpdateNode(req.ID, func(node *canvas.BotNode) {
		if req.Name != nil {
			node.Name = *req.Name
		}
		if req.Codename != nil {
			node.Codename = *req.Codename
		}
		if req.Project != nil {
			node.Project = *req.Project
		}
		if req.Agent != nil {
			node.Agent = *req.Agent
		}
		if req.LoopGoal != nil {
			node.LoopGoal = *req.LoopGoal
		}
		if req.LoopTrigger != nil {
			node.LoopTrigger = *req.LoopTrigger
		}
		if req.Cwd != nil {
			node.Cwd = *req.Cwd
		}
		if req.X != nil {
			node.X = *req.X
		}
		if req.Y != nil {
			node.Y = *req.Y
		}
	})
	if err != nil {
		writeErr(w, 404, err)
		return
	}
	writeJSON(w, n)
}

func (s *Server) handleCanvasBind(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID        string `json:"id"`
		SessionID string `json:"session_id"`
		BlockID   string `json:"block_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	n, err := s.engine.BindNode(req.ID, req.SessionID, req.BlockID)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, n)
}

func (s *Server) handleCanvasFocus(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	if err := s.engine.FocusNode(req.ID); err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleCanvasCapture(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	out, err := s.engine.CaptureNodeOutput(id)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, map[string]string{"output": out})
}

// --- Super-Agent Handlers ---

func (s *Server) handleSAStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, s.sa.Snapshot())
}

func (s *Server) handleSADispatch(w http.ResponseWriter, r *http.Request) {
	var req superagent.DispatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	wt, err := s.sa.DispatchWorker(req)
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, wt)
}

func (s *Server) handleSAReport(w http.ResponseWriter, r *http.Request) {
	var req superagent.ReportRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	ev, err := s.sa.ReportEvent(req)
	if err != nil {
		writeErr(w, 400, err)
		return
	}
	writeJSON(w, ev)
}

func (s *Server) handleSASteer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WorkerID string `json:"worker_id"`
		Message  string `json:"message"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	result := s.sa.SteerWorker(req.WorkerID, req.Message)
	if !result.OK {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(struct {
			superagent.SteerResult
			Error string `json:"error"`
		}{SteerResult: result, Error: result.Message})
		return
	}
	writeJSON(w, result)
}

// --- Hub Handlers ---

func (s *Server) applyOverlay(raw []model.Conversation, live map[string]string) []model.Conversation {
	validFolders := map[string]bool{}
	for _, f := range s.hubState.Folders {
		validFolders[f.ID] = true
	}
	out := make([]model.Conversation, 0, len(raw))
	for _, c := range raw {
		if c.AutoTitle == "" {
			provider.EnrichNaming(&c)
		}
		if alias := s.hubState.Aliases[c.Key]; alias != "" {
			c.Alias = alias
		}
		if s.hubState.Pinned[c.Key] {
			c.Pinned = true
		}
		if s.hubState.Archived[c.Key] {
			c.Archived = true
		}
		if fid := s.hubState.Assignments[c.Key]; fid != "" && validFolders[fid] {
			c.FolderID = fid
		} else {
			c.FolderID = ""
		}
		if live != nil {
			if b, ok := s.hubState.Bindings[c.Key]; ok && b.BlockID != "" {
				if sess, alive := live[b.BlockID]; alive {
					c.LiveBlock = b.BlockID
					c.LiveSess = sess
				}
			}
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		if out[i].IsLive() != out[j].IsLive() {
			return out[i].IsLive()
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

func (s *Server) refreshHub() {
	raw, _ := s.registry.ListAll()
	live := s.rex.LiveBlockMap()
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, err := store.Load(s.hubPath); err == nil {
		s.hubState = st
	}
	s.convs = s.applyOverlay(raw, live)
	s.hubState.Cache = s.convs
	s.lastSync = time.Now()
	_ = store.Save(s.hubPath, s.hubState)
}

func (s *Server) handleHubState(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	needRefresh := time.Since(s.lastSync) > 15*time.Second
	s.mu.RUnlock()
	if needRefresh {
		go s.refreshHub()
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	writeJSON(w, map[string]any{
		"folders":       s.hubState.Folders,
		"conversations": s.convs,
	})
}

func (s *Server) handleHubRefresh(w http.ResponseWriter, r *http.Request) {
	s.refreshHub()
	s.handleHubState(w, r)
}

func (s *Server) findConvLocked(key string) *model.Conversation {
	for i := range s.convs {
		if s.convs[i].Key == key {
			cp := s.convs[i]
			return &cp
		}
	}
	return nil
}

func (s *Server) handleHubOpen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	s.mu.Lock()
	c := s.findConvLocked(req.Key)
	if c == nil {
		s.mu.Unlock()
		writeErr(w, 404, fmt.Errorf("conversation not found"))
		return
	}
	prov, ok := s.registry.Get(c.Agent)
	if !ok {
		s.mu.Unlock()
		writeErr(w, 400, fmt.Errorf("provider unavailable"))
		return
	}
	cwd, args := prov.ResumeCommand(*c, "")
	_, _, reused, err := s.rex.SmartOpenConversation(s.hubState, *c, cwd, args)
	if err == nil {
		_ = store.Save(s.hubPath, s.hubState)
	}
	s.mu.Unlock()
	if err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "reused": reused})
}

func (s *Server) handleHubNew(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Agent string `json:"agent"`
		Cwd   string `json:"cwd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	prov, ok := s.registry.Get(model.AgentKind(req.Agent))
	if !ok {
		writeErr(w, 400, fmt.Errorf("unknown agent"))
		return
	}
	cwd := req.Cwd
	home, _ := os.UserHomeDir()
	if cwd == "" || cwd == "~" {
		cwd = home
	} else if strings.HasPrefix(cwd, "~/") {
		cwd = filepath.Join(home, cwd[2:])
	}
	if _, _, err := s.rex.OpenInNewTab(cwd, prov.NewCommand(cwd, "")); err != nil {
		writeErr(w, 500, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleHubFolderAdd(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Agent      string `json:"agent"`
		Name       string `json:"name"`
		DefaultCwd string `json:"default_cwd"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	s.mu.Lock()
	f := model.Folder{
		ID:         store.NewFolderID(),
		Agent:      model.AgentKind(req.Agent),
		Name:       strings.TrimSpace(req.Name),
		DefaultCwd: strings.TrimSpace(req.DefaultCwd),
	}
	s.hubState.Folders = append(s.hubState.Folders, f)
	_ = store.Save(s.hubPath, s.hubState)
	s.mu.Unlock()
	writeJSON(w, f)
}

func (s *Server) handleHubFolderDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	s.mu.Lock()
	next := make([]model.Folder, 0, len(s.hubState.Folders))
	for _, f := range s.hubState.Folders {
		if f.ID != req.ID {
			next = append(next, f)
		}
	}
	s.hubState.Folders = next
	for ck, fid := range s.hubState.Assignments {
		if fid == req.ID {
			delete(s.hubState.Assignments, ck)
		}
	}
	s.convs = s.applyOverlay(s.convs, nil)
	_ = store.Save(s.hubPath, s.hubState)
	s.mu.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleHubMove(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key      string `json:"key"`
		FolderID string `json:"folder_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	s.mu.Lock()
	if req.FolderID == "" {
		delete(s.hubState.Assignments, req.Key)
	} else {
		s.hubState.Assignments[req.Key] = req.FolderID
	}
	s.convs = s.applyOverlay(s.convs, nil)
	_ = store.Save(s.hubPath, s.hubState)
	s.mu.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleHubRename(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key   string `json:"key"`
		Alias string `json:"alias"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	s.mu.Lock()
	if strings.TrimSpace(req.Alias) == "" {
		delete(s.hubState.Aliases, req.Key)
	} else {
		s.hubState.Aliases[req.Key] = strings.TrimSpace(req.Alias)
	}
	s.convs = s.applyOverlay(s.convs, nil)
	_ = store.Save(s.hubPath, s.hubState)
	s.mu.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleHubPin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	s.mu.Lock()
	if s.hubState.Pinned[req.Key] {
		delete(s.hubState.Pinned, req.Key)
	} else {
		s.hubState.Pinned[req.Key] = true
	}
	s.convs = s.applyOverlay(s.convs, nil)
	_ = store.Save(s.hubPath, s.hubState)
	s.mu.Unlock()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleHubArchive(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	s.mu.Lock()
	c := s.findConvLocked(req.Key)
	if c == nil {
		s.mu.Unlock()
		writeErr(w, 404, fmt.Errorf("not found"))
		return
	}
	prov, _ := s.registry.Get(c.Agent)
	was := c.Archived
	s.mu.Unlock()

	if prov != nil {
		if was {
			_ = prov.Unarchive(*c)
		} else {
			_ = prov.Archive(*c)
		}
	}
	s.mu.Lock()
	if was {
		delete(s.hubState.Archived, req.Key)
	} else if c.Agent == model.AgentAgy {
		s.hubState.Archived[req.Key] = true
	}
	_ = store.Save(s.hubPath, s.hubState)
	s.mu.Unlock()
	s.refreshHub()
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) handleHubDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, 400, err)
		return
	}
	s.mu.Lock()
	c := s.findConvLocked(req.Key)
	if c == nil {
		s.mu.Unlock()
		writeErr(w, 404, fmt.Errorf("not found"))
		return
	}
	prov, _ := s.registry.Get(c.Agent)
	s.mu.Unlock()

	if prov != nil {
		if err := prov.Delete(*c); err != nil {
			writeErr(w, 500, err)
			return
		}
	}
	s.mu.Lock()
	delete(s.hubState.Assignments, req.Key)
	delete(s.hubState.Aliases, req.Key)
	delete(s.hubState.Pinned, req.Key)
	delete(s.hubState.Archived, req.Key)
	delete(s.hubState.Bindings, req.Key)
	_ = store.Save(s.hubPath, s.hubState)
	s.mu.Unlock()
	s.refreshHub()
	writeJSON(w, map[string]bool{"ok": true})
}
