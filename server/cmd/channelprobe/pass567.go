package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"dnflocal/internal/characters"
	"dnflocal/internal/gamewire"
)

func (s *activitySession) passGain567(key string, gains map[string]uint32) {
	if s.eligiblePass567 == nil || len(gains) == 0 {
		return
	}
	st, err := s.store.ApplyPass567(context.Background(), s.role, s.eligiblePass567, characters.PassAction567{At: time.Now(), Key: key, Gains: gains})
	s.report("pass-progress", err)
	if err == nil && st.Role == s.role && st.Eligible {
		s.report("pass-progress-profile", syncNativeCharacterPassBound567(s.store, s.eligiblePass567, s.send, s.log))
	}
}
func (s *activitySession) notice567(msg string) error {
	b, err := gamewire.SystemNotice(uint16(s.role), msg)
	if err != nil {
		return err
	}
	return s.send(0, 12, b)
}
func (s *activitySession) passChat567(text string, now time.Time) (bool, error) {
	fields := strings.Fields(strings.TrimPrefix(text, "/"))
	if len(fields) == 0 || len(s.passes567) == 0 {
		return false, nil
	}
	var p *characters.PassPlan567
	switch fields[0] {
	case "通行券", "通行证":
		p = s.eligiblePass567
	case "破浪者通行券", "破浪者通行证":
		p = s.passes567[802]
	case "女蓝拳使者通行券", "女蓝拳通行券", "女蓝拳使者通行证":
		p = s.passes567[2698]
	default:
		return false, nil
	}
	if p == nil {
		return true, s.notice567("破浪者、女蓝拳使者各有独立通行券，请切换到对应职业。可输入「破浪者通行券」或「女蓝拳通行券」查看。")
	}
	return true, s.passCommand567(p, fields[1:], now)
}
func (s *activitySession) passCommand567(p *characters.PassPlan567, args []string, now time.Time) error {
	a := characters.PassAction567{At: now, Track: -1, Visit: true}
	const help = "输入「通行券 绑定」「通行券 免费开通」「通行券 任务」「通行券 领取 1」或「通行券 全领」。"
	switch strings.Join(args, " ") {
	case "", "任务", "进度":
	case "绑定":
		a.Bind = true
	case "免费开通", "开通尊享":
		a.Activate = true
	case "全领", "全部领取", "领取":
		a.Claim = true
	default:
		if len(args) != 2 {
			return s.notice567(help)
		}
		switch args[0] {
		case "领取", "免费", "高级":
		case "领取至", "免费至", "高级至":
			a.Through = true
		default:
			return s.notice567(help)
		}
		lv, err := strconv.Atoi(args[1])
		if err != nil || lv < 1 || lv > 40 {
			return s.notice567(help)
		}
		a.Claim, a.Level = true, lv
		if args[0] == "免费" || args[0] == "免费至" {
			a.Track = 0
		} else if args[0] == "尊享" {
			a.Track = 1
		}
	}
	st, err := s.store.ApplyPass567(context.Background(), s.role, p, a)
	if err != nil {
		switch {
		case errors.Is(err, characters.ErrPassUnbound567), errors.Is(err, characters.ErrPassBound567), errors.Is(err, characters.ErrPassRole567), errors.Is(err, characters.ErrPassClaim567):
			return s.notice567(err.Error())
		case errors.Is(err, characters.ErrCNMailCapacity):
			return s.notice567("邮箱已满，清理后可重新领取。")
		default:
			s.report("pass-command", err)
			return s.notice567("操作未完成，未改变通行券状态。")
		}
	}
	if st.Role == 0 {
		return s.notice567(p.Name + "通行券尚未绑定。请用对应职业在普通聊天输入「通行券 绑定」主动指定角色，之后才能输入「通行券 免费开通」开通尊享。")
	}
	if st.Role != s.role || !st.Eligible {
		return s.notice567(fmt.Sprintf("%s通行券已绑定「%s」，请使用对应职业。指定后不可重新绑定。", p.Name, st.Owner))
	}
	if s.log != nil {
		s.log(map[string]any{"kind": "pass_command", "activity": p.ID, "role": s.role, "level": p.Level(st.PassState567), "premium": st.Premium, "mailed": st.Sent})
	}
	if err := syncNativeCharacterPassBound567(s.store, p, s.send, s.log); err != nil {
		return err
	}
	if a.Claim {
		if st.Sent == 0 {
			return s.notice567("当前没有未领取的已解锁奖励，请检查邮件或查看「通行券 任务」。")
		}
		return s.notice567(fmt.Sprintf("%s通行券奖励已寄给「%s」，共%d封，请查收。", p.Name, st.Owner, st.Sent))
	}
	tier := "免费"
	if st.Premium {
		tier = "尊享"
	}
	if len(args) == 1 && args[0] == "任务" {
		labels := map[string]string{"Attendance": "登录", "DungeonClear_ProperLevel": "推荐图", "Use_Fatigue": "疲劳", "ClearEndkeeperOfOrder": "终末", "Equipment_Disjoint": "分解", "Kill_Monster": "杀怪", "Kill_BossMonster": "领主", "UseSkill_Cube": "无色技能"}
		for j, list := range [][]uint32{st.Daily[:], st.Weekly[:]} {
			msg, defs := "每日", p.Daily
			if j == 1 {
				msg, defs = "每周", p.Weekly
			}
			for i, m := range defs {
				msg += fmt.Sprintf(" %s%d/%d(+%d)", labels[m.Kind], list[i], m.Goal, m.Exp)
			}
			if err := s.notice567(msg); err != nil {
				return err
			}
		}
		return nil
	}
	return s.notice567(fmt.Sprintf("%s通行券 · %s · %d/40级 · 累计%d经验。%s", p.Name, tier, p.Level(st.PassState567), st.Exp, help))
}
