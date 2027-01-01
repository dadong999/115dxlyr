package catalog

import (
	"os"
	"testing"

	"dnflocal/internal/pvf"
)

func TestBuffSwapCatalogFromStagedCache(t *testing.T) {
	path := os.Getenv("DNF_TEST_SCRIPT_CACHE")
	if path == "" {
		t.Skip("requires staged 56.7.15 script cache")
	}
	a, err := pvf.OpenScriptCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	cat, err := ImportBuffSwapCatalog(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(cat.Branches) < 60 || len(cat.Locks) == 0 {
		t.Fatalf("branches=%d locks=%d", len(cat.Branches), len(cat.Locks))
	}
	// 召唤师(女法师第 2 转职):[skill] 里是一对 (81, 833),技能只取每对第一个 81,
	// 与存档里 81 级 10 的增益技能一致。
	if !cat.Supports("[mage]", 2, 81) || cat.Supports("[mage]", 2, 833) || cat.Supports("[mage]", 2, 9999) {
		t.Fatal("mage growth 2 branch mismatch")
	}
	if !cat.Supports("[mage]", 3, 306) || cat.Supports("[swordman]", 3, 306) {
		t.Fatal("mage growth 3 branch mismatch")
	}
	// 技能 0 表示清空,所有分支都接受。
	if !cat.Supports("[swordman]", 1, 0) {
		t.Fatal("skill 0 must be supported")
	}
	// 牧师第 1 转职的 [skill] 是两对 (45,836) (258,838),只取每对第一个。
	if !cat.Supports("[priest]", 1, 45) || !cat.Supports("[priest]", 1, 258) || cat.Supports("[priest]", 1, 836) {
		t.Fatal("priest pair parsing mismatch")
	}
	if !cat.Locked("[all]", -1, 0, 0, "[weapon avatar]") {
		t.Fatal("lock for [all] weapon avatar missing")
	}
	if !cat.Locked("[priest]", 1, 0, 45, "[weapon]") {
		t.Fatal("lock for priest skill 45 weapon missing")
	}
	if cat.Locked("[mage]", 2, 0, 81, "[weapon]") {
		t.Fatal("unexpected mage growth 2 weapon lock")
	}
	if job, ok := BuffSwapJobToken(3); !ok || job != "[mage]" {
		t.Fatalf("job token 3 = %q %v", job, ok)
	}
}
