package gamewire

// The old BlackDiamondCn115.Entity maps the byte after creature identity,
// at world suffix +41+name. The 567 guild/creature reader validates this
// same variable prefix. This changes only the validated actor projection.
func WithBlackDiamondActor567(body []byte, actor uint16, active bool) ([]byte, error) {
	at, e := GuildActorSuffix567(body, actor)
	if e != nil {
		return nil, e
	}
	nameAt, _, e := guildIdentityOffsets(body[at:])
	if e != nil {
		return nil, e
	}
	// guild name length at suffix+46+petNameLen; diamond at +41+petNameLen.
	out := append([]byte(nil), body...)
	v := byte(0)
	if active {
		v = 1
	}
	out[at+nameAt-5] = v
	return out, nil
}
