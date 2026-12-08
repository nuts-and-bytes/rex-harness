package provider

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

type CodexProvider struct {
	bin    string
	dbPath string
}

func NewCodex() *CodexProvider {
	home, _ := os.UserHomeDir()
	return &CodexProvider{
		bin:    resolveBin("codex"),
		dbPath: filepath.Join(home, ".codex", "state_5.sqlite"),
	}
}

func (c *CodexProvider) Kind() model.AgentKind {
	return model.AgentCodex
}

func (c *CodexProvider) Available() bool {
	if _, err := os.Stat(c.dbPath); err == nil {
		return true
	}
	_, err := exec.LookPath(c.bin)
	return err == nil
}

type codexRow struct {
	ID        string  `json:"id"`
	Title     string  `json:"title"`
	Name      *string `json:"name"`
	Cwd       string  `json:"cwd"`
	CreatedAt int64   `json:"created_at"`
	UpdatedAt int64   `json:"updated_at"`
	Archived  int     `json:"archived"`
	IsPinned  int     `json:"is_pinned"`
	FirstMsg  string  `json:"first_msg"`
	Preview   string  `json:"preview"`
	Model     *string `json:"model"`
}

func cleanOneLine(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\t", " ")
	for strings.Contains(s, "  ") {
		s = strings.ReplaceAll(s, "  ", " ")
	}
	return strings.TrimSpace(s)
}

func (c *CodexProvider) List() ([]model.Conversation, error) {
	if _, err := os.Stat(c.dbPath); err != nil {
		return nil, nil
	}
	query := `PRAGMA query_only = ON; SELECT id, title, name, cwd, created_at, updated_at, archived, is_pinned, substr(first_user_message, 1, 200) as first_msg, substr(preview, 1, 200) as preview, model FROM threads ORDER BY updated_at DESC LIMIT 250;`
	cmd := exec.Command("/usr/bin/sqlite3", "-cmd", ".timeout 1500", "-json", c.dbPath, query)
	var out bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("sqlite3 codex query: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	raw := bytes.TrimSpace(out.Bytes())
	if len(raw) == 0 {
		return nil, nil
	}
	var rows []codexRow
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, fmt.Errorf("parse codex rows: %w", err)
	}

	res := make([]model.Conversation, 0, len(rows))
	for _, r := range rows {
		title := ""
		if r.Name != nil && strings.TrimSpace(*r.Name) != "" {
			title = cleanOneLine(*r.Name)
		} else if strings.TrimSpace(r.Title) != "" {
			title = cleanOneLine(r.Title)
		} else if strings.TrimSpace(r.FirstMsg) != "" {
			title = cleanOneLine(r.FirstMsg)
		}
		preview := cleanOneLine(r.Preview)
		if preview == "" {
			preview = cleanOneLine(r.FirstMsg)
		}
		modelName := ""
		if r.Model != nil {
			modelName = *r.Model
		}
		created := time.Unix(r.CreatedAt, 0)
		updated := time.Unix(r.UpdatedAt, 0)
		conv := model.Conversation{
			Key:       string(model.AgentCodex) + ":" + r.ID,
			Agent:     model.AgentCodex,
			ID:        r.ID,
			Title:     title,
			Cwd:       r.Cwd,
			Preview:   preview,
			CreatedAt: created,
			UpdatedAt: updated,
			Status:    "idle",
			Model:     modelName,
			Archived:  r.Archived != 0,
			Pinned:    r.IsPinned != 0,
		}
		EnrichNaming(&conv)
		res = append(res, conv)
	}
	return res, nil
}

func (c *CodexProvider) ResumeCommand(conv model.Conversation, fallbackCwd string) (string, []string) {
	cwd := conv.Cwd
	if cwd == "" {
		cwd = fallbackCwd
	}
	cwd = expandHome(cwd)
	return cwd, []string{c.bin, "resume", conv.ID}
}

func (c *CodexProvider) NewCommand(cwd string, initialTitle string) []string {
	return []string{c.bin}
}

func (c *CodexProvider) Archive(conv model.Conversation) error {
	cmd := exec.Command(c.bin, "archive", conv.ID)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("codex archive failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (c *CodexProvider) Unarchive(conv model.Conversation) error {
	cmd := exec.Command(c.bin, "unarchive", conv.ID)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("codex unarchive failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (c *CodexProvider) Delete(conv model.Conversation) error {
	cmd := exec.Command(c.bin, "delete", "--force", conv.ID)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("codex delete failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
