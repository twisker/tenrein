package account

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAccountStoreAndQuotaRanking(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TENREIN_HOME", home)
	s, err := Open(filepath.Join(home, "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	p1, err := s.Add("claude", "work", "CLAUDE_CONFIG_DIR")
	if err != nil {
		t.Fatal(err)
	}
	if p1.Env["CLAUDE_CONFIG_DIR"] != p1.Dir {
		t.Fatalf("env = %v", p1.Env)
	}
	if _, err := os.Stat(p1.Dir); err != nil {
		t.Fatal("profile dir not created")
	}
	if _, err := s.Add("claude", "personal", "CLAUDE_CONFIG_DIR"); err != nil {
		t.Fatal(err)
	}

	// Mark "work" as quota-blocked; "personal" should sort first & be recommended.
	s.RecordQuotaBlock("claude", "work", "3pm")
	list := s.List("claude")
	if len(list) != 2 || list[0].Name != "personal" || !list[0].Available || list[1].Name != "work" || list[1].Available || list[1].ResetAt != "3pm" {
		t.Fatalf("ranked list = %+v", list)
	}
	rec, ok := s.Recommend("claude", "work")
	if !ok || rec.Name != "personal" {
		t.Fatalf("recommend = %+v, %v", rec, ok)
	}

	// Re-open from disk and remove.
	s2, err := Open(filepath.Join(home, "accounts.json"))
	if err != nil || len(s2.List("claude")) != 2 {
		t.Fatalf("reload: %v", err)
	}
	if err := s2.Remove("claude", "work", true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p1.Dir); !os.IsNotExist(err) {
		t.Fatal("purgeDir did not delete profile dir")
	}
}
