package provider

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/nuts-and-bytes/rex-harness/internal/model"
)

type AgyProvider struct {
	bin string
}

func NewAgy() *AgyProvider {
	return &AgyProvider{bin: resolveBin("agy")}
}

func (a *AgyProvider) Kind() model.AgentKind {
	return model.AgentAgy
}

func (a *AgyProvider) Available() bool {
	_, err := exec.LookPath(a.bin)
	return err == nil
}

var agyRowRe = regexp.MustCompile(`^([0-9a-fA-F-]{36})\s+([0-9.]+\s+[KMG]?B)\s+(\d{4}-\d{2}-\d{2}\s+\d{2}:\d{2})\s+(\S+)\s+(.*)$`)

func (a *AgyProvider) List() ([]model.Conversation, error) {
	cmd := exec.Command(a.bin, "conversations", "list", "--limit", "0")
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &bytes.Buffer{}
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("agy conversations list: %w", err)
	}

	home, _ := os.UserHomeDir()
	loc := time.Local
	var res []model.Conversation
	for _, rawLine := range strings.Split(out.String(), "\n") {
		line := strings.TrimSpace(rawLine)
		m := agyRowRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		id := m[1]
		size := m[2]
		modStr := m[3]
		status := m[4]
		title := strings.TrimSpace(m[5])
		t, err := time.ParseInLocation("2006-01-02 15:04", modStr, loc)
		if err != nil {
			t = time.Now()
		}
		conv := model.Conversation{
			Key:       string(model.AgentAgy) + ":" + id,
			Agent:     model.AgentAgy,
			ID:        id,
			Title:     title,
			Cwd:       home,
			Preview:   title,
			CreatedAt: t,
			UpdatedAt: t,
			Status:    status,
			Size:      size,
		}
		EnrichNaming(&conv)
		res = append(res, conv)
	}
	return res, nil
}

func (a *AgyProvider) ResumeCommand(conv model.Conversation, fallbackCwd string) (string, []string) {
	cwd := fallbackCwd
	if cwd == "" {
		cwd = conv.Cwd
	}
	cwd = expandHome(cwd)
	return cwd, []string{a.bin, "--conversation", conv.ID}
}

func (a *AgyProvider) NewCommand(cwd string, initialTitle string) []string {
	return []string{a.bin}
}

func (a *AgyProvider) Archive(conv model.Conversation) error {
	return nil
}

func (a *AgyProvider) Unarchive(conv model.Conversation) error {
	return nil
}

func (a *AgyProvider) Delete(conv model.Conversation) error {
	cmd := exec.Command(a.bin, "conversations", "clean", "-y", conv.ID)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("agy delete failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
