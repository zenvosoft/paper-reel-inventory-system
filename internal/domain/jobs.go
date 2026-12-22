package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"zenvosoft.com/paper-reel-inventory-system/internal/platform/audit"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/fault"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/store"
)

// JobRow is a job with what is reserved and used.
type JobRow struct {
	Job
	Grade    Grade
	Machine  Machine
	Reels    int
	Reserved float64 // metres on reserved and mounted reels
	Used     float64 // kg taken off reels for this job
	Stripped float64
	Ran      float64 // metres on the counter
}

// Open is the metres that are not reserved yet: need, less what has run and
// what is reserved.
func (j JobRow) Open() float64 {
	if !j.Active() {
		return 0
	}
	return max(0, j.Need()-j.Ran-j.Reserved)
}

// Covered reports whether enough paper is reserved. Half a metre is ignored.
func (j JobRow) Covered() bool { return j.Open() < 0.5 }

// NeedKg is the weight of the needed metres at the width of the job.
func (j JobRow) NeedKg() float64 { return Kilograms(j.Need(), j.Grade.GSM, j.Width) }

// GoodKg is the weight of the ordered metres at the width of the job.
func (j JobRow) GoodKg() float64 { return Kilograms(j.Metres, j.Grade.GSM, j.Width) }

// Waste is (used + removed layers - ordered paper) / (used + removed) x 100.
// It covers trim, make-ready and damage, and is meaningful after the job.
func (j JobRow) Waste() float64 {
	total := j.Used + j.Stripped
	if total <= 0 {
		return 0
	}
	return (total - j.GoodKg()) / total * 100
}

func (s *Service) jobRow(tx *store.Tx, j Job) JobRow {
	r := JobRow{Job: j}
	r.Grade, _ = s.grades.Get(tx, j.GradeID)
	r.Machine, _ = s.machines.Get(tx, j.MachineID)
	for _, x := range s.reels.List(tx, func(x Reel) bool { return x.JobID == j.ID && x.Here() }) {
		r.Reels++
		r.Reserved += Metres(x.Net, r.Grade.GSM, x.Width)
	}
	for _, x := range s.runs.List(tx, func(x Run) bool { return x.JobID == j.ID && !x.Open() }) {
		r.Used += x.UsedKg()
		r.Stripped += x.StripKg
		if x.Metres > 0 {
			r.Ran += x.Metres
		} else {
			reel, _ := s.reels.Get(tx, x.ReelID)
			r.Ran += Metres(x.UsedKg(), r.Grade.GSM, reel.Width)
		}
	}
	return r
}

// Jobs searches jobs by date. An empty state means open and running.
func (s *Service) Jobs(q, state string) (out []JobRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		for _, j := range s.jobs.List(tx, func(j Job) bool {
			return (state == "all" || j.Status == state || (state == "" && j.Active())) && has(j.Number+" "+j.Customer, q)
		}) {
			out = append(out, s.jobRow(tx, j))
		}
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool { return out[a].Due.Before(out[b].Due) })
	return out, err
}

// Offer is a reel that fits a job.
type Offer struct {
	ReelRow
	Trim   int64 // mm wider than the job
	Pick   bool  // part of the suggestion
	Leaves float64
}

// JobView is everything on a job's page.
type JobView struct {
	JobRow
	List    []ReelRow
	Offers  []Offer
	Enough  bool // the suggestion covers the job
	Runs    []RunRow
	History []audit.Entry
}

// JobByID returns a job with its reels and a suggestion for what is missing.
func (s *Service) JobByID(id int64) (v JobView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		j, err := s.jobs.Get(tx, id)
		if err != nil {
			return err
		}
		v.JobRow = s.jobRow(tx, j)
		v.List = s.rows(tx, func(r Reel) bool { return r.JobID == id && r.Here() })
		v.Runs = s.runRows(tx, func(r Run) bool { return r.JobID == id })
		v.History = s.audit.For(tx, "job", id)
		if j.Active() {
			v.Offers, v.Enough = s.suggest(tx, v.JobRow)
		}
		return nil
	})
	return v, err
}

// fits says why a reel cannot be used for a job, or returns "".
func (s *Service) fits(tx *store.Tx, j Job, r ReelRow) string {
	limit := s.config(tx).MaxTrim
	switch {
	case r.Status != InStock:
		return "it is " + strings.ToLower(r.StatusText())
	case r.GradeID != j.GradeID:
		return "it is another grade"
	case r.Width < j.Width:
		return fmt.Sprintf("it is only %d mm wide", r.Width)
	case r.Width > j.Width+limit:
		return fmt.Sprintf("it is %d mm wider than the job, the limit is %d mm", r.Width-j.Width, limit)
	case r.Retest:
		return "it has to be checked first because of its age"
	}
	return ""
}

// suggest lists the reels that fit and marks a good choice for the open metres.
// Order: least trim, part used reels before full ones, oldest first. As soon as
// one reel can cover the rest, the smallest one that does is taken, so that the
// rest it leaves is small.
func (s *Service) suggest(tx *store.Tx, j JobRow) (offers []Offer, enough bool) {
	for _, r := range s.rows(tx, func(r Reel) bool { return r.Status == InStock && r.JobID == 0 && r.GradeID == j.GradeID }) {
		if !r.Stub && s.fits(tx, j.Job, r) == "" {
			offers = append(offers, Offer{ReelRow: r, Trim: r.Width - j.Width, Leaves: r.Net})
		}
	}
	sort.SliceStable(offers, func(a, b int) bool {
		x, y := offers[a], offers[b]
		if x.Trim != y.Trim {
			return x.Trim < y.Trim
		}
		if x.Used != y.Used {
			return x.Used
		}
		return x.ReceivedAt.Before(y.ReceivedAt)
	})
	return offers, pick(offers, j.Open())
}

// pick marks offers until need metres are covered.
func pick(offers []Offer, need float64) bool {
	for i := range offers {
		if need < 0.5 {
			return true
		}
		if offers[i].Pick {
			continue
		}
		if offers[i].Metres >= need {
			best := i
			for k := range offers {
				if !offers[k].Pick && offers[k].Metres >= need && offers[k].Metres < offers[best].Metres {
					best = k
				}
			}
			offers[best].Pick = true
			offers[best].Leaves = round1(offers[best].Net * (1 - need/offers[best].Metres))
			return true
		}
		offers[i].Pick, offers[i].Leaves = true, 0
		need -= offers[i].Metres
	}
	return need < 0.5
}

// SaveJob adds a job (id 0) or changes an open one.
func (s *Service) SaveJob(actor string, id int64, in Job) (int64, error) {
	in.Number = code(in.Number)
	err := s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.jobs.First(tx, func(j Job) bool { return j.Number == in.Number && j.ID != id }); dup {
			return fault.Invalid("number", "Job %s exists already.", in.Number)
		}
		if g, err := s.grades.Get(tx, in.GradeID); err != nil || !g.Active {
			return fault.Invalid("grade_id", "Choose a grade that is in use.")
		}
		m, err := s.machines.Get(tx, in.MachineID)
		if err != nil || !m.Active {
			return fault.Invalid("machine_id", "Choose a machine that is in use.")
		}
		if in.Width > m.MaxWidth {
			return fault.Invalid("width", "%s takes at most %d mm.", m.Code, m.MaxWidth)
		}
		in.Status = JobOpen
		detail := fmt.Sprintf("%g m, %d mm, waste %g %%", in.Metres, in.Width, in.WastePct)
		if id == 0 {
			if err := s.jobs.Insert(tx, &in); err != nil {
				return err
			}
			id = in.ID
			return s.audit.Add(tx, actor, "created", "job", id, detail)
		}
		old, err := s.jobs.Get(tx, id)
		if err != nil {
			return err
		}
		if !old.Active() {
			return fault.Invalid("", "Job %s is %s.", old.Number, strings.ToLower(old.StatusText()))
		}
		if (old.GradeID != in.GradeID || old.Width != in.Width) &&
			(old.Status == JobRunning || s.reels.Count(tx, func(r Reel) bool { return r.JobID == id }) > 0) {
			return fault.Invalid("grade_id", "Reels are reserved for this grade and width, or have run already. Give the reservations up first.")
		}
		in.Meta, in.Status = old.Meta, old.Status
		if err := s.jobs.Update(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "updated", "job", id, detail)
	})
	return id, err
}

// Reserve keeps reels for a job.
func (s *Service) Reserve(actor string, jobID int64, reelIDs []int64) error {
	return s.db.Update(func(tx *store.Tx) error {
		j, err := s.jobs.Get(tx, jobID)
		if err != nil {
			return err
		}
		if !j.Active() {
			return fault.Invalid("", "Job %s is %s.", j.Number, strings.ToLower(j.StatusText()))
		}
		if len(reelIDs) == 0 {
			return fault.Invalid("", "Choose at least one reel.")
		}
		for _, id := range reelIDs {
			r, err := s.reels.Get(tx, id)
			if err != nil {
				return err
			}
			if r.JobID != 0 {
				return fault.Invalid("", "%s is already reserved.", r.Number())
			}
			if why := s.fits(tx, j, s.row(tx, r)); why != "" {
				return fault.Invalid("", "%s cannot be used: %s.", r.Number(), why)
			}
			r.JobID = jobID
			if err := s.reels.Update(tx, &r); err != nil {
				return err
			}
			if err := s.audit.Add(tx, actor, "reserved", "reel", id, "for job "+j.Number); err != nil {
				return err
			}
		}
		return s.audit.Add(tx, actor, "reels reserved", "job", jobID, fmt.Sprintf("%d reel(s)", len(reelIDs)))
	})
}

// Unreserve gives a reserved reel free.
func (s *Service) Unreserve(actor string, id int64) error {
	return s.change(actor, id, "reservation given up", func(tx *store.Tx, r *Reel) (string, error) {
		if r.Status != InStock || r.JobID == 0 {
			return "", fault.Invalid("", "%s is not reserved.", r.Number())
		}
		j, _ := s.jobs.Get(tx, r.JobID)
		r.JobID = 0
		return "job " + j.Number, nil
	})
}

// EndJob finishes or cancels a job and gives its reels free.
func (s *Service) EndJob(actor string, id int64, to string) error {
	return s.db.Update(func(tx *store.Tx) error {
		j, err := s.jobs.Get(tx, id)
		if err != nil {
			return err
		}
		if !j.Active() {
			return fault.Invalid("", "Job %s is already %s.", j.Number, strings.ToLower(j.StatusText()))
		}
		ran := s.runs.Count(tx, func(r Run) bool { return r.JobID == id })
		switch {
		case to == JobDone && ran == 0:
			return fault.Invalid("", "No reel has run for this job. Cancel it instead.")
		case to == JobCancelled && ran > 0:
			return fault.Invalid("", "Paper was used for this job. Finish it instead.")
		case to != JobDone && to != JobCancelled:
			return fault.Invalid("", "Unknown state.")
		}
		for _, r := range s.reels.List(tx, func(r Reel) bool { return r.JobID == id && r.Here() }) {
			if r.Status == Mounted {
				return fault.Invalid("", "%s is still on the machine. Take it off first.", r.Number())
			}
			r.JobID = 0
			if err := s.reels.Update(tx, &r); err != nil {
				return err
			}
		}
		j.Status, j.EndedAt = to, time.Now().UTC()
		if err := s.jobs.Update(tx, &j); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, to, "job", id, "")
	})
}

// Board is a machine with the reels on it.
type Board struct {
	Machine
	Reels []ReelRow
	Runs  map[int64]Run // by reel ID
}

// Free is the number of free stands.
func (b Board) Free() int64 { return max(0, b.Stands-int64(len(b.Reels))) }

// Boards lists the machines in use with their reels.
func (s *Service) Boards() (out []Board, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		for _, m := range s.machines.List(tx, func(m Machine) bool { return m.Active }) {
			b := Board{Machine: m, Runs: map[int64]Run{}}
			b.Reels = s.rows(tx, func(r Reel) bool { return r.Status == Mounted && r.MachineID == m.ID })
			for _, r := range s.runs.List(tx, func(r Run) bool { return r.MachineID == m.ID && r.Open() }) {
				b.Runs[r.ReelID] = r
			}
			out = append(out, b)
		}
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool { return out[a].Code < out[b].Code })
	return out, err
}

// Mount puts a reel on a machine. jobID 0 means the job for which the reel is
// reserved, or no job, e.g. for a trial.
func (s *Service) Mount(actor, reel string, machineID, jobID int64) (id int64, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		r, err := s.find(tx, reel)
		if err != nil {
			return err
		}
		id = r.ID
		m, err := s.machines.Get(tx, machineID)
		if err != nil || !m.Active {
			return fault.Invalid("machine_id", "Choose a machine that is in use.")
		}
		if r.Status != InStock {
			return fault.Invalid("reel", "%s cannot be mounted: it is %s.", r.Number(), strings.ToLower(r.StatusText()))
		}
		if r.Width > m.MaxWidth {
			return fault.Invalid("reel", "%s is %d mm wide, %s takes at most %d mm.", r.Number(), r.Width, m.Code, m.MaxWidth)
		}
		if n := s.reels.Count(tx, func(x Reel) bool { return x.Status == Mounted && x.MachineID == machineID }); int64(n) >= m.Stands {
			return fault.Invalid("machine_id", "All %d stand(s) of %s are taken.", m.Stands, m.Code)
		}
		if jobID == 0 {
			jobID = r.JobID
		}
		if r.JobID != 0 && r.JobID != jobID {
			j, _ := s.jobs.Get(tx, r.JobID)
			return fault.Invalid("reel", "%s is reserved for job %s.", r.Number(), j.Number)
		}
		if jobID != 0 {
			j, err := s.jobs.Get(tx, jobID)
			if err != nil || !j.Active() {
				return fault.Invalid("job_id", "Choose an open job.")
			}
			if why := s.fits(tx, j, s.row(tx, r)); why != "" {
				return fault.Invalid("reel", "%s cannot be used for job %s: %s.", r.Number(), j.Number, why)
			}
			if j.Status == JobOpen {
				j.Status = JobRunning
				if err := s.jobs.Update(tx, &j); err != nil {
					return err
				}
			}
		}
		r.Status, r.MachineID, r.JobID, r.LocationID = Mounted, machineID, jobID, 0
		if err := s.reels.Update(tx, &r); err != nil {
			return err
		}
		if err := s.runs.Insert(tx, &Run{ReelID: id, GradeID: r.GradeID, MachineID: machineID, JobID: jobID, StartKg: r.Net, By: actor}); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "mounted", "reel", id, fmt.Sprintf("on %s with %g kg", m.Code, r.Net))
	})
	return id, err
}

// Dismount describes a reel that comes off a machine.
type Dismount struct {
	Method     string
	Gross      float64 // kg on the scale, for ByScale
	Diameter   float64 // mm, for ByDiameter
	Metres     float64 // counter of the machine, needed for ByMetres
	StripKg    float64 // damaged layers that were removed at the machine
	LocationID int64   // where the rest goes
}

// TakeOff ends the stay of a reel on a machine and books what was used.
func (s *Service) TakeOff(actor string, id int64, in Dismount) (run RunRow, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		r, err := s.reels.Get(tx, id)
		if err != nil {
			return err
		}
		x, found := s.runs.First(tx, func(x Run) bool { return x.ReelID == id && x.Open() })
		if r.Status != Mounted || !found {
			return fault.Invalid("", "%s is not on a machine.", r.Number())
		}
		g, err := s.grades.Get(tx, r.GradeID)
		if err != nil {
			return err
		}
		if in.StripKg < 0 || in.StripKg > r.Net {
			return fault.Invalid("strip_kg", "The removed layers cannot weigh more than the reel.")
		}
		rest := 0.0
		switch in.Method {
		case ByScale:
			if in.Gross <= r.CoreKg {
				return fault.Invalid("gross", "The scale must show more than the core of %g kg. If nothing is left, choose used up.", r.CoreKg)
			}
			rest = round1(in.Gross - r.CoreKg)
		case ByDiameter:
			v, ok := r.FromDiameter(in.Diameter)
			if !ok {
				return fault.Invalid("diameter", "The diameter is smaller than the core, or the core and first diameter of this reel are not known. Weigh it instead.")
			}
			rest = v
		case ByMetres:
			if in.Metres <= 0 {
				return fault.Invalid("metres", "Enter the metres on the counter.")
			}
			if rest = round1(r.Net - in.StripKg - Kilograms(in.Metres, g.GSM, r.Width)); rest < 0 {
				return fault.Invalid("metres", "The reel held only %.0f m. Check the counter.", Metres(r.Net-in.StripKg, g.GSM, r.Width))
			}
		case ByEmpty:
		default:
			return fault.Invalid("method", "Choose how the rest was found.")
		}
		limit := s.config(tx).ScaleKg
		if over := round1(rest + in.StripKg - r.Net); over > 0 {
			if over > limit {
				return fault.Invalid("gross", "The rest would weigh %g kg more than the reel when it was mounted. Check the reading, the core weight and the reel number.", over)
			}
			rest = max(0, round1(r.Net-in.StripKg)) // within the tolerance of the scale: nothing was used
		}
		x.Method, x.EndKg, x.StripKg, x.Metres, x.EndedAt = in.Method, rest, round1(in.StripKg), in.Metres, time.Now().UTC()
		if err := s.runs.Update(tx, &x); err != nil {
			return err
		}
		if err := s.book(tx, actor, &r, MoveStripped, -x.StripKg, x.ID, "at the machine"); err != nil {
			return err
		}
		if err := s.book(tx, actor, &r, MoveUsed, -x.UsedKg(), x.ID, ""); err != nil {
			return err
		}
		if x.UsedKg() > 0 || x.StripKg > 0 {
			r.Used = true
		}
		r.MachineID, r.JobID = 0, 0
		r.Estimated = in.Method != ByScale
		r.Weighed = r.Weighed || in.Method == ByScale
		detail := fmt.Sprintf("used %g kg", x.UsedKg())
		if rest > 0 {
			l, err := s.place(tx, r, in.LocationID)
			if err != nil {
				return err
			}
			r.Status, r.LocationID, r.PlacedAt = InStock, l.ID, time.Now().UTC()
			detail += fmt.Sprintf(", %g kg left, to %s", rest, l.Code)
		} else {
			r.Status, r.Estimated = Empty, false
			detail += ", used up"
		}
		if err := s.reels.Update(tx, &r); err != nil {
			return err
		}
		run = s.runRows(tx, func(y Run) bool { return y.ID == x.ID })[0]
		if run.Odd() {
			detail += fmt.Sprintf(", %+.1f %% against %g m on the counter", run.Variance(), run.Metres)
		}
		return s.audit.Add(tx, actor, "taken off", "reel", id, detail)
	})
	return run, err
}
