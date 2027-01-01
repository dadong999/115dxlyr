package characters

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"dnflocal/internal/catalog"
)

type PassPlan567 struct {
	catalog.CharacterPass567
	assets [2][40]MailAttachment
}

func NewPassPlan567(def catalog.CharacterPass567, tickets *catalog.UpgradeTicketCatalog) (*PassPlan567, error) {
	p := &PassPlan567{CharacterPass567: def}
	if tickets == nil || (p.ID != 802 && p.ID != 2698) || len(p.Daily) != 4 || len(p.Weekly) != 6 {
		return nil, errors.New("invalid pass plan")
	}
	for tier, track := range p.Rewards {
		for i, x := range track {
			it, ok := tickets.StackableDef(x.Template)
			m := MailAttachment{Template: x.Template, Count: x.Count, Kind: it.Kind, StackLimit: catalog.EffectiveStackLimit(it.StackLimit)}
			if !ok || !it.Stackable || !(CNMail{Attachment: m}).Supported() {
				return nil, fmt.Errorf("unsupported pass reward %d/%d: %d %s", tier, i+1, x.Template, it.Kind)
			}
			p.assets[tier][i] = m
		}
	}
	return p, nil
}

type PassState567 struct {
	Role                 int64
	Exp                  uint32
	Day, Week, LastVisit int64
	Daily                [4]uint32
	Weekly               [6]uint32
	Premium              bool
	Claimed              [2]uint64
}

func (p *PassPlan567) Level(x PassState567) int {
	n := 1
	for n < len(p.LevelExp) && x.Exp >= p.LevelExp[n] {
		n++
	}
	return n
}

type PassAction567 struct {
	At       time.Time
	Bind     bool
	Activate bool
	Claim    bool
	Level    int  // zero means all unlocked levels
	Through  bool // claim all eligible stages up to Level, not only that stage
	Track    int  // 0 free, 1 premium, -1 both
	Visit    bool
	Key      string
	Gains    map[string]uint32
}
type PassResult567 struct {
	PassState567
	Eligible bool
	Owner    string
	Sent     int
}

var ErrPassRole567 = errors.New("请使用符合职业要求的角色绑定通行券")
var ErrPassUnbound567 = errors.New("通行券尚未指定角色，请先主动绑定符合活动要求的职业角色")
var ErrPassBound567 = errors.New("请使用已绑定的角色操作，指定后不可重新绑定")
var ErrPassClaim567 = errors.New("通行券等级未达到要求或尚未开通尊享")

func (s *Store) OpenPass567(ctx context.Context) error {
	if err := s.OpenMail(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS pass_567(account TEXT NOT NULL,event INTEGER NOT NULL,state TEXT NOT NULL,PRIMARY KEY(account,event));
 CREATE TABLE IF NOT EXISTS pass_actions_567(account TEXT NOT NULL,event INTEGER NOT NULL,role INTEGER NOT NULL,action TEXT NOT NULL,PRIMARY KEY(account,event,role,action)); CREATE TABLE IF NOT EXISTS pass_action_payload567(account TEXT NOT NULL,event INTEGER NOT NULL,role INTEGER NOT NULL,action TEXT NOT NULL,payload BLOB NOT NULL,PRIMARY KEY(account,event,role,action))`)
	return err
}

// Day zero is Thursday in China. Match the local 06:00 reset. All rows
// supplied in each mission pool are available in the local command view.
func (p *PassPlan567) advance(st *PassState567, a PassAction567) error {
	day := (a.At.Unix() + 7200) / 86400
	if day < st.Day {
		return errors.New("stale character pass clock")
	}
	if day != st.Day {
		st.Day = day
		st.Daily = [4]uint32{}
	}
	if day/7 != st.Week {
		st.Week = day / 7
		st.Weekly = [6]uint32{}
	}
	visit := a.Visit && day != st.LastVisit
	if visit {
		st.LastVisit = day
	}
	apply := func(rows []catalog.PassMission567, progress []uint32) {
		for i, m := range rows {
			if progress[i] >= m.Goal {
				continue
			}
			n := a.Gains[m.Kind]
			if m.Kind == "Attendance" {
				n = 0
				if visit {
					n = 1
				}
			}
			progress[i] += min(n, m.Goal-progress[i])
			if progress[i] == m.Goal {
				st.Exp = min(p.LevelExp[39], st.Exp+m.Exp)
			}
		}
	}
	apply(p.Daily, st.Daily[:])
	apply(p.Weekly, st.Weekly[:])
	return nil
}

// The caller supplies a server-validated plan and committed gameplay deltas.
// No client counter, item number or recipient enters the award transaction.
func (s *Store) ApplyPass567(ctx context.Context, role int64, p *PassPlan567, a PassAction567) (PassResult567, error) {
	var out PassResult567
	if p == nil || role <= 0 || a.At.IsZero() || a.Level < 0 || a.Level > 40 || a.Track < -1 || a.Track > 1 || (len(a.Gains) > 0 && a.Key == "") {
		return out, errors.New("invalid pass request")
	}
	if a.Through && !a.Claim || len(a.Gains) > 0 && (a.Bind || a.Activate || a.Claim || a.Visit) || (a.Claim && (a.Bind || a.Activate)) {
		return out, errors.New("mixed pass actions refused")
	}
	if a.Key != "" && len(a.Key) > 240 {
		return out, errors.New("invalid pass receipt key")
	}
	for kind, n := range a.Gains {
		known := false
		for _, row := range p.Daily {
			known = known || row.Kind == kind
		}
		for _, row := range p.Weekly {
			known = known || row.Kind == kind
		}
		if !known || kind == "Attendance" || n == 0 {
			return out, errors.New("invalid pass gain")
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var account, name string
	var job, level uint32
	var options []byte
	if err = tx.QueryRowContext(ctx, "SELECT account,name,profession,options,level FROM characters WHERE id=? AND account='local-stage1'", role).Scan(&account, &name, &job, &options, &level); err != nil {
		return out, err
	}
	out.Eligible = job == p.Job && uint32(CreationGrowth(options)) == p.Growth && level >= p.MinLevel
	var raw string
	if err = tx.QueryRowContext(ctx, `INSERT INTO pass_567(account,event,state) VALUES(?,?,'{}') ON CONFLICT(account,event) DO UPDATE SET state=state RETURNING state`, account, p.ID).Scan(&raw); err != nil {
		return out, err
	}
	st := &out.PassState567
	if err = json.Unmarshal([]byte(raw), st); err != nil {
		return out, err
	}
	if st.Exp > p.LevelExp[39] || st.Claimed[0]>>40 != 0 || st.Claimed[1]>>40 != 0 || (!st.Premium && st.Claimed[1] != 0) {
		return out, errors.New("invalid persisted pass state")
	}
	for i, row := range p.Daily {
		if st.Daily[i] > row.Goal {
			return out, errors.New("invalid persisted daily progress")
		}
	}
	for i, row := range p.Weekly {
		if st.Weekly[i] > row.Goal {
			return out, errors.New("invalid persisted weekly progress")
		}
	}
	unlocked := p.Level(*st)
	if st.Claimed[0]>>unlocked != 0 || st.Claimed[1]>>unlocked != 0 {
		return out, errors.New("pass receipt above unlocked level")
	}
	if a.Activate && !out.Eligible {
		return out, ErrPassRole567
	}
	if (a.Activate || a.Claim) && st.Role == 0 {
		return out, ErrPassUnbound567
	}
	if a.Activate && (a.Bind || st.Role != role) {
		return out, ErrPassBound567
	}
	if a.Bind && st.Role != role {
		if !out.Eligible {
			return out, ErrPassRole567
		}
		// Current CN confirmation forbids reassignment; do not let chat bypass it.
		if st.Role != 0 {
			return out, ErrPassBound567
		}
		st.Role = role
		a.Visit = true
	}
	if st.Role != role || !out.Eligible {
		if a.Claim || a.Activate {
			return out, ErrPassBound567
		}
		if st.Role != 0 {
			if err = tx.QueryRowContext(ctx, "SELECT coalesce((SELECT name FROM characters WHERE id=? AND account=?),'已删除角色')", st.Role, account).Scan(&out.Owner); err != nil {
				return out, err
			}
		}
		return out, nil
	}
	out.Owner = name
	if a.Activate {
		st.Premium = true
	}
	if len(a.Gains) > 0 {
		payload, e := json.Marshal(a.Gains)
		if e != nil {
			return out, e
		}
		var prior []byte
		e = tx.QueryRowContext(ctx, "SELECT payload FROM pass_action_payload567 WHERE account=? AND event=? AND role=? AND action=?", account, p.ID, role, a.Key).Scan(&prior)
		if e == nil {
			if !bytes.Equal(prior, payload) {
				return out, errors.New("pass replay payload conflict")
			}
			return out, nil
		}
		if e != sql.ErrNoRows {
			return out, e
		}
		res, e := tx.ExecContext(ctx, "INSERT INTO pass_actions_567(account,event,role,action) VALUES(?,?,?,?) ON CONFLICT DO NOTHING", account, p.ID, role, a.Key)
		if e != nil {
			return out, e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return out, e
		}
		if n == 0 {
			return out, nil
		} // old receipt, no duplicate gain
		if _, e = tx.ExecContext(ctx, "INSERT INTO pass_action_payload567 VALUES(?,?,?,?,?)", account, p.ID, role, a.Key, payload); e != nil {
			return out, e
		}
	}
	if err = p.advance(st, a); err != nil {
		return out, err
	}
	if a.Claim {
		lv := p.Level(*st)
		if !a.Through && a.Level > lv || a.Track == 1 && !st.Premium {
			return out, ErrPassClaim567
		}
		var gifts []attendanceItem
		for tier := 0; tier < 2; tier++ {
			if tier == 1 && !st.Premium || a.Track >= 0 && tier != a.Track {
				continue
			}
			for i := 0; i < lv; i++ {
				bit := uint64(1) << i
				if a.Level != 0 && ((!a.Through && a.Level != i+1) || (a.Through && i+1 > a.Level)) || st.Claimed[tier]&bit != 0 {
					continue
				}
				gifts = append(gifts, attendanceItem{asset: p.assets[tier][i]})
				st.Claimed[tier] |= bit
			}
		}
		if len(gifts) > 0 {
			var delivery LocalAttendanceResult
			delivery.Through = a.At.Unix()
			claim := attendanceClaim{key: fmt.Sprintf("pass567:%d:%x:%x", p.ID, st.Claimed[0], st.Claimed[1]), title: p.Name + "通行券", items: gifts}
			if err = delivery.deliver(ctx, tx, role, account, claim); err != nil {
				return out, err
			}
			out.Sent = len(gifts)
		}
	}
	data, err := json.Marshal(st)
	if err != nil {
		return out, err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE pass_567 SET state=? WHERE account=? AND event=?", string(data), account, p.ID); err != nil {
		return out, err
	}
	return out, tx.Commit()
}
