package domain

import (
	"fmt"
	"sort"
	"time"

	"zenvosoft.com/paper-reel-inventory-system/internal/platform/audit"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/fault"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/store"
)

// defaults apply until a supervisor saves the settings.
var defaults = Settings{StubKg: 60, MaxTrim: 60, WastePct: 3, ScaleKg: 2, VariancePc: 5, Currency: "EUR"}

func (s *Service) config(tx *store.Tx) Settings {
	if v, found := s.settings.First(tx, every[Settings]); found {
		return v
	}
	return defaults
}

// Settings returns the limits of the site.
func (s *Service) Settings() (v Settings, err error) {
	err = s.db.View(func(tx *store.Tx) error { v = s.config(tx); return nil })
	return v, err
}

// SaveSettings replaces the limits.
func (s *Service) SaveSettings(actor string, in Settings) error {
	return s.db.Update(func(tx *store.Tx) error {
		old, found := s.settings.First(tx, every[Settings])
		in.Meta = old.Meta
		var err error
		if found {
			err = s.settings.Update(tx, &in)
		} else {
			err = s.settings.Insert(tx, &in)
		}
		if err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "changed", "settings", in.ID, fmt.Sprintf("stub %g kg, trim %d mm, waste %g %%, scale %g kg, variance %g %%", in.StubKg, in.MaxTrim, in.WastePct, in.ScaleKg, in.VariancePc))
	})
}

// Grades lists grades by code.
func (s *Service) Grades(activeOnly bool) (out []Grade, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		out = s.grades.List(tx, func(g Grade) bool { return g.Active || !activeOnly })
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool { return out[a].Code < out[b].Code })
	return out, err
}

// GradeByID returns one grade.
func (s *Service) GradeByID(id int64) (g Grade, err error) {
	err = s.db.View(func(tx *store.Tx) error { g, err = s.grades.Get(tx, id); return err })
	return g, err
}

// SaveGrade adds a grade (id 0) or changes one.
func (s *Service) SaveGrade(actor string, id int64, in Grade) error {
	in.Code = code(in.Code)
	return s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.grades.First(tx, func(g Grade) bool { return g.Code == in.Code && g.ID != id }); dup {
			return fault.Invalid("code", "Grade %s exists already.", in.Code)
		}
		if in.MoistMax > 0 && in.MoistMin > in.MoistMax {
			return fault.Invalid("moist_min", "The lowest moisture is above the highest.")
		}
		detail := fmt.Sprintf("%s, %g per tonne", in.Label(), in.Cost)
		if id == 0 {
			in.Active = true
			if err := s.grades.Insert(tx, &in); err != nil {
				return err
			}
			return s.audit.Add(tx, actor, "created", "grade", in.ID, detail)
		}
		old, err := s.grades.Get(tx, id)
		if err != nil {
			return err
		}
		here := s.reels.Count(tx, func(r Reel) bool { return r.GradeID == id })
		if old.GSM != in.GSM && here > 0 {
			return fault.Invalid("gsm", "There are reels of this grade, and their metres were worked out with %g g/m². Add a new grade for the other basis weight.", old.GSM)
		}
		if old.Active && !in.Active && s.reels.Count(tx, func(r Reel) bool { return r.GradeID == id && (r.Here() || r.Status == Missing) }) > 0 {
			return fault.Invalid("active", "Reels of this grade are still in stock.")
		}
		in.Meta = old.Meta
		if err := s.grades.Update(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "updated", "grade", id, detail)
	})
}

// Suppliers lists suppliers by name.
func (s *Service) Suppliers(activeOnly bool) (out []Supplier, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		out = s.suppliers.List(tx, func(x Supplier) bool { return x.Active || !activeOnly })
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out, err
}

// SupplierByID returns one supplier.
func (s *Service) SupplierByID(id int64) (x Supplier, err error) {
	err = s.db.View(func(tx *store.Tx) error { x, err = s.suppliers.Get(tx, id); return err })
	return x, err
}

// SaveSupplier adds a supplier (id 0) or changes one.
func (s *Service) SaveSupplier(actor string, id int64, in Supplier) error {
	return s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.suppliers.First(tx, func(x Supplier) bool { return code(x.Name) == code(in.Name) && x.ID != id }); dup {
			return fault.Invalid("name", "%s exists already.", in.Name)
		}
		if id == 0 {
			in.Active = true
			if err := s.suppliers.Insert(tx, &in); err != nil {
				return err
			}
			return s.audit.Add(tx, actor, "created", "supplier", in.ID, in.Name)
		}
		old, err := s.suppliers.Get(tx, id)
		if err != nil {
			return err
		}
		in.Meta = old.Meta
		if err := s.suppliers.Update(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "updated", "supplier", id, fmt.Sprintf("%s, tolerance %g %%", in.Name, in.Tolerance))
	})
}

// Machines lists machines by code.
func (s *Service) Machines(activeOnly bool) (out []Machine, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		out = s.machines.List(tx, func(m Machine) bool { return m.Active || !activeOnly })
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool { return out[a].Code < out[b].Code })
	return out, err
}

// MachineByID returns one machine.
func (s *Service) MachineByID(id int64) (m Machine, err error) {
	err = s.db.View(func(tx *store.Tx) error { m, err = s.machines.Get(tx, id); return err })
	return m, err
}

// SaveMachine adds a machine (id 0) or changes one.
func (s *Service) SaveMachine(actor string, id int64, in Machine) error {
	in.Code = code(in.Code)
	return s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.machines.First(tx, func(m Machine) bool { return m.Code == in.Code && m.ID != id }); dup {
			return fault.Invalid("code", "Machine %s exists already.", in.Code)
		}
		if id == 0 {
			in.Active = true
			if err := s.machines.Insert(tx, &in); err != nil {
				return err
			}
			return s.audit.Add(tx, actor, "created", "machine", in.ID, in.Label())
		}
		old, err := s.machines.Get(tx, id)
		if err != nil {
			return err
		}
		if n := s.reels.Count(tx, func(r Reel) bool { return r.Status == Mounted && r.MachineID == id }); (!in.Active && n > 0) || int64(n) > in.Stands {
			return fault.Invalid("stands", "%d reel(s) are on this machine.", n)
		}
		in.Meta = old.Meta
		if err := s.machines.Update(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "updated", "machine", id, in.Label())
	})
}

// LocationRow is a location with what stands there.
type LocationRow struct {
	Location
	Reels int
	Kg    float64
}

// Fill is occupied as percent of the capacity.
func (l LocationRow) Fill() float64 {
	if l.Capacity == 0 {
		return 0
	}
	return float64(l.Reels) / float64(l.Capacity) * 100
}

// Locations lists locations by zone and code.
func (s *Service) Locations(activeOnly bool) (out []LocationRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		for _, l := range s.locations.List(tx, func(l Location) bool { return l.Active || !activeOnly }) {
			r := LocationRow{Location: l}
			for _, x := range s.reels.List(tx, func(x Reel) bool {
				return x.LocationID == l.ID && (x.Status == InStock || x.Status == OnHold)
			}) {
				r.Reels++
				r.Kg += x.Net
			}
			out = append(out, r)
		}
		return nil
	})
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].Zone != out[b].Zone {
			return out[a].Zone < out[b].Zone
		}
		return out[a].Code < out[b].Code
	})
	return out, err
}

// LocationByID returns one location.
func (s *Service) LocationByID(id int64) (l Location, err error) {
	err = s.db.View(func(tx *store.Tx) error { l, err = s.locations.Get(tx, id); return err })
	return l, err
}

// SaveLocation adds a location (id 0) or changes one.
func (s *Service) SaveLocation(actor string, id int64, in Location) error {
	in.Code, in.Zone = code(in.Code), code(in.Zone)
	return s.db.Update(func(tx *store.Tx) error {
		if _, dup := s.locations.First(tx, func(l Location) bool { return l.Code == in.Code && l.ID != id }); dup {
			return fault.Invalid("code", "Location %s exists already.", in.Code)
		}
		if id == 0 {
			in.Active = true
			if err := s.locations.Insert(tx, &in); err != nil {
				return err
			}
			return s.audit.Add(tx, actor, "created", "location", in.ID, in.Code)
		}
		old, err := s.locations.Get(tx, id)
		if err != nil {
			return err
		}
		if n := s.reels.Count(tx, func(r Reel) bool { return r.LocationID == id && (r.Status == InStock || r.Status == OnHold) }); !in.Active && n > 0 {
			return fault.Invalid("active", "%d reel(s) are still there.", n)
		}
		in.Meta = old.Meta
		if err := s.locations.Update(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "updated", "location", id, in.Code)
	})
}

// CountRow is a count with its progress.
type CountRow struct {
	Count
	Seen     int
	Findings int
}

// inCount reports whether a reel should be found in a count: it stands in the
// zone and has not been put there since the count began.
func (s *Service) inCount(tx *store.Tx, c Count, r Reel) bool {
	if (r.Status != InStock && r.Status != OnHold) || r.CreatedAt.After(c.CreatedAt) || r.PlacedAt.After(c.CreatedAt) {
		return false
	}
	if c.Zone == "" {
		return true
	}
	l, _ := s.locations.Get(tx, r.LocationID)
	return l.Zone == c.Zone
}

func (s *Service) countRow(tx *store.Tx, c Count) CountRow {
	r := CountRow{Count: c}
	for _, x := range s.scans.List(tx, func(x Scan) bool { return x.CountID == c.ID }) {
		r.Seen++
		if x.Finding != "" {
			r.Findings++
		}
	}
	return r
}

// Counts lists stock counts, newest first, and the zones to choose from.
func (s *Service) Counts() (out []CountRow, zones []string, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		list := s.counts.List(tx, nil)
		for i := len(list) - 1; i >= 0; i-- {
			out = append(out, s.countRow(tx, list[i]))
		}
		seen := map[string]bool{}
		for _, l := range s.locations.List(tx, func(l Location) bool { return l.Active }) {
			if !seen[l.Zone] {
				seen[l.Zone] = true
				zones = append(zones, l.Zone)
			}
		}
		return nil
	})
	sort.Strings(zones)
	return out, zones, err
}

// ScanRow is a scan with its names.
type ScanRow struct {
	Scan
	Reel     ReelRow
	Location Location
}

// CountView is everything on a count's page.
type CountView struct {
	CountRow
	Scans   []ScanRow
	Left    []ReelRow // expected and not seen yet
	History []audit.Entry
}

// CountByID returns a count with what was seen and what is still to find.
func (s *Service) CountByID(id int64) (v CountView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		c, err := s.counts.Get(tx, id)
		if err != nil {
			return err
		}
		v.CountRow = s.countRow(tx, c)
		seen := map[int64]bool{}
		list := s.scans.List(tx, func(x Scan) bool { return x.CountID == id })
		for i := len(list) - 1; i >= 0; i-- {
			r := ScanRow{Scan: list[i]}
			seen[r.ReelID] = true
			reel, _ := s.reels.Get(tx, r.ReelID)
			r.Reel = s.row(tx, reel)
			r.Location, _ = s.locations.Get(tx, r.LocationID)
			v.Scans = append(v.Scans, r)
		}
		if c.Open() {
			v.Left = s.rows(tx, func(r Reel) bool { return !seen[r.ID] && s.inCount(tx, c, r) })
		}
		v.History = s.audit.For(tx, "count", id)
		return nil
	})
	return v, err
}

// StartCount opens a stock count. Counts that overlap are refused, because
// both would decide what is missing.
func (s *Service) StartCount(actor, zone string) (id int64, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		if c, open := s.counts.First(tx, func(c Count) bool { return c.Open() && (c.Zone == zone || c.Zone == "" || zone == "") }); open {
			return fault.Invalid("zone", "%s is still open.", c.Title())
		}
		if zone != "" {
			if _, ok := s.locations.First(tx, func(l Location) bool { return l.Zone == zone && l.Active }); !ok {
				return fault.Invalid("zone", "Choose a zone.")
			}
		}
		c := Count{Zone: zone, By: actor}
		if err := s.counts.Insert(tx, &c); err != nil {
			return err
		}
		id = c.ID
		return s.audit.Add(tx, actor, "started", "count", id, c.Title())
	})
	return id, err
}

// ScanReel records that a reel was seen at a location. The location is
// corrected at once, and a missing reel is back in stock.
func (s *Service) ScanReel(actor string, countID int64, reel, location string) (finding string, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		c, err := s.counts.Get(tx, countID)
		if err != nil {
			return err
		}
		if !c.Open() {
			return fault.Invalid("", "This count is closed.")
		}
		l, found := s.locations.First(tx, func(l Location) bool { return l.Code == code(location) && l.Active })
		if !found {
			return fault.Invalid("location", "There is no location %s.", code(location))
		}
		if c.Zone != "" && l.Zone != c.Zone {
			return fault.Invalid("location", "%s is in zone %s. This count covers zone %s.", l.Code, l.Zone, c.Zone)
		}
		r, err := s.find(tx, reel)
		if err != nil {
			return err
		}
		if _, dup := s.scans.First(tx, func(x Scan) bool { return x.CountID == countID && x.ReelID == r.ID }); dup {
			return fault.Invalid("reel", "%s was already counted.", r.Number())
		}
		row := s.row(tx, r)
		switch {
		case r.Status == Missing:
			finding = "Was missing, found again"
			r.Status = InStock
		case r.Status == Mounted:
			return fault.Invalid("reel", "%s is on machine %s according to the system. Take it off there first.", r.Number(), row.Machine.Code)
		case !r.Here():
			return fault.Invalid("reel", "%s is %s according to the system. Put it aside and ask the supervisor.", r.Number(), row.StatusText())
		case r.LocationID == 0:
			finding = "Was not put away"
		case r.LocationID != l.ID:
			finding = "Was booked at " + row.Location.Code
		}
		if r.LocationID != l.ID || finding != "" {
			r.LocationID = l.ID
			if err := s.reels.Update(tx, &r); err != nil {
				return err
			}
			if err := s.audit.Add(tx, actor, "counted", "reel", r.ID, finding+", now at "+l.Code); err != nil {
				return err
			}
		}
		return s.scans.Insert(tx, &Scan{CountID: countID, ReelID: r.ID, LocationID: l.ID, Finding: finding, By: actor})
	})
	return finding, err
}

// CloseCount ends a count. Reels that nobody saw become missing.
func (s *Service) CloseCount(actor string, id int64) (lost int64, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		c, err := s.counts.Get(tx, id)
		if err != nil {
			return err
		}
		if !c.Open() {
			return fault.Invalid("", "This count is already closed.")
		}
		seen := map[int64]bool{}
		for _, x := range s.scans.List(tx, func(x Scan) bool { return x.CountID == id }) {
			seen[x.ReelID] = true
		}
		if len(seen) == 0 {
			return fault.Invalid("", "Nothing was scanned. Closing would declare every reel missing.")
		}
		for _, r := range s.reels.List(tx, func(r Reel) bool { return s.inCount(tx, c, r) && !seen[r.ID] }) {
			lost++
			r.Status, r.JobID = Missing, 0
			if err := s.reels.Update(tx, &r); err != nil {
				return err
			}
			if err := s.audit.Add(tx, actor, "missing", "reel", r.ID, c.Title()); err != nil {
				return err
			}
		}
		c.ClosedAt, c.Lost, c.Expected = time.Now().UTC(), lost, lost+int64(len(seen))
		if err := s.counts.Update(tx, &c); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "closed", "count", id, fmt.Sprintf("%d seen, %d missing", len(seen), lost))
	})
	return lost, err
}
