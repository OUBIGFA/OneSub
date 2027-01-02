package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/OUBIGFA/OneSub/apps/desktop/internal/media"
	"github.com/OUBIGFA/OneSub/apps/desktop/internal/project"
)

// liveWindowInfo is written to <dataRoot>/runtime/live-window.json (0600)
// while a desktop window is active so MCP and CLI can route edits live.
type liveWindowInfo struct {
	PID         int    `json:"pid"`
	Port        int    `json:"port"`
	Token       string `json:"token"`
	ProjectPath string `json:"projectPath"`
	SequenceID  string `json:"sequenceId"`
	StartedAt   int64  `json:"startedAt"`
}

type liveIPCServer struct {
	mu       sync.Mutex
	info     liveWindowInfo
	metaPath string
	listener net.Listener
	server   *http.Server
	runUI    func(ctx context.Context, fn func() (any, error)) (any, error)
	stateFn  func() (liveWindowState, error)
	editFn   func(in editTimelineIn) (editTimelineOut, error)
	seekFn   func(atMs int64) error
	cpFn     func(in checkpointRequest) (checkpointResponse, error)
}

type liveWindowState struct {
	PID         int         `json:"pid"`
	ProjectPath string      `json:"projectPath"`
	PlayheadMs  int64       `json:"playheadMs"`
	Timeline    timelineOut `json:"timeline"`
}

type checkpointRequest struct {
	Action string `json:"action"` // save, list, restore, delete
	Name   string `json:"name,omitempty"`
	Note   string `json:"note,omitempty"`
}

type checkpointResponse struct {
	Action      string                       `json:"action"`
	Checkpoint  *project.WorkflowCheckpoint  `json:"checkpoint,omitempty"`
	Checkpoints []project.WorkflowCheckpoint `json:"checkpoints,omitempty"`
	Revision    int64                        `json:"revision,omitempty"`
}

func liveWindowMetaPath(dataRoot string) string {
	return filepath.Join(dataRoot, "runtime", "live-window.json")
}

func randomHexToken(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func startLiveIPCServer(dataRoot string, runUI func(ctx context.Context, fn func() (any, error)) (any, error),
	stateFn func() (liveWindowState, error),
	editFn func(in editTimelineIn) (editTimelineOut, error),
	seekFn func(atMs int64) error,
	cpFn func(in checkpointRequest) (checkpointResponse, error),
) (*liveIPCServer, error) {
	token, err := randomHexToken(32)
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	addr := ln.Addr().(*net.TCPAddr)
	metaPath := liveWindowMetaPath(dataRoot)
	if err := os.MkdirAll(filepath.Dir(metaPath), 0700); err != nil {
		_ = ln.Close()
		return nil, err
	}
	srv := &liveIPCServer{
		info: liveWindowInfo{
			PID:       os.Getpid(),
			Port:      addr.Port,
			Token:     token,
			StartedAt: time.Now().UTC().Unix(),
		},
		metaPath: metaPath,
		listener: ln,
		runUI:    runUI,
		stateFn:  stateFn,
		editFn:   editFn,
		seekFn:   seekFn,
		cpFn:     cpFn,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/health", srv.auth(srv.handleHealth))
	mux.HandleFunc("/v1/state", srv.auth(srv.handleState))
	mux.HandleFunc("/v1/timeline/edit", srv.auth(srv.handleEdit))
	mux.HandleFunc("/v1/timeline/seek", srv.auth(srv.handleSeek))
	mux.HandleFunc("/v1/checkpoint", srv.auth(srv.handleCheckpoint))
	srv.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	if err := srv.writeMeta(); err != nil {
		_ = ln.Close()
		return nil, err
	}
	go func() { _ = srv.server.Serve(ln) }()
	return srv, nil
}

func (s *liveIPCServer) writeMeta() error {
	s.mu.Lock()
	raw, err := json.MarshalIndent(s.info, "", "  ")
	path := s.metaPath
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0600)
}

func (s *liveIPCServer) UpdateProject(projectPath, sequenceID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	changed := s.info.ProjectPath != projectPath || s.info.SequenceID != sequenceID
	s.info.ProjectPath = projectPath
	s.info.SequenceID = sequenceID
	s.mu.Unlock()
	if changed {
		_ = s.writeMeta()
	}
}

func (s *liveIPCServer) Close() {
	if s == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.server.Shutdown(ctx)
	_ = s.listener.Close()
	_ = os.Remove(s.metaPath)
}

func (s *liveIPCServer) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.info.Token)) != 1 {
			writeJSONError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *liveIPCServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	info := s.info
	s.mu.Unlock()
	info.Token = ""
	writeJSON(w, http.StatusOK, info)
}

func (s *liveIPCServer) handleState(w http.ResponseWriter, r *http.Request) {
	res, err := s.runUI(r.Context(), func() (any, error) {
		return s.stateFn()
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *liveIPCServer) handleEdit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var in editTimelineIn
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.runUI(r.Context(), func() (any, error) {
		return s.editFn(in)
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *liveIPCServer) handleSeek(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var in struct {
		AtMs int64 `json:"at_ms"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	_, err := s.runUI(r.Context(), func() (any, error) {
		return nil, s.seekFn(in.AtMs)
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "at_ms": in.AtMs})
}

func (s *liveIPCServer) handleCheckpoint(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	var in checkpointRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	res, err := s.runUI(r.Context(), func() (any, error) {
		return s.cpFn(in)
	})
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// liveIPCClient calls a running desktop window over loopback HTTP.
type liveIPCClient struct {
	info   liveWindowInfo
	client *http.Client
}

// discoverLiveWindow finds an active OneSub desktop window matching projectPath
// (or any active window when projectPath is empty). Stale files are cleaned up.
func discoverLiveWindow(ctx context.Context, dataRoot, projectPath string) (*liveIPCClient, bool) {
	metaPath := liveWindowMetaPath(dataRoot)
	raw, err := os.ReadFile(metaPath)
	if err != nil {
		return nil, false
	}
	var info liveWindowInfo
	if err := json.Unmarshal(raw, &info); err != nil || info.Port <= 0 || info.Token == "" {
		return nil, false
	}
	cli := &liveIPCClient{
		info:   info,
		client: &http.Client{Timeout: 5 * time.Second},
	}
	var live liveWindowInfo
	if err := cli.doJSON(ctx, http.MethodGet, "/v1/health", nil, &live); err != nil {
		// Server is gone; remove stale metadata.
		_ = os.Remove(metaPath)
		return nil, false
	}
	cli.info.ProjectPath = live.ProjectPath
	cli.info.SequenceID = live.SequenceID
	if strings.TrimSpace(projectPath) != "" {
		if live.ProjectPath == "" || !samePath(projectPath, live.ProjectPath) {
			return nil, false
		}
	}
	return cli, true
}

func (c *liveIPCClient) doJSON(ctx context.Context, method, path string, in, out any) error {
	var body *bytes.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	} else {
		body = bytes.NewReader(nil)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", c.info.Port, path)
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.info.Token)
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			return fmt.Errorf("live window HTTP %d", resp.StatusCode)
		}
		return errors.New(e.Error)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func (c *liveIPCClient) State(ctx context.Context) (liveWindowState, error) {
	var st liveWindowState
	err := c.doJSON(ctx, http.MethodGet, "/v1/state", nil, &st)
	return st, err
}

func (c *liveIPCClient) EditTimeline(ctx context.Context, in editTimelineIn) (editTimelineOut, error) {
	var out editTimelineOut
	err := c.doJSON(ctx, http.MethodPost, "/v1/timeline/edit", in, &out)
	return out, err
}

func (c *liveIPCClient) Checkpoint(ctx context.Context, in checkpointRequest) (checkpointResponse, error) {
	var out checkpointResponse
	err := c.doJSON(ctx, http.MethodPost, "/v1/checkpoint", in, &out)
	return out, err
}

// startNativeLiveIPC wires the running NativeApp window to the local IPC server
// so external MCP and CLI calls update the live timeline with full Ctrl+Z undo.
func (a *NativeApp) startNativeLiveIPC() {
	if a.dataRoot == "" || a.win == nil {
		return
	}
	runUI := func(ctx context.Context, fn func() (any, error)) (any, error) {
		type reply struct {
			val any
			err error
		}
		ch := make(chan reply, 1)
		a.update(func() {
			v, err := fn()
			ch <- reply{val: v, err: err}
		})
		select {
		case r := <-ch:
			return r.val, r.err
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(10 * time.Second):
			return nil, errors.New("live window UI timed out")
		}
	}
	stateFn := func() (liveWindowState, error) {
		p := &a.production
		n := p.node(p.sequence)
		if n == nil {
			return liveWindowState{}, errors.New("no active timeline sequence")
		}
		projPath := ""
		if a.snapshot != nil {
			projPath = a.snapshot.Path
		}
		snap := timelineSnapshot(p.revision, &p.graph, n)
		return liveWindowState{
			PID:         os.Getpid(),
			ProjectPath: projPath,
			PlayheadMs:  p.playhead.Milliseconds(),
			Timeline:    snap,
		}, nil
	}
	editFn := func(in editTimelineIn) (editTimelineOut, error) {
		return a.applyLiveTimelineEdit(in)
	}
	seekFn := func(atMs int64) error {
		d := time.Duration(max(int64(0), atMs)) * time.Millisecond
		a.seekProgram(d)
		a.production.edit.Reveal(a.production.playhead)
		return nil
	}
	cpFn := func(in checkpointRequest) (checkpointResponse, error) {
		return a.handleNativeCheckpoint(in)
	}
	srv, err := startLiveIPCServer(a.dataRoot, runUI, stateFn, editFn, seekFn, cpFn)
	if err == nil {
		a.liveIPC = srv
		if a.snapshot != nil {
			srv.UpdateProject(a.snapshot.Path, a.production.sequence)
		}
	}
}

func (a *NativeApp) applyLiveTimelineEdit(in editTimelineIn) (editTimelineOut, error) {
	p := &a.production
	seq := p.node(p.sequence)
	if seq == nil {
		return editTimelineOut{}, errors.New("no active timeline sequence")
	}
	if in.SequenceID != "" && in.SequenceID != seq.ID {
		seq = p.node(in.SequenceID)
		if seq == nil {
			return editTimelineOut{}, fmt.Errorf("unknown sequence node %q", in.SequenceID)
		}
	}
	// Match the closed-project MCP path. Revision zero is valid only for a
	// project with no saved workflow revisions, so it must not bypass the
	// conflict check once the live project has a head revision.
	if !in.DryRun && in.ExpectedRevision != p.revision {
		return editTimelineOut{}, errors.New("workflow revision conflict; read_timeline again")
	}
	anchorCtx := timelineAnchorContext{
		FPS:        sequenceFPS(seq.FPS),
		PlayheadMs: p.playhead.Milliseconds(),
		DurationMs: sequenceDurationMs(seq),
		RangeInMs:  seq.RangeIn,
		RangeOutMs: seq.RangeOut,
		Clips:      seq.Clips,
		Markers:    seq.Markers,
		Captions:   a.timelineCaptions(),
	}
	var prevEdit *sequenceEdit
	if !in.DryRun && seq.ID == p.sequence {
		snap := sequenceEdit{
			label:      "Agent timeline edit",
			clips:      cloneSequenceClips(seq.Clips),
			titles:     slices.Clone(seq.Titles),
			markers:    slices.Clone(seq.Markers),
			rangeIn:    seq.RangeIn,
			rangeOut:   seq.RangeOut,
			look:       seq.Look,
			adjust:     cloneAdjust(seq.Adjust),
			tracks:     slices.Clone(seq.Tracks),
			vTracks:    seq.VideoTracks,
			aTracks:    seq.AudioTracks,
			inputs:     slices.Clone(seq.Inputs),
			mediaNodes: p.snapshotMediaNodes(),
		}
		prevEdit = &snap
	}
	var prevSeq flowNode
	var prevUndo, prevRedo []sequenceEdit
	var prevFile string
	var hadPrevFile bool
	var prevInfo media.Info
	var hadPrevInfo bool
	if !in.DryRun {
		prevSeq = *seq
		prevSeq.Clips = cloneSequenceClips(seq.Clips)
		prevSeq.Titles = slices.Clone(seq.Titles)
		prevSeq.Markers = slices.Clone(seq.Markers)
		prevSeq.Tracks = slices.Clone(seq.Tracks)
		prevSeq.Adjust = cloneAdjust(seq.Adjust)
		prevUndo = slices.Clone(p.undo)
		prevRedo = slices.Clone(p.redo)
		prevFile, hadPrevFile = p.files[seq.ID]
		prevInfo, hadPrevInfo = p.resultInfo[seq.ID]
	}
	out, err := applyTimelineOps(seq, &p.graph, in.Operations, anchorCtx, in.DryRun)
	if err != nil {
		return editTimelineOut{}, err
	}
	if !in.DryRun {
		if prevEdit != nil {
			p.undo = append(p.undo[max(0, len(p.undo)-99):], *prevEdit)
			p.redo = nil
			p.restoreTimeline(seq)
			p.invalidateSequence()
			a.syncProgram()
		} else {
			delete(p.files, seq.ID)
			delete(p.resultInfo, seq.ID)
		}
		if err := a.flushWorkflow(); err != nil {
			*seq = prevSeq
			p.undo = prevUndo
			p.redo = prevRedo
			if hadPrevFile {
				p.files[seq.ID] = prevFile
			}
			if hadPrevInfo {
				p.resultInfo[seq.ID] = prevInfo
			}
			if prevEdit != nil {
				p.restoreTimeline(seq)
				a.syncProgram()
			}
			return editTimelineOut{}, err
		}
	}
	out.Revision = p.revision
	out.LiveWindow = true
	return out, nil
}

func (a *NativeApp) handleNativeCheckpoint(in checkpointRequest) (checkpointResponse, error) {
	if a.store == nil {
		return checkpointResponse{}, errors.New("no open project")
	}
	p := &a.production
	switch strings.ToLower(strings.TrimSpace(in.Action)) {
	case "save":
		if err := a.flushWorkflow(); err != nil {
			return checkpointResponse{}, err
		}
		raw := a.workflowJSON()
		if len(raw) == 0 {
			return checkpointResponse{}, errors.New("no timeline workflow to checkpoint")
		}
		cp, err := a.store.SaveCheckpoint(in.Name, in.Note, p.revision, raw)
		if err != nil {
			return checkpointResponse{}, err
		}
		a.refreshCheckpoints()
		return checkpointResponse{Action: "save", Checkpoint: &cp, Revision: p.revision}, nil
	case "list":
		list, err := a.store.ListCheckpoints()
		if err != nil {
			return checkpointResponse{}, err
		}
		return checkpointResponse{Action: "list", Checkpoints: list, Revision: p.revision}, nil
	case "restore":
		cp, err := a.store.GetCheckpoint(in.Name)
		if err != nil {
			return checkpointResponse{}, err
		}
		var graph workflowInput
		if err := json.Unmarshal(cp.Body, &graph); err != nil {
			return checkpointResponse{}, err
		}
		if len(graph.Nodes) == 0 {
			return checkpointResponse{}, errors.New("checkpoint workflow has no nodes")
		}
		prevGraph := p.graph
		prevSequence := p.sequence
		prevUndo := slices.Clone(p.undo)
		prevRedo := slices.Clone(p.redo)
		p.pushNodeEdit("Restore checkpoint: " + cp.Name)
		p.graph = graph
		if seq := p.node(p.sequence); seq != nil {
			p.restoreTimeline(seq)
		} else {
			for i := range p.graph.Nodes {
				if p.graph.Nodes[i].Kind == "sequence" {
					p.sequence = p.graph.Nodes[i].ID
					p.restoreTimeline(&p.graph.Nodes[i])
					break
				}
			}
		}
		p.invalidateSequence()
		if err := a.flushWorkflow(); err != nil {
			p.graph = prevGraph
			p.sequence = prevSequence
			p.undo = prevUndo
			p.redo = prevRedo
			if seq := p.node(p.sequence); seq != nil {
				p.restoreTimeline(seq)
			}
			a.syncProgram()
			return checkpointResponse{}, err
		}
		a.sound.clearProject()
		a.refreshWorkspaceSounds()
		a.syncProgram()
		a.refreshCheckpoints()
		return checkpointResponse{Action: "restore", Checkpoint: &cp, Revision: p.revision}, nil
	case "delete":
		if err := a.store.DeleteCheckpoint(in.Name); err != nil {
			return checkpointResponse{}, err
		}
		a.refreshCheckpoints()
		return checkpointResponse{Action: "delete", Revision: p.revision}, nil
	default:
		return checkpointResponse{}, fmt.Errorf("unsupported checkpoint action %q (use save, list, restore, or delete)", in.Action)
	}
}

func (a *NativeApp) refreshCheckpoints() {
	if a.store == nil {
		a.production.checkpoints = nil
		return
	}
	if list, err := a.store.ListCheckpoints(); err == nil {
		a.production.checkpoints = list
	}
}

// hydrateTimelineUndo restores recent persisted workflow revisions from SQLite
// into p.undo when reopening a project so Ctrl+Z works across restarts.
func (a *NativeApp) hydrateTimelineUndo() {
	if a.store == nil {
		return
	}
	p := &a.production
	revs, err := a.store.RecentWorkflowRevisions(50)
	if err != nil || len(revs) < 2 {
		return
	}
	// Drop the newest revision (that is the current live state); push earlier ones.
	var restored []sequenceEdit
	for _, r := range revs[:len(revs)-1] {
		var g workflowInput
		if json.Unmarshal(r.Body, &g) != nil {
			continue
		}
		var seq *flowNode
		for i := range g.Nodes {
			if g.Nodes[i].Kind == "sequence" && (p.sequence == "" || g.Nodes[i].ID == p.sequence) {
				seq = &g.Nodes[i]
				break
			}
		}
		if seq == nil {
			continue
		}
		var mediaNodes []flowNode
		for _, n := range g.Nodes {
			if n.Kind == "media" {
				mediaNodes = append(mediaNodes, n)
			}
		}
		restored = append(restored, sequenceEdit{
			label:      fmt.Sprintf("Revision #%d", r.Revision),
			clips:      cloneSequenceClips(seq.Clips),
			titles:     slices.Clone(seq.Titles),
			markers:    slices.Clone(seq.Markers),
			rangeIn:    seq.RangeIn,
			rangeOut:   seq.RangeOut,
			tracks:     slices.Clone(seq.Tracks),
			vTracks:    seq.VideoTracks,
			aTracks:    seq.AudioTracks,
			inputs:     slices.Clone(seq.Inputs),
			look:       seq.Look,
			adjust:     cloneAdjust(seq.Adjust),
			mediaNodes: mediaNodes,
		})
	}
	if len(restored) > 0 {
		p.undo = restored
	}
}
