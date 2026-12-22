package domain

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/paper-reel-inventory-system/internal/platform/audit"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/fault"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/store"
)

// ReelRow is a reel with its names and calculated numbers.
type ReelRow struct {
	Reel
	Grade    Grade
	Location Location
	Machine  Machine
	Job      Job
	Metres   float64
	Stub     bool // a rest too small to be mounted again
	Retest   bool // older than the grade allows without a check
}

// AgeDays is the time since the reel came in, in days.
func (r ReelRow) AgeDays() int { return int(time.Since(r.ReceivedAt).Hours() / 24) }

// Place says where the reel is.
func (r ReelRow) Place() string {
	switch {
	case r.Status == Mounted:
		return r.Machine.Code
	case !r.Here() && r.Status != Missing:
		return ""
	case r.LocationID == 0:
		return "Not put away"
	}
	return r.Location.Code
}

func (s *Service) row(tx *store.Tx, r Reel) ReelRow {
	x := ReelRow{Reel: r}
	x.Grade, _ = s.grades.Get(tx, r.GradeID)
	x.Location, _ = s.locations.Get(tx, r.LocationID)
	x.Machine, _ = s.machines.Get(tx, r.MachineID)
	x.Job, _ = s.jobs.Get(tx, r.JobID)
	x.Metres = Metres(r.Net, x.Grade.GSM, r.Width)
	x.Stub = r.Status == InStock && r.Used && r.Net < s.config(tx).StubKg
	since := r.ReceivedAt
	if r.CheckedAt.After(since) {
		since = r.CheckedAt
	}
	x.Retest = r.Here() && x.Grade.RetestDays > 0 && since.AddDate(0, 0, int(x.Grade.RetestDays)).Before(time.Now())
	return x
}

func (s *Service) rows(tx *store.Tx, keep func(Reel) bool) []ReelRow {
	list := s.reels.List(tx, keep)
	out := make([]ReelRow, 0, len(list))
	for _, r := range list {
		out = append(out, s.row(tx, r))
	}
	return out
}

// ReelFilter selects reels. State is "" (on site), "full", "part", "stub",
// "retest", "free" (can be reserved), "all" or one of the reel states.
type ReelFilter struct {
	Q        string
	State    string
	GradeID  int64
	Location int64
	MinWidth int64
	MaxWidth int64
}

// Reels searches reels by grade, width and age.
func (s *Service) Reels(f ReelFilter) (out []ReelRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		for _, r := range s.rows(tx, func(r Reel) bool {
			return (f.GradeID == 0 || r.GradeID == f.GradeID) && (f.Location == 0 || r.LocationID == f.Location) &&
				(f.MinWidth == 0 || r.Width >= f.MinWidth) && (f.MaxWidth == 0 || r.Width <= f.MaxWidth)
		}) {
			ok := false
			switch f.State {
			case "":
				ok = r.Here()
			case "all":
				ok = true
			case "full":
				ok = r.Status == InStock && !r.Used
			case "part":
				ok = r.Status == InStock && r.Used
			case "stub":
				ok = r.Stub
			case "retest":
				ok = r.Retest
			case "free":
				ok = r.Status == InStock && r.JobID == 0 && !r.Stub
			default:
				ok = r.Status == f.State
			}
			if ok && has(r.Number()+" "+r.SupplierNo+" "+r.Grade.Code+" "+r.Grade.Name+" "+r.Location.Code+" "+r.Job.Number, f.Q) {
				out = append(out, r)
			}
		}
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool {
		x, y := out[a], out[b]
		if x.Grade.Code != y.Grade.Code {
			return x.Grade.Code < y.Grade.Code
		}
		if x.Width != y.Width {
			return x.Width < y.Width
		}
		return x.ReceivedAt.Before(y.ReceivedAt)
	})
	return out, err
}

// RunRow is a stay on a machine with its names and the calculated weight.
type RunRow struct {
	Run
	Reel     Reel
	Grade    Grade
	Machine  Machine
	Job      Job
	Limit    float64
	Expected float64 // kg that the counted metres should weigh
}

// Variance is (used - expected) / expected x 100.
func (r RunRow) Variance() float64 {
	if r.Expected <= 0 {
		return 0
	}
	return (r.UsedKg() - r.Expected) / r.Expected * 100
}

// Odd reports whether used and calculated weight differ by more than the limit.
func (r RunRow) Odd() bool {
	return r.Expected > 0 && r.Method != ByMetres && (r.Variance() > r.Limit || r.Variance() < -r.Limit)
}

func (s *Service) runRows(tx *store.Tx, keep func(Run) bool) []RunRow {
	list := s.runs.List(tx, keep)
	limit := s.config(tx).VariancePc
	out := make([]RunRow, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		r := RunRow{Run: list[i], Limit: limit}
		r.Reel, _ = s.reels.Get(tx, r.ReelID)
		r.Grade, _ = s.grades.Get(tx, r.GradeID)
		r.Machine, _ = s.machines.Get(tx, r.MachineID)
		r.Job, _ = s.jobs.Get(tx, r.JobID)
		r.Expected = Kilograms(r.Metres, r.Grade.GSM, r.Reel.Width)
		out = append(out, r)
	}
	return out
}

// ReelView is everything on a reel's page.
type ReelView struct {
	ReelRow
	Delivery Delivery
	Supplier Supplier
	Children []ReelRow
	Runs     []RunRow
	Moves    []Move
	Checks   []Check
	History  []audit.Entry
}

// ReelByID returns a reel with its life story.
func (s *Service) ReelByID(id int64) (v ReelView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		r, err := s.reels.Get(tx, id)
		if err != nil {
			return err
		}
		v.ReelRow = s.row(tx, r)
		v.Delivery, _ = s.deliveries.Get(tx, r.DeliveryID)
		v.Supplier, _ = s.suppliers.Get(tx, v.Delivery.SupplierID)
		v.Children = s.rows(tx, func(x Reel) bool { return x.ParentID == id })
		v.Runs = s.runRows(tx, func(x Run) bool { return x.ReelID == id })
		v.Moves = s.moves.List(tx, func(m Move) bool { return m.ReelID == id })
		v.Checks = s.checks.List(tx, func(c Check) bool { return c.ReelID == id })
		v.History = s.audit.For(tx, "reel", id)
		return nil
	})
	return v, err
}

// find reads what a scanner or a person enters: our number, with or without the
// R and the zeros, or the supplier's number if only one reel on site has it.
func (s *Service) find(tx *store.Tx, text string) (Reel, error) {
	text = code(text)
	if n, err := strconv.ParseInt(strings.TrimPrefix(text, "R"), 10, 64); err == nil {
		if r, err := s.reels.Get(tx, n); err == nil && (strings.HasPrefix(text, "R") || r.SupplierNo != text) {
			return r, nil
		}
	}
	list := s.reels.List(tx, func(r Reel) bool { return r.SupplierNo == text && (r.Here() || r.Status == Missing) })
	switch len(list) {
	case 0:
		return Reel{}, fault.Invalid("reel", "There is no reel %s.", text)
	case 1:
		return list[0], nil
	}
	return Reel{}, fault.Invalid("reel", "%d reels carry the supplier number %s. Use the number on our label.", len(list), text)
}

// FindReel returns the ID of a scanned reel.
func (s *Service) FindReel(text string) (id int64, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		r, err := s.find(tx, text)
		id = r.ID
		return err
	})
	return id, err
}

// book changes the weight of a reel and writes the ledger line. The caller
// saves the reel.
func (s *Service) book(tx *store.Tx, actor string, r *Reel, kind string, kg float64, runID int64, note string) error {
	kg = round1(kg)
	if kg == 0 {
		return nil
	}
	r.Net = round1(r.Net + kg)
	return s.moves.Insert(tx, &Move{ReelID: r.ID, GradeID: r.GradeID, RunID: runID, Kind: kind, Kg: kg, Balance: r.Net, Note: note, By: actor})
}

// change loads a reel, lets fn change it and records the action.
func (s *Service) change(actor string, id int64, action string, fn func(tx *store.Tx, r *Reel) (detail string, err error)) error {
	return s.db.Update(func(tx *store.Tx) error {
		r, err := s.reels.Get(tx, id)
		if err != nil {
			return err
		}
		detail, err := fn(tx, &r)
		if err != nil {
			return err
		}
		if err := s.reels.Update(tx, &r); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, action, "reel", id, detail)
	})
}

// place checks that a location can take one more reel.
func (s *Service) place(tx *store.Tx, r Reel, locationID int64) (Location, error) {
	l, err := s.locations.Get(tx, locationID)
	if err != nil || !l.Active {
		return l, fault.Invalid("location_id", "Choose a location that is in use.")
	}
	if l.Capacity > 0 && r.LocationID != l.ID {
		if n := s.reels.Count(tx, func(x Reel) bool {
			return x.LocationID == l.ID && (x.Status == InStock || x.Status == OnHold)
		}); int64(n) >= l.Capacity {
			return l, fault.Invalid("location_id", "%s is full: %d of %d reels.", l.Code, n, l.Capacity)
		}
	}
	return l, nil
}

// MoveReel puts a reel into another location. A missing reel is found again by it.
func (s *Service) MoveReel(actor string, id, locationID int64) error {
	return s.change(actor, id, "moved", func(tx *store.Tx, r *Reel) (string, error) {
		if r.Status != InStock && r.Status != OnHold && r.Status != Missing {
			return "", fault.Invalid("", "%s is not in the store: %s.", r.Number(), strings.ToLower(r.StatusText()))
		}
		l, err := s.place(tx, *r, locationID)
		if err != nil {
			return "", err
		}
		detail := "to " + l.Code
		if r.Status == Missing {
			r.Status, detail = InStock, "found again, "+detail
		}
		r.LocationID, r.PlacedAt = l.ID, time.Now().UTC()
		return detail, nil
	})
}

// LocationByCode finds a scanned location.
func (s *Service) LocationByCode(text string) (l Location, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		var found bool
		if l, found = s.locations.First(tx, func(l Location) bool { return l.Code == code(text) }); !found {
			return fault.Invalid("location", "There is no location %s.", code(text))
		}
		return nil
	})
	return l, err
}

// Weigh corrects the weight of a reel in the store with a reading of the scale.
func (s *Service) Weigh(actor string, id int64, gross, diameter float64) error {
	return s.change(actor, id, "weighed", func(tx *store.Tx, r *Reel) (string, error) {
		if r.Status != InStock && r.Status != OnHold {
			return "", fault.Invalid("", "%s is not in the store: %s. A reel on a machine is weighed when it comes off.", r.Number(), strings.ToLower(r.StatusText()))
		}
		net := round1(gross - r.CoreKg)
		if net <= 0 {
			return "", fault.Invalid("gross", "The scale shows no more than the core of %g kg.", r.CoreKg)
		}
		before := r.Net
		if limit := s.config(tx).ScaleKg; r.Weighed && !r.Estimated && net > before+limit {
			return "", fault.Invalid("gross", "The reel would be %g kg heavier than before. That is more than the scale tolerance of %g kg. Is this the right reel?", round1(net-before), limit)
		}
		if diameter > 0 {
			if diameter <= r.CoreMM {
				return "", fault.Invalid("diameter", "The diameter must be larger than the core.")
			}
			r.RefMM, r.RefKg = diameter, net
		} else if !r.Used {
			r.RefKg = net
		}
		if !r.Used && !r.Weighed {
			r.StartKg = net
		}
		if err := s.book(tx, actor, r, MoveWeighed, net-before, 0, fmt.Sprintf("scale %g kg", gross)); err != nil {
			return "", err
		}
		r.Weighed, r.Estimated = true, false
		return fmt.Sprintf("gross %g kg, net %g kg, before %g kg", gross, net, before), nil
	})
}

// Strip removes damaged outer layers.
func (s *Service) Strip(actor string, id int64, kg float64, reason string) error {
	return s.change(actor, id, "stripped", func(tx *store.Tx, r *Reel) (string, error) {
		if r.Status != InStock && r.Status != OnHold {
			return "", fault.Invalid("", "Only a reel in the store can be stripped here.")
		}
		if kg >= r.Net {
			return "", fault.Invalid("kg", "The reel holds only %g kg. Scrap it instead.", r.Net)
		}
		return fmt.Sprintf("%g kg, %s", kg, reason), s.book(tx, actor, r, MoveStripped, -kg, 0, reason)
	})
}

// Hold takes a reel out of use, or gives it free again.
func (s *Service) Hold(actor string, id int64, hold bool, reason string) error {
	action := "given free"
	if hold {
		action = "put on hold"
	}
	return s.change(actor, id, action, func(tx *store.Tx, r *Reel) (string, error) {
		switch {
		case hold && r.Status == InStock:
			r.Status, r.Reason, r.JobID = OnHold, reason, 0
		case !hold && r.Status == OnHold:
			r.Status, r.Reason = InStock, ""
		default:
			return "", fault.Invalid("", "This is not possible for a reel that is %s.", strings.ToLower(r.StatusText()))
		}
		return reason, nil
	})
}

// End takes a reel off the books: scrap, return to the supplier, or a missing
// reel that is written off.
func (s *Service) End(actor string, id int64, how, reason string) error {
	kinds := map[string]string{Scrapped: MoveScrap, Returned: MoveReturn, Missing: MoveLost}
	return s.change(actor, id, map[string]string{Scrapped: "scrapped", Returned: "returned to supplier", Missing: "written off"}[how], func(tx *store.Tx, r *Reel) (string, error) {
		switch {
		case kinds[how] == "":
			return "", fault.Invalid("", "Choose what happens to the reel.")
		case how == Missing && r.Status != Missing:
			return "", fault.Invalid("", "Only a missing reel can be written off as lost.")
		case how != Missing && r.Status != InStock && r.Status != OnHold:
			return "", fault.Invalid("", "This is not possible for a reel that is %s.", strings.ToLower(r.StatusText()))
		case how == Returned && (r.Used || r.ParentID != 0):
			return "", fault.Invalid("", "Only an unused reel can go back to the supplier.")
		}
		kg := r.Net
		if err := s.book(tx, actor, r, kinds[how], -kg, 0, reason); err != nil {
			return "", err
		}
		r.Status, r.JobID, r.LocationID = how, 0, 0
		if how == Missing {
			r.Status = Scrapped
		}
		return fmt.Sprintf("%g kg, %s", kg, reason), nil
	})
}

// CheckReel records a quality check. A failed reel goes on hold.
func (s *Service) CheckReel(actor string, id int64, moisture float64, passed bool, note string) (failed bool, err error) {
	err = s.change(actor, id, "checked", func(tx *store.Tx, r *Reel) (string, error) {
		if r.Status != InStock && r.Status != OnHold {
			return "", fault.Invalid("", "Only a reel in the store can be checked.")
		}
		g, err := s.grades.Get(tx, r.GradeID)
		if err != nil {
			return "", err
		}
		if g.MoistMax > 0 {
			if moisture <= 0 {
				return "", fault.Invalid("moisture", "Enter the moisture.")
			}
			if moisture < g.MoistMin || moisture > g.MoistMax {
				passed = false
				note = strings.TrimSpace(fmt.Sprintf("Moisture %g %% is outside %g to %g %%. %s", moisture, g.MoistMin, g.MoistMax, note))
			}
		}
		if !passed && note == "" {
			return "", fault.Invalid("note", "Write down what is wrong.")
		}
		if err := s.checks.Insert(tx, &Check{ReelID: id, Moisture: moisture, Passed: passed, Note: note, By: actor}); err != nil {
			return "", err
		}
		if failed = !passed; failed {
			r.Status, r.Reason, r.JobID = OnHold, "Failed the check. "+note, 0
			return "failed. " + note, nil
		}
		r.CheckedAt = time.Now().UTC()
		return "passed. " + note, nil
	})
	return failed, err
}

// SlitReel cuts a reel into narrower ones. The weight follows the width, and
// what is left of the width is trim.
func (s *Service) SlitReel(actor string, id int64, widths []int64, coreKg float64, locationID int64) (ids []int64, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		p, err := s.reels.Get(tx, id)
		if err != nil {
			return err
		}
		if p.Status != InStock {
			return fault.Invalid("", "Only a reel in stock can be slit. This one is %s.", strings.ToLower(p.StatusText()))
		}
		if p.JobID != 0 {
			return fault.Invalid("", "The reel is reserved for a job. Give up the reservation first.")
		}
		var sum int64
		for _, w := range widths {
			if w < 10 {
				return fault.Invalid("widths", "A width must be at least 10 mm.")
			}
			sum += w
		}
		if len(widths) == 0 || len(widths) > 20 {
			return fault.Invalid("widths", "Enter 1 to 20 widths in mm.")
		}
		if sum > p.Width || (len(widths) == 1 && sum == p.Width) {
			return fault.Invalid("widths", "The new widths add up to %d mm, the reel is %d mm wide.", sum, p.Width)
		}
		total, given := p.Net, 0.0
		var names []string
		for _, w := range widths {
			kg := round1(total * float64(w) / float64(p.Width))
			given += kg
			c := Reel{
				SupplierNo: p.SupplierNo, GradeID: p.GradeID, Width: w, DeliveryID: p.DeliveryID, ParentID: p.ID, Declared: kg, CoreKg: coreKg, CoreMM: p.CoreMM,
				RefMM: p.RefMM, RefKg: round1(p.RefKg * float64(w) / float64(p.Width)), StartKg: kg, Estimated: true, Status: InStock,
				ReceivedAt: p.ReceivedAt, CheckedAt: p.CheckedAt, Cost: p.Cost,
			}
			l, err := s.place(tx, c, locationID)
			if err != nil {
				return err
			}
			c.LocationID = l.ID
			if err := s.reels.Insert(tx, &c); err != nil {
				return err
			}
			if err := s.book(tx, actor, &c, MoveSlit, kg, 0, "from "+p.Number()); err != nil {
				return err
			}
			if err := s.reels.Update(tx, &c); err != nil {
				return err
			}
			if err := s.audit.Add(tx, actor, "created", "reel", c.ID, fmt.Sprintf("%d mm slit from %s", w, p.Number())); err != nil {
				return err
			}
			ids, names = append(ids, c.ID), append(names, c.Number())
		}
		if err := s.book(tx, actor, &p, MoveSlit, -given, 0, "into "+strings.Join(names, ", ")); err != nil {
			return err
		}
		if err := s.book(tx, actor, &p, MoveTrim, -p.Net, 0, fmt.Sprintf("%d mm", p.Width-sum)); err != nil {
			return err
		}
		p.Status, p.LocationID = Slit, 0
		if err := s.reels.Update(tx, &p); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "slit", "reel", id, strings.Join(names, ", "))
	})
	return ids, err
}
