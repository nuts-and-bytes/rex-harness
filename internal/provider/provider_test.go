package provider

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/nuts-and-bytes/rex-harness/internal/model"
	"github.com/nuts-and-bytes/rex-harness/internal/store"
)

func TestProvidersLoadRealData(t *testing.T) {
	reg := DefaultRegistry()
	start := time.Now()
	convs, errs := reg.ListAll()
	elapsed := time.Since(start)
	if len(errs) > 0 {
		t.Fatalf("unexpected provider errors: %v", errs)
	}
	var agyCnt, cdxCnt int
	for _, c := range convs {
		if c.Agent == model.AgentAgy {
			agyCnt++
		} else if c.Agent == model.AgentCodex {
			cdxCnt++
		}
	}
	t.Logf("Loaded %d total conversations (agy=%d, codex=%d) in %v", len(convs), agyCnt, cdxCnt, elapsed)
	if agyCnt == 0 {
		t.Errorf("expected agy conversations > 0")
	}
	if cdxCnt == 0 {
		t.Errorf("expected codex conversations > 0")
	}
}

func TestStoreRoundTrip(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "hub.json")
	st := store.NewEmpty()
	fid := store.NewFolderID()
	st.Folders = append(st.Folders, model.Folder{ID: fid, Name: "测试项目", DefaultCwd: "~/test"})
	st.Assignments["agy:123"] = fid
	st.Aliases["agy:123"] = "自定义名称"
	st.Pinned["agy:123"] = true

	if err := store.Save(tmp, st); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	loaded, err := store.Load(tmp)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if len(loaded.Folders) != 1 || loaded.Folders[0].Name != "测试项目" {
		t.Fatalf("folder mismatch: %+v", loaded.Folders)
	}
	if loaded.Aliases["agy:123"] != "自定义名称" || !loaded.Pinned["agy:123"] {
		t.Fatalf("overlay mismatch: %+v", loaded)
	}
}
