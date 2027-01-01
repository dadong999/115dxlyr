package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
	"dnflocal/internal/pvf"
)

// 用部署目录的真实 scripts-conquest.db / items.db 验证冒险团目录、图鉴表与
// 离线物品索引能一起加载,并确认概览/名单响应长度与 C# 日志一致。
func TestExplorerClubFromStagedCatalogs(t *testing.T) {
	cache := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	adventure := os.Getenv("DNF_TEST_ADVENTURE_JSON")
	if cache == "" || adventure == "" {
		t.Skip("requires staged 56.7.15 script cache and adventure-collection.json")
	}
	a, err := pvf.OpenScriptCache(cache)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	club, err := loadExplorerClub(a, adventure, a.Snapshot().Checksum, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer club.Close()
	ctx := context.Background()
	store, err := characters.Open(filepath.Join(t.TempDir(), "explorer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.OpenGameplay(ctx); err != nil {
		t.Fatal(err)
	}
	role, err := store.Create(ctx, "探险家", 0, make([]byte, 12))
	if err != nil {
		t.Fatal(err)
	}
	roles, err := store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 1, 2, 0, 0, 0, time.UTC)
	overview, err := club.Overview(ctx, store, role, roles, gamewire.ExplorerQuery{Character: uint16(role.ID), Mode: 0}, now, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(overview) != 8349 {
		t.Fatalf("empty-name overview length = %d, want 8349", len(overview))
	}
	roster, err := club.Roster(ctx, store, roles, gamewire.ExplorerQuery{Character: uint16(role.ID), Mode: 2}, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(roster) != 5534 {
		t.Fatalf("roster length = %d, want 5534", len(roster))
	}
	// 装备图鉴组 0 的登记物 100261068 必须能被图鉴目录解析。
	book := club.collection.Books[1]
	if canonical, ok := book.Resolve(100261068); !ok || canonical != 100261068 {
		t.Fatalf("resolve 100261068 = %d %v", canonical, ok)
	}
	// 抽查一个真实奖励物品能构建邮件附件。
	rewards, ok := club.bookRewards(1, 1)
	if !ok || len(rewards) != 1 || rewards[0].Template != 10348588 || rewards[0].Kind != "[waste]" {
		t.Fatalf("group 1 rewards = %+v ok=%v", rewards, ok)
	}
}
