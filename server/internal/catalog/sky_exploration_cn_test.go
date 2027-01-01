package catalog

import (
	"strings"
	"testing"
)

func TestImportSkyExplorationCatalogRealCache(t *testing.T) {
	a := openCompatCache(t)
	tickets, err := ImportUpgradeTicketCatalog(a)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := ImportSkyExplorationCatalog(a, tickets)
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			t.Skipf("current PVF has no sky exploration table: %v", err)
		}
		t.Fatal(err)
	}
	if len(cat.Routes) == 0 || cat.AccelReduceSeconds <= 0 || cat.AccelMaterialID == 0 || cat.AccelMaterialCount == 0 {
		t.Fatalf("invalid catalog %+v", cat)
	}
	for idx, r := range cat.Routes {
		if r.DurationSeconds <= 0 || len(r.RewardGroups) == 0 || r.RewardBoosterID == 0 {
			t.Fatalf("route %d invalid %+v", idx, r)
		}
		rewards := RollSkyRewards(r, nil)
		t.Logf("route=%d dur=%d free=%d need=%d x%d ticket=%d x%d booster=%d groups=%d roll=%v", r.Index, r.DurationSeconds, r.WeeklyFreeCount, r.NeedMaterialItemID, r.NeedMaterialCount, r.TicketItemID, r.TicketCount, r.RewardBoosterID, len(r.RewardGroups), rewards)
	}
	if SkyWeekKey(1798761600) == "" {
		t.Fatal("week key empty")
	}
}
