package rexctl

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nuts-and-bytes/rex-harness/internal/model"
)

type Controller struct {
	rexBin string
}

func New() *Controller {
	home, _ := os.UserHomeDir()
	bin := filepath.Join(home, ".local", "bin", "rex")
	if _, err := os.Stat(bin); err != nil {
		bin = "rex"
	}
	return &Controller{rexBin: bin}
}

type liveSession struct {
	SessionID string `json:"session_id"`
	Label     string `json:"label"`
}

type liveBlock struct {
	BlockID   string `json:"block_id"`
	SessionID string `json:"session_id"`
	WindowID  string `json:"window_id"`
	Label     string `json:"label"`
	Command   string `json:"command"`
}

// LiveBlockMap returns a map of blockID -> sessionID for all currently alive Rex blocks.
func (c *Controller) LiveBlockMap() map[string]string {
	result := make(map[string]string)
	out, err := c.run("ls", "--json")
	if err != nil {
		return result
	}
	var lsResp struct {
		Sessions []liveSession `json:"sessions"`
	}
	if err := json.Unmarshal(out, &lsResp); err != nil {
		return result
	}
	for _, s := range lsResp.Sessions {
		bout, err := c.run("block", "ls", "-s", s.SessionID, "--json")
		if err != nil {
			continue
		}
		var bResp struct {
			Blocks []liveBlock `json:"blocks"`
		}
		if err := json.Unmarshal(bout, &bResp); err != nil {
			continue
		}
		for _, b := range bResp.Blocks {
			result[b.BlockID] = s.SessionID
		}
	}
	return result
}

func (c *Controller) activeClientID() string {
	out, err := c.run("client", "ls", "--json")
	if err != nil {
		return ""
	}
	var resp struct {
		Clients []struct {
			ClientID        string `json:"client_id"`
			ConnectionState string `json:"connection_state"`
			Info            struct {
				Kind string `json:"kind"`
			} `json:"info"`
		} `json:"clients"`
	}
	if err := json.Unmarshal(out, &resp); err != nil {
		return ""
	}
	id := ""
	for _, cl := range resp.Clients {
		if cl.Info.Kind == "app" && cl.ConnectionState == "connected" {
			id = cl.ClientID
		}
	}
	return id
}

func (c *Controller) CurrentSessionID() string {
	if s := os.Getenv("REX_SESSION"); s != "" {
		return s
	}
	out, err := c.run("ls", "--json")
	if err != nil {
		return ""
	}
	var resp struct {
		Sessions []liveSession `json:"sessions"`
	}
	if err := json.Unmarshal(out, &resp); err != nil || len(resp.Sessions) == 0 {
		return ""
	}
	for _, s := range resp.Sessions {
		if s.Label == "ai-agents" {
			return s.SessionID
		}
	}
	return resp.Sessions[0].SessionID
}

// FocusPane switches Rex to sessionID + the block's exact window_id (tab) and focuses blockID.
func (c *Controller) FocusPane(sessionID, blockID string) error {
	winID := ""
	if sessionID != "" && blockID != "" {
		if bout, err := c.run("block", "ls", "-s", sessionID, "--json"); err == nil {
			var bResp struct {
				Blocks []liveBlock `json:"blocks"`
			}
			if json.Unmarshal(bout, &bResp) == nil {
				for _, b := range bResp.Blocks {
					if b.BlockID == blockID {
						winID = b.WindowID
						break
					}
				}
			}
		}
	}
	if client := c.activeClientID(); client != "" && sessionID != "" {
		selArgs := []string{"-C", client, "do", "session.select", "session_id=" + sessionID}
		if winID != "" {
			selArgs = append(selArgs, "window_id="+winID)
		}
		_, _ = c.run(selArgs...)
	}
	args := []string{"focus"}
	if sessionID != "" {
		args = append(args, "-s", sessionID)
	}
	args = append(args, blockID)
	_, err := c.run(args...)
	return err
}

// ClosePane closes a Rex block (terminating the process running in that pane and freeing its RAM).
func (c *Controller) ClosePane(sessionID, blockID string) error {
	if blockID == "" {
		return nil
	}
	args := []string{"block", "close"}
	if sessionID != "" {
		args = append(args, "-s", sessionID)
	}
	args = append(args, blockID)
	_, err := c.run(args...)
	return err
}

// OpenInNewTab creates a new window (tab) inside the current Rex session running cmdArgs in cwd,
// returning the created (sessionID, blockID).
func (c *Controller) OpenInNewTab(cwd string, cmdArgs []string) (string, string, error) {
	sessID := c.CurrentSessionID()
	args := []string{"run", "--interactive", "--json"}
	if sessID != "" {
		args = append(args, "-s", sessID)
	}
	if cwd != "" {
		if st, err := os.Stat(cwd); err == nil && st.IsDir() {
			args = append(args, "-c", cwd)
		}
	}
	args = append(args, "--")
	args = append(args, cmdArgs...)

	out, err := c.run(args...)
	if err != nil {
		return "", "", fmt.Errorf("rex run failed: %w", err)
	}
	var resp struct {
		SessionID string   `json:"session_id"`
		BlockID   string   `json:"block_id"`
		BlockIDs  []string `json:"block_ids"`
	}
	_ = json.Unmarshal(out, &resp)
	bid := resp.BlockID
	if bid == "" && len(resp.BlockIDs) > 0 {
		bid = resp.BlockIDs[0]
	}
	if resp.SessionID != "" {
		sessID = resp.SessionID
	}
	if client := c.activeClientID(); client != "" && sessID != "" {
		_, _ = c.run("-C", client, "do", "session.select", "session_id="+sessID)
	}
	return sessID, bid, nil
}

// OpenInNamedSession ensures a Rex session with `label` exists and opens a new background tab
// running cmdArgs in cwd WITHOUT switching the user's currently focused Rex session.
func (c *Controller) OpenInNamedSession(label, cwd string, cmdArgs []string) (string, string, error) {
	sessID := ""
	if out, err := c.run("ls", "--json"); err == nil {
		var resp struct {
			Sessions []liveSession `json:"sessions"`
		}
		if json.Unmarshal(out, &resp) == nil {
			for _, s := range resp.Sessions {
				if s.Label == label {
					sessID = s.SessionID
					break
				}
			}
		}
	}

	if sessID == "" {
		out, err := c.run("new", label, "--json")
		if err != nil {
			return "", "", fmt.Errorf("rex new %s: %w", label, err)
		}
		var resp struct {
			SessionID      string `json:"session_id"`
			InitialWindows []struct {
				BlockIDs []string `json:"block_ids"`
			} `json:"initial_windows"`
		}
		if err := json.Unmarshal(out, &resp); err != nil || resp.SessionID == "" {
			return "", "", fmt.Errorf("parse rex new response")
		}
		sessID = resp.SessionID
	}

	args := []string{"run", "--interactive", "--focus=false", "--json", "-s", sessID}
	if cwd != "" {
		if st, err := os.Stat(cwd); err == nil && st.IsDir() {
			args = append(args, "-c", cwd)
		}
	}
	args = append(args, "--")
	args = append(args, cmdArgs...)

	out, err := c.run(args...)
	if err != nil {
		return "", "", fmt.Errorf("rex run in %s: %w", label, err)
	}
	var resp struct {
		BlockID  string   `json:"block_id"`
		BlockIDs []string `json:"block_ids"`
	}
	_ = json.Unmarshal(out, &resp)
	bid := resp.BlockID
	if bid == "" && len(resp.BlockIDs) > 0 {
		bid = resp.BlockIDs[0]
	}
	return sessID, bid, nil
}

// DockLeft opens rex-hub in a docked left pane (22% width) of the current session.
func (c *Controller) DockLeft(hubBin string) error {
	sessID := c.CurrentSessionID()
	args := []string{"split", "--split=left", "--ratio", "24"}
	if sessID != "" {
		args = append(args, "-s", sessID)
	}
	args = append(args, "--", hubBin, "--dock")
	_, err := c.run(args...)
	return err
}

// SmartOpenConversation focuses an existing Rex pane if alive, otherwise opens a new tab.
func (c *Controller) SmartOpenConversation(st *model.HubState, conv model.Conversation, cwd string, cmdArgs []string) (string, string, bool, error) {
	live := c.LiveBlockMap()
	if b, ok := st.Bindings[conv.Key]; ok && b.BlockID != "" {
		if liveSess, alive := live[b.BlockID]; alive {
			if err := c.FocusPane(liveSess, b.BlockID); err == nil {
				return liveSess, b.BlockID, true, nil
			}
		}
	}
	sessID, blockID, err := c.OpenInNewTab(cwd, cmdArgs)
	if err != nil {
		return "", "", false, err
	}
	if blockID != "" {
		st.Bindings[conv.Key] = model.PaneBinding{
			SessionID: sessID,
			BlockID:   blockID,
			UpdatedAt: time.Now(),
		}
	}
	return sessID, blockID, false, nil
}

func (c *Controller) run(args ...string) ([]byte, error) {
	cmd := exec.Command(c.rexBin, args...)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out.Bytes(), nil
}

// PaneInfo describes a currently alive Rex pane for canvas binding.
type PaneInfo struct {
	SessionID    string
	SessionLabel string
	BlockID      string
	Label        string
	Snippet      string
}

func (c *Controller) CapturePane(sessionID, blockID string) (string, error) {
	args := []string{"capture"}
	if sessionID != "" {
		args = append(args, "-s", sessionID)
	}
	args = append(args, "-b", blockID, "--trim")
	out, err := c.run(args...)
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func (c *Controller) SendText(sessionID, blockID, text string) error {
	// Flatten newlines so interactive CLIs (agy/codex/grok) don't swallow Enter in paste-mode.
	flat := strings.ReplaceAll(text, "\r\n", " ")
	flat = strings.ReplaceAll(flat, "\n", " ")
	flat = strings.TrimSpace(flat)
	if flat == "" {
		return nil
	}
	args := []string{"send"}
	if sessionID != "" {
		args = append(args, "-s", sessionID)
	}
	args = append(args, "-b", blockID, flat)
	if _, err := c.run(args...); err != nil {
		return err
	}
	// Codex/Agy bracketed-paste digestion needs ~450ms on long prompts before Enter registers.
	time.Sleep(450 * time.Millisecond)
	if err := c.SendKey(sessionID, blockID, "enter"); err != nil {
		return err
	}

	// Verify submission for long prompts: if the text is still sitting unsubmitted on the prompt line,
	// send a follow-up Enter (up to 2 retries) so Workers never stall in the input box!
	if len([]rune(flat)) >= 30 {
		prefix := string([]rune(flat)[:min(14, len([]rune(flat)))])
		for retry := 0; retry < 2; retry++ {
			time.Sleep(550 * time.Millisecond)
			snap, err := c.CapturePane(sessionID, blockID)
			if err != nil {
				break
			}
			low := strings.ToLower(snap)
			if strings.Contains(low, "esc to interrupt") || strings.Contains(low, "generating") || strings.Contains(low, "thought for") || strings.Contains(low, "working") {
				break
			}
			// Check if prompt line still holds the unsent prefix (e.g. "› <prefix>" or "> <prefix>")
			stillInInput := false
			for _, ln := range strings.Split(snap, "\n") {
				t := strings.TrimSpace(ln)
				if (strings.HasPrefix(t, "› ") || strings.HasPrefix(t, "> ")) && strings.Contains(t, prefix) {
					stillInInput = true
					break
				}
			}
			if !stillInInput {
				break
			}
			_ = c.SendKey(sessionID, blockID, "enter")
		}
	}
	return nil
}

// SendEnter sends a single Enter key to a Rex pane (e.g., to approve the highlighted permission prompt).
func (c *Controller) SendEnter(sessionID, blockID string) error {
	return c.SendKey(sessionID, blockID, "enter")
}

// SendKey sends a single key press (e.g. "enter", "escape") to a Rex pane.
func (c *Controller) SendKey(sessionID, blockID, key string) error {
	if blockID == "" || key == "" {
		return nil
	}
	kargs := []string{"send-key"}
	if sessionID != "" {
		kargs = append(kargs, "-s", sessionID)
	}
	kargs = append(kargs, "-b", blockID, key)
	_, err := c.run(kargs...)
	return err
}

// WaitUntilReady polls a newly spawned Rex pane until the target Agent CLI prints its prompt,
// or until timeout elapses. Prevents dropping the initial brief on slow cold starts.
func (c *Controller) WaitUntilReady(sessionID, blockID, agent string, timeout time.Duration) bool {
	if blockID == "" {
		return false
	}
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	deadline := time.Now().Add(timeout)
	ag := strings.ToLower(strings.TrimSpace(agent))
	lastSnap := ""
	stableCount := 0
	started := time.Now()

	for time.Now().Before(deadline) {
		snap, err := c.CapturePane(sessionID, blockID)
		if err == nil && strings.TrimSpace(snap) != "" {
			lowSnap := strings.ToLower(snap)
			if strings.Contains(lowSnap, "do you trust the contents") || strings.Contains(lowSnap, "trust this workspace") {
				_ = c.SendKey(sessionID, blockID, "enter")
				time.Sleep(600 * time.Millisecond)
				continue
			}
			if isAgentReadySnapshot(ag, snap) {
				time.Sleep(500 * time.Millisecond)
				return true
			}
			if snap == lastSnap {
				stableCount++
			} else {
				lastSnap = snap
				stableCount = 0
			}
			// Fallback: if screen has meaningful content and stayed stable for ~2.5s after 5s elapsed
			if time.Since(started) > 5*time.Second && stableCount >= 7 && !strings.Contains(strings.ToLower(snap), "do you trust") {
				return true
			}
		}
		time.Sleep(350 * time.Millisecond)
	}
	return false
}

func isAgentReadySnapshot(agent, snap string) bool {
	low := strings.ToLower(snap)
	if strings.Contains(low, "do you trust") || strings.Contains(low, "trust this folder") {
		return false
	}
	switch agent {
	case "agy":
		return strings.Contains(low, "? for shortcuts")
	case "codex":
		return strings.Contains(low, "context left") || strings.Contains(low, "? for shortcuts")
	case "grok":
		return strings.Contains(snap, "›") || strings.Contains(low, "? for shortcuts")
	default:
		return strings.Contains(low, "? for shortcuts") || strings.Contains(snap, "›")
	}
}

// HasSessionLabel checks whether any live Rex session matches one of the given labels
// using a single lightweight `rex ls --json` call (no pane captures).
// Returns ok=false when the CLI call fails so callers do not misinterpret transient errors
// as all sessions disappearing.
func (c *Controller) HasSessionLabel(labels ...string) (found bool, ok bool) {
	out, err := c.run("ls", "--json")
	if err != nil {
		return false, false
	}
	var lsResp struct {
		Sessions []liveSession `json:"sessions"`
	}
	if err := json.Unmarshal(out, &lsResp); err != nil {
		return false, false
	}
	want := make(map[string]bool, len(labels))
	for _, l := range labels {
		want[l] = true
	}
	for _, s := range lsResp.Sessions {
		if want[s.Label] {
			return true, true
		}
	}
	return false, true
}

func (c *Controller) ListAllPanes() []PaneInfo {
	var result []PaneInfo
	out, err := c.run("ls", "--json")
	if err != nil {
		return result
	}
	var lsResp struct {
		Sessions []liveSession `json:"sessions"`
	}
	if err := json.Unmarshal(out, &lsResp); err != nil {
		return result
	}
	for _, s := range lsResp.Sessions {
		bout, err := c.run("block", "ls", "-s", s.SessionID, "--json")
		if err != nil {
			continue
		}
		var bResp struct {
			Blocks []liveBlock `json:"blocks"`
		}
		if err := json.Unmarshal(bout, &bResp); err != nil {
			continue
		}
		for _, b := range bResp.Blocks {
			snip, _ := c.CapturePane(s.SessionID, b.BlockID)
			result = append(result, PaneInfo{
				SessionID:    s.SessionID,
				SessionLabel: s.Label,
				BlockID:      b.BlockID,
				Label:        b.Label,
				Snippet:      snip,
			})
		}
	}
	return result
}
