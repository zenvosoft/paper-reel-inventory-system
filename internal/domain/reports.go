package domain

import (
	"sort"
	"time"

	"zenvosoft.com/paper-reel-inventory-system/internal/platform/store"
)

// StockRow is the stock of one grade and width.
type StockRow struct {
	Grade    Grade
	Width    int64
	Full     int
	Part     int
	FullKg   float64
	PartKg   float64
	StubKg   float64 // rests too small to mount, not part of the usable stock
	Reserved float64 // kg reserved for jobs or on a machine
	HoldKg   float64
	Value    float64
}

// Kg is the usable stock, reserved reels included.
func (r StockRow) Kg() float64 { return r.FullKg + r.PartKg }

// Metres is the length of the usable stock.
func (r StockRow) Metres() float64 { return Metres(r.Kg(), r.Grade.GSM, r.Width) }

// GradeStock adds the widths of a grade up.
type GradeStock struct {
	Grade   Grade
	Widths  []StockRow
	Kg      float64
	Free    float64
	StubKg  float64
	PerDay  float64 // kg used on an average calendar day of the last 30 days
	Low     bool
	Value   float64
	Reels   int
	PartPct float64 // share of part used reels in the usable weight
}

// Days is how long the free stock lasts at the average use.
func (g GradeStock) Days() float64 {
	if g.PerDay <= 0 {
		return 0
	}
	return g.Free / g.PerDay
}

// Stock sums the stock up by grade and width.
func (s *Service) Stock() (out []GradeStock, err error) {
	err = s.db.View(func(tx *store.Tx) error { out = s.stock(tx); return nil })
	return out, err
}

func (s *Service) stock(tx *store.Tx) []GradeStock {
	since := time.Now().AddDate(0, 0, -30)
	used := map[int64]float64{}
	for _, m := range s.moves.List(tx, func(m Move) bool { return m.Kind == MoveUsed && m.CreatedAt.After(since) }) {
		used[m.GradeID] -= m.Kg
	}
	all := s.rows(tx, func(r Reel) bool { return r.Here() })
	out := []GradeStock{}
	for _, g := range s.grades.List(tx, nil) {
		x := GradeStock{Grade: g, PerDay: used[g.ID] / 30}
		at := map[int64]int{}
		part := 0.0
		for _, r := range all {
			if r.GradeID != g.ID {
				continue
			}
			i, found := at[r.Width]
			if !found {
				i = len(x.Widths)
				at[r.Width] = i
				x.Widths = append(x.Widths, StockRow{Grade: g, Width: r.Width})
			}
			w := &x.Widths[i]
			w.Value += r.Value()
			x.Value += r.Value()
			x.Reels++
			switch {
			case r.Status == OnHold:
				w.HoldKg += r.Net
				continue
			case r.Stub:
				w.StubKg += r.Net
				x.StubKg += r.Net
				continue
			case r.Used:
				w.Part++
				w.PartKg += r.Net
				part += r.Net
			default:
				w.Full++
				w.FullKg += r.Net
			}
			x.Kg += r.Net
			if r.JobID != 0 || r.Status == Mounted {
				w.Reserved += r.Net
			} else {
				x.Free += r.Net
			}
		}
		if x.Kg > 0 {
			x.PartPct = part / x.Kg * 100
		}
		x.Low = g.Active && g.MinKg > 0 && x.Free < g.MinKg
		if x.Reels == 0 && !g.Active {
			continue
		}
		sort.Slice(x.Widths, func(a, b int) bool { return x.Widths[a].Width < x.Widths[b].Width })
		out = append(out, x)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Grade.Code < out[b].Grade.Code })
	return out
}

// UseRow is the paper used in a period by a grade, machine or job.
type UseRow struct {
	Key      string
	Runs     int
	Kg       float64
	Stripped float64
	Metres   float64
	Counted  float64 // kg used in runs with a counter reading
	Expected float64 // kg that these metres should weigh
	Odd      int     // runs outside the limit
}

// StripPct is removed layers as percent of all paper taken off the reels.
func (r UseRow) StripPct() float64 {
	if r.Kg+r.Stripped <= 0 {
		return 0
	}
	return r.Stripped / (r.Kg + r.Stripped) * 100
}

// Variance is (used - expected) / expected x 100 for the runs with a counter.
func (r UseRow) Variance() float64 {
	if r.Expected <= 0 {
		return 0
	}
	return (r.Counted - r.Expected) / r.Expected * 100
}

func (r *UseRow) add(x RunRow) {
	r.Runs++
	r.Kg += x.UsedKg()
	r.Stripped += x.StripKg
	r.Metres += x.Metres
	if x.Expected > 0 && x.Method != ByMetres {
		r.Counted += x.UsedKg()
		r.Expected += x.Expected
	}
	if x.Odd() {
		r.Odd++
	}
}

// Usage sums up the runs that ended from from to before to. by is "grade",
// "machine" or "job".
func (s *Service) Usage(from, to time.Time, by string) (out []UseRow, total UseRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		at := map[string]int{}
		for _, x := range s.runRows(tx, func(r Run) bool { return !r.Open() && !r.EndedAt.Before(from) && r.EndedAt.Before(to) }) {
			key := x.Grade.Label()
			switch by {
			case "machine":
				key = x.Machine.Label()
			case "job":
				if key = x.Job.Number; key == "" {
					key = "No job"
				}
			}
			i, found := at[key]
			if !found {
				i = len(out)
				at[key] = i
				out = append(out, UseRow{Key: key})
			}
			out[i].add(x)
			total.add(x)
		}
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool { return out[a].Kg > out[b].Kg })
	return out, total, err
}

// MoveRow is a ledger line with its reel.
type MoveRow struct {
	Move
	Reel  Reel
	Grade Grade
}

// Ledger searches the weight ledger, newest first. to is exclusive.
func (s *Service) Ledger(q, kind string, from, to time.Time) (out []MoveRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		list := s.moves.List(tx, func(m Move) bool {
			return (kind == "" || m.Kind == kind) && (from.IsZero() || !m.CreatedAt.Before(from)) && (to.IsZero() || m.CreatedAt.Before(to))
		})
		for i := len(list) - 1; i >= 0; i-- {
			r := MoveRow{Move: list[i]}
			r.Reel, _ = s.reels.Get(tx, r.ReelID)
			r.Grade, _ = s.grades.Get(tx, r.GradeID)
			if has(r.Reel.Number()+" "+r.Reel.SupplierNo+" "+r.Grade.Code+" "+r.Note, q) {
				out = append(out, r)
			}
		}
		return nil
	})
	return out, err
}

// Dashboard is the overview.
type Dashboard struct {
	Settings  Settings
	Grades    []GradeStock
	Kg        float64
	Value     float64
	PartReels int
	PartKg    float64
	Stubs     []ReelRow
	Loose     int // reels that are not put away
	Holds     int
	Lost      []ReelRow
	Retest    int
	Jobs      []JobRow // open jobs that are not covered, by date
	Boards    []Board
	Odd       []RunRow // runs of the last 7 days outside the limit
	Open      []DeliveryRow
	Setup     bool // nothing was set up yet
}

// Tonnes is the usable stock in tonnes.
func (d Dashboard) Tonnes() float64 { return d.Kg / 1000 }

// Overview collects the dashboard.
func (s *Service) Overview() (d Dashboard, err error) {
	if d.Boards, err = s.Boards(); err != nil {
		return d, err
	}
	err = s.db.View(func(tx *store.Tx) error {
		d.Settings = s.config(tx)
		d.Grades = s.stock(tx)
		d.Setup = len(d.Grades) == 0
		for _, g := range d.Grades {
			d.Kg += g.Kg
			d.Value += g.Value
		}
		for _, r := range s.rows(tx, func(r Reel) bool { return r.Here() || r.Status == Missing }) {
			switch {
			case r.Status == Missing:
				d.Lost = append(d.Lost, r)
			case r.Status == OnHold:
				d.Holds++
			case r.Stub:
				d.Stubs = append(d.Stubs, r)
			case r.Status == InStock && r.Used:
				d.PartReels++
				d.PartKg += r.Net
			}
			if r.Retest {
				d.Retest++
			}
			if r.LocationID == 0 && (r.Status == InStock || r.Status == OnHold) {
				d.Loose++
			}
		}
		for _, j := range s.jobs.List(tx, func(j Job) bool { return j.Active() }) {
			if r := s.jobRow(tx, j); !r.Covered() {
				d.Jobs = append(d.Jobs, r)
			}
		}
		sort.SliceStable(d.Jobs, func(a, b int) bool { return d.Jobs[a].Due.Before(d.Jobs[b].Due) })
		since := time.Now().AddDate(0, 0, -7)
		for _, r := range s.runRows(tx, func(r Run) bool { return !r.Open() && r.EndedAt.After(since) }) {
			if r.Odd() {
				d.Odd = append(d.Odd, r)
			}
		}
		for _, x := range s.deliveries.List(tx, func(x Delivery) bool { return !x.Closed }) {
			d.Open = append(d.Open, s.deliveryRow(tx, x))
		}
		return nil
	})
	return d, err
}
