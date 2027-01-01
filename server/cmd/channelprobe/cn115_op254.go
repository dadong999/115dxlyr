package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
)

func init() { registerCn115Proto(254, cn115Mood) }

// cn115Mood mirrors Cn110MoodHandler (C254). The request frame is 29 bytes
// (13-byte header + 16-byte body); the body carries the selected mood as a u16
// and must be zero everywhere else. Replies: [1, lo, hi] on success,
// [0, 3, 0] when the mood is not selectable, [0, 1, 0] for a malformed body.
func cn115Mood(env compatOpEnv) error {
	if len(env.raw) != 29 || env.role == nil {
		return nil
	}
	body := env.plain
	if len(body) != 16 {
		return env.send(1, 254, []byte{0, 1, 0})
	}
	for _, b := range body[2:] {
		if b != 0 {
			return env.send(1, 254, []byte{0, 1, 0})
		}
	}
	selected := binary.LittleEndian.Uint16(body)
	if !cn115MoodSelect(env, selected) {
		env.log("cn115_mood_rejected", map[string]any{"mood": selected})
		return env.send(1, 254, []byte{0, 3, 0})
	}
	env.log("cn115_mood_selected", map[string]any{"mood": selected})
	return env.send(1, 254, []byte{1, byte(selected), byte(selected >> 8)})
}

// cn115MoodSelect mirrors Cn110MoodStore.Select (含 MaxMood=47 放行): mood 0 清除选择,
// 1..47 都可直接选(10..47 为特殊心情,登录第 5 页已全部报告为已解锁),
// 超过 47 的才需要账号解锁记录。
func cn115MoodSelect(env compatOpEnv, mood uint16) bool {
	if env.store == nil {
		return false
	}
	if mood > cn115MoodMax {
		unlocked := map[uint16]bool{}
		env.load("mood.unlocked", &unlocked)
		if !unlocked[mood] {
			return false
		}
	}
	value := make([]byte, 2)
	binary.LittleEndian.PutUint16(value, mood)
	return env.store.CompatWrite(context.Background(), env.roleID(), "mood.selected", value) == nil
}

// cn115MoodUnlocked adds an account mood unlock, mirroring
// Cn110MoodStore.Unlock, so item grants can widen the selectable range.
func cn115MoodUnlocked(env compatOpEnv, mood uint16) error {
	if env.store == nil || mood == 0 {
		return nil
	}
	unlocked := map[uint16]bool{}
	env.load("mood.unlocked", &unlocked)
	unlocked[mood] = true
	raw, err := json.Marshal(unlocked)
	if err != nil {
		return err
	}
	return env.store.CompatWrite(context.Background(), env.roleID(), "mood.unlocked", raw)
}
