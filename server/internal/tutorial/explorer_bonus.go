package tutorial

import (
	"context"
	"fmt"
	"math"
	"time"
)

// The contract, guild and explorer rewards each apply to the original base,
// never to another bonus. Only 56.7.15 loads ExplorerRules.
func (s *Session) clearWithBenefits(ctx context.Context, base uint32) (uint32, error) {
	gain := s.Store.CombatXP(ctx, s.Role, uint64(base))
	ordinary := s.Normal && !s.Odyssey && !s.CinematicOnly && !s.Dungeon.NoExperience
	explorer := s.ExplorerRules != nil && s.Dungeon.QuestID == 0 && !s.Training && !s.Raid && s.Order == nil
	if base == 0 || !ordinary || (!explorer && s.GuildProgressRules == nil) {
		return uint32(min(gain, math.MaxUint32)), nil
	}
	current, err := s.Store.TotalExperience(ctx, s.Role)
	if err != nil {
		return 0, err
	}
	capXP := s.Gameplay.ExperienceForLevel(115)
	if current >= capXP {
		if explorer && capXP > 0 {
			return 0, nil
		}
		return uint32(min(gain, math.MaxUint32)), nil
	}
	guild, err := s.Store.GuildClearExperiencePercent(ctx, s.Role, s.GuildProgressRules, time.Now())
	if err != nil {
		return 0, err
	}
	gain += uint64(base) * uint64(guild) / 100
	if explorer {
		xp, err := s.Store.ExplorerBenefitExperience(ctx, s.Role)
		if err != nil {
			return 0, err
		}
		level, _, err := s.ExplorerRules.Project(xp)
		if err != nil {
			return 0, err
		}
		pct := s.ExplorerRules.ClearExperiencePercent(int(level))
		extra := math.Floor(float64(base) * pct / 100)
		if math.IsNaN(extra) || extra < 0 || extra > math.MaxUint32 {
			return 0, fmt.Errorf("invalid explorer bonus for level %d", level)
		}
		gain += uint64(extra)
	}
	if explorer || guild > 0 {
		gain = min(gain, capXP-current)
	}
	return uint32(min(gain, math.MaxUint32)), nil
}
