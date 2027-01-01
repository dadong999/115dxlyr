package catalog

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// PassEvent567 is the generic CN battle pass ("普通战令", event 2763).
// Its schedule/rewards come from live/event/chn/routine_event/passeventsystem/
// chn_passeventfirst.ctp, exported once to catalogs/cn-permanent.
type PassEventMission567 struct {
	ID     int    `json:"id"`
	Goal   int    `json:"goal"`
	Exp    int    `json:"exp"`
	Type   int    `json:"type"`
	Title  string `json:"title"`
	Weekly bool   `json:"weekly"`
}

type PassEventReward567 struct {
	Level int    `json:"level"`
	Tier  int    `json:"tier"`
	Item  uint32 `json:"item"`
	Count uint32 `json:"count"`
}

type PassEvent567 struct {
	Event           int    `json:"event"`
	SeasonStart     string `json:"seasonStart"`
	SeasonEnd       string `json:"seasonEnd"`
	Certificate     uint32 `json:"certificate"`
	Title           string `json:"title"`
	FreeMailTitle   string `json:"freeMailTitle"`
	PaidMailTitle   string `json:"paidMailTitle"`
	Missions        []PassEventMission567 `json:"missions"`
	DailyMissions   []int                 `json:"dailyMissions"`
	RepeatMissions  []int                 `json:"repeatMissions"`
	WeeklyCaps      []int                 `json:"weeklyCaps"`
	LevelExp        []int                 `json:"levelExp"`
	Rewards         []PassEventReward567  `json:"rewards"`
	start, end      time.Time
	missionByID     map[int]*PassEventMission567
	rewardByLevel   map[[2]int]PassEventReward567
}

func LoadPassEvent567(path string) (*PassEvent567, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var p PassEvent567
	if err = json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("pass event 567: %w", err)
	}
	if p.Event == 0 || len(p.LevelExp) < 2 || len(p.LevelExp) > 64 || len(p.DailyMissions)%4 != 0 || len(p.RepeatMissions)%8 != 0 {
		return nil, fmt.Errorf("pass event 567: invalid schedule")
	}
	loc := time.FixedZone("CST", 8*3600)
	if p.start, err = time.ParseInLocation("2006-01-02 15:04:05", p.SeasonStart, loc); err != nil {
		return nil, fmt.Errorf("pass event 567 start: %w", err)
	}
	if p.end, err = time.ParseInLocation("2006-01-02 15:04:05", p.SeasonEnd, loc); err != nil {
		return nil, fmt.Errorf("pass event 567 end: %w", err)
	}
	if len(p.WeeklyCaps) == 0 || p.start.IsZero() || !p.end.After(p.start) {
		return nil, fmt.Errorf("pass event 567: invalid period or caps")
	}
	p.missionByID = make(map[int]*PassEventMission567, len(p.Missions))
	for i := range p.Missions {
		if _, dup := p.missionByID[p.Missions[i].ID]; dup {
			return nil, fmt.Errorf("pass event 567: duplicate mission %d", p.Missions[i].ID)
		}
		p.missionByID[p.Missions[i].ID] = &p.Missions[i]
	}
	p.rewardByLevel = make(map[[2]int]PassEventReward567, len(p.Rewards))
	for _, r := range p.Rewards {
		if r.Level < 1 || r.Level > p.MaximumLevel() || r.Tier < 0 || r.Tier > 1 {
			return nil, fmt.Errorf("pass event 567: invalid reward level %d tier %d", r.Level, r.Tier)
		}
		key := [2]int{r.Level, r.Tier}
		if _, dup := p.rewardByLevel[key]; dup {
			return nil, fmt.Errorf("pass event 567: duplicate reward %v", key)
		}
		p.rewardByLevel[key] = r
	}
	return &p, nil
}

func (p *PassEvent567) MaximumLevel() int { return len(p.LevelExp) }

func (p *PassEvent567) MaximumExp() int64 {
	var sum int64
	for i := 0; i+1 < len(p.LevelExp); i++ {
		sum += int64(p.LevelExp[i])
	}
	return sum
}

func (p *PassEvent567) Mission(id int) *PassEventMission567 { return p.missionByID[id] }

func (p *PassEvent567) RewardFor(level, tier int) (PassEventReward567, bool) {
	r, ok := p.rewardByLevel[[2]int{level, tier}]
	return r, ok
}

// DayIndex mirrors PvfPassEvent.DayIndex; negative means outside the season.
func (p *PassEvent567) DayIndex(now time.Time) int {
	if now.Before(p.start) || !now.Before(p.end) {
		return -1
	}
	return int(now.Sub(p.start) / (24 * time.Hour))
}

// EffectiveDay keeps the permanent-items local server cycling through the
// whole daily schedule once the real season has ended.
func (p *PassEvent567) EffectiveDay(now time.Time) int {
	day := p.DayIndex(now)
	if day < 0 && !now.Before(p.start) && len(p.DailyMissions) >= 4 {
		days := len(p.DailyMissions) / 4
		day = int(now.Sub(p.start)/(24*time.Hour)) % days
	}
	return day
}

func (p *PassEvent567) DailyFor(day int) []int {
	if day < 0 || (day+1)*4 > len(p.DailyMissions) {
		return nil
	}
	out := make([]int, 0, 4)
	for _, id := range p.DailyMissions[day*4 : day*4+4] {
		if id != 0 {
			out = append(out, id)
		}
	}
	return out
}

func (p *PassEvent567) RepeatFor(week int) []int {
	if week < 0 || (week+1)*8 > len(p.RepeatMissions) {
		return nil
	}
	out := make([]int, 0, 8)
	for _, id := range p.RepeatMissions[week*8 : week*8+8] {
		if id != 0 {
			out = append(out, id)
		}
	}
	return out
}

func (p *PassEvent567) CapFor(week int) int64 {
	if len(p.WeeklyCaps) == 0 {
		return 1<<62 - 1
	}
	if week < 0 {
		week = 0
	}
	if week >= len(p.WeeklyCaps) {
		week = len(p.WeeklyCaps) - 1
	}
	return int64(p.WeeklyCaps[week])
}

// LevelOf returns the current level and in-level experience.
func (p *PassEvent567) LevelOf(total int64) (int, int64) {
	max := p.MaximumLevel()
	level := 1
	for level < max && p.LevelExp[level-1] > 0 && total >= int64(p.LevelExp[level-1]) {
		total -= int64(p.LevelExp[level-1])
		level++
	}
	if level == max {
		return level, 0
	}
	return level, total
}
