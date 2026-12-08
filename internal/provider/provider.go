package provider

import (
	"os"
	"path/filepath"
	"sync"

	"github.com/nuts-and-bytes/rex-harness/internal/model"
)

type Registry struct {
	providers []model.Provider
	byKind    map[model.AgentKind]model.Provider
}

func DefaultRegistry() *Registry {
	r := &Registry{
		byKind: make(map[model.AgentKind]model.Provider),
	}
	// Register first-class adapters (add NewClaude() here in the future).
	r.Register(NewAgy())
	r.Register(NewCodex())
	return r
}

func (r *Registry) Register(p model.Provider) {
	r.providers = append(r.providers, p)
	r.byKind[p.Kind()] = p
}

func (r *Registry) All() []model.Provider {
	return r.providers
}

func (r *Registry) Get(kind model.AgentKind) (model.Provider, bool) {
	p, ok := r.byKind[kind]
	return p, ok
}

// ListAll queries all available providers in parallel for fast startup.
func (r *Registry) ListAll() ([]model.Conversation, []error) {
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		out  []model.Conversation
		errs []error
	)
	for _, p := range r.providers {
		if !p.Available() {
			continue
		}
		wg.Add(1)
		go func(prov model.Provider) {
			defer wg.Done()
			items, err := prov.List()
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			out = append(out, items...)
		}(p)
	}
	wg.Wait()
	return out, errs
}

func resolveBin(name string) string {
	home, _ := os.UserHomeDir()
	candidates := []string{
		filepath.Join(home, ".local", "bin", name),
		filepath.Join("/opt/homebrew/bin", name),
		filepath.Join("/usr/local/bin", name),
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() && st.Mode()&0o111 != 0 {
			return c
		}
	}
	return name
}

func expandHome(p string) string {
	if p == "" {
		home, _ := os.UserHomeDir()
		return home
	}
	if p == "~" {
		home, _ := os.UserHomeDir()
		return home
	}
	if len(p) >= 2 && p[:2] == "~/" {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, p[2:])
	}
	return p
}
