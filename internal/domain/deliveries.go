package domain

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/paper-reel-inventory-system/internal/platform/audit"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/fault"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/store"
)

// DeliveryRow is a delivery with its totals.
type DeliveryRow struct {
	Delivery
	Supplier  Supplier
	Reels     int
	Unweighed int
	Declared  float64 // net kg on the labels
	Received  float64 // net kg on our scale; declared kg where not weighed
	Short     int     // reels lighter than the supplier's tolerance allows
	ShortKg   float64 // what these reels are short of
}

func (s *Service) deliveryRow(tx *store.Tx, d Delivery) DeliveryRow {
	r := DeliveryRow{Delivery: d}
	r.Supplier, _ = s.suppliers.Get(tx, d.SupplierID)
	for _, x := range s.reels.List(tx, func(x Reel) bool { return x.DeliveryID == d.ID && x.ParentID == 0 }) {
		r.Reels++
		r.Declared += x.Declared
		r.Received += x.StartKg
		if !x.Weighed {
			r.Unweighed++
		}
		if TooLight(x, r.Supplier.Tolerance) {
			r.Short++
			r.ShortKg += x.ShortKg()
		}
	}
	return r
}

// TooLight reports whether a weighed reel is short by more than the tolerance
// in percent of the declared weight.
func TooLight(r Reel, tolerance float64) bool {
	return r.Declared > 0 && r.ShortKg()/r.Declared*100 > tolerance+1e-9
}

// Deliveries searches deliveries, newest first. state is "", "open" or "short".
func (s *Service) Deliveries(q, state string) (out []DeliveryRow, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		list := s.deliveries.List(tx, func(d Delivery) bool { return state != "open" || !d.Closed })
		for i := len(list) - 1; i >= 0; i-- {
			r := s.deliveryRow(tx, list[i])
			if (state != "short" || r.Short > 0) && has(r.Note+" "+r.Order+" "+r.Supplier.Name+" "+r.Claim, q) {
				out = append(out, r)
			}
		}
		return nil
	})
	return out, err
}

// DeliveryView is everything on a delivery's page.
type DeliveryView struct {
	DeliveryRow
	List    []ReelRow
	History []audit.Entry
}

// Light reports whether a reel of this delivery is below the tolerance.
func (v DeliveryView) Light(r ReelRow) bool { return TooLight(r.Reel, v.Supplier.Tolerance) }

// DeliveryByID returns a delivery with its reels.
func (s *Service) DeliveryByID(id int64) (v DeliveryView, err error) {
	err = s.db.View(func(tx *store.Tx) error {
		d, err := s.deliveries.Get(tx, id)
		if err != nil {
			return err
		}
		v.DeliveryRow = s.deliveryRow(tx, d)
		v.List = s.rows(tx, func(r Reel) bool { return r.DeliveryID == id && r.ParentID == 0 })
		v.History = s.audit.For(tx, "delivery", id)
		return nil
	})
	return v, err
}

// CreateDelivery opens a delivery.
func (s *Service) CreateDelivery(actor string, in Delivery) (int64, error) {
	err := s.db.Update(func(tx *store.Tx) error {
		p, err := s.suppliers.Get(tx, in.SupplierID)
		if err != nil || !p.Active {
			return fault.Invalid("supplier_id", "Choose a supplier that is in use.")
		}
		if in.Date.After(time.Now()) {
			return fault.Invalid("date", "The delivery date is in the future.")
		}
		if _, dup := s.deliveries.First(tx, func(d Delivery) bool { return d.SupplierID == in.SupplierID && strings.EqualFold(d.Note, in.Note) }); dup {
			return fault.Invalid("note", "Delivery note %s of %s is already here.", in.Note, p.Name)
		}
		if err := s.deliveries.Insert(tx, &in); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "opened", "delivery", in.ID, p.Name+" "+in.Note)
	})
	return in.ID, err
}

// ReelInput is a reel as it stands on the supplier's label.
type ReelInput struct {
	SupplierNo string
	GradeID    int64
	GradeCode  string // used when GradeID is 0
	Width      int64
	Declared   float64
	CoreKg     float64
	CoreMM     float64
	Diameter   float64
	Gross      float64 // reading of our scale, 0 = not weighed yet
	LocationID int64   // 0 = not put away yet
}

// addReel checks one reel and takes it into stock.
func (s *Service) addReel(tx *store.Tx, actor string, d Delivery, in ReelInput) (Reel, error) {
	var zero Reel
	in.SupplierNo = code(in.SupplierNo)
	g, found := s.grades.First(tx, func(g Grade) bool {
		return g.ID == in.GradeID || (in.GradeID == 0 && g.Code == code(in.GradeCode))
	})
	switch {
	case !found && in.GradeID == 0 && in.GradeCode != "":
		return zero, fault.Invalid("grade_id", "There is no grade %s.", code(in.GradeCode))
	case !found || !g.Active:
		return zero, fault.Invalid("grade_id", "Choose a grade that is in use.")
	case in.SupplierNo == "":
		return zero, fault.Invalid("supplier_no", "Enter the reel number of the supplier.")
	case in.Width < 10 || in.Width > 10_000:
		return zero, fault.Invalid("width", "The width must be 10 to 10,000 mm.")
	case !(in.Declared > 0 && in.Declared <= 10_000):
		return zero, fault.Invalid("declared", "The net weight must be above 0 and at most 10,000 kg.")
	case !(in.CoreKg >= 0 && in.CoreKg <= 500) || !(in.CoreMM >= 0 && in.CoreMM <= 1000) || !(in.Diameter >= 0 && in.Diameter <= 3000):
		return zero, fault.Invalid("core_kg", "The core or the diameter is out of range.")
	case in.Diameter > 0 && in.Diameter <= in.CoreMM:
		return zero, fault.Invalid("diameter", "The diameter must be larger than the core.")
	}
	if _, dup := s.reels.First(tx, func(r Reel) bool {
		if r.SupplierNo != in.SupplierNo || r.ParentID != 0 {
			return false
		}
		o, _ := s.deliveries.Get(tx, r.DeliveryID)
		return o.SupplierID == d.SupplierID
	}); dup {
		return zero, fault.Invalid("supplier_no", "Reel %s of this supplier is already here.", in.SupplierNo)
	}
	r := Reel{
		SupplierNo: in.SupplierNo, GradeID: g.ID, Width: in.Width, DeliveryID: d.ID, Declared: round1(in.Declared), CoreKg: round1(in.CoreKg), CoreMM: in.CoreMM,
		RefMM: in.Diameter, RefKg: round1(in.Declared), StartKg: round1(in.Declared), Estimated: true, Status: InStock, ReceivedAt: d.Date, Cost: g.Cost,
	}
	if in.Gross > 0 {
		net := round1(in.Gross - in.CoreKg)
		if net <= 0 {
			return zero, fault.Invalid("gross", "The gross weight is not more than the core.")
		}
		r.RefKg, r.StartKg, r.Weighed, r.Estimated = net, net, true, false
	}
	if in.LocationID != 0 {
		l, err := s.place(tx, r, in.LocationID)
		if err != nil {
			return zero, err
		}
		r.LocationID = l.ID
	}
	if err := s.reels.Insert(tx, &r); err != nil {
		return zero, err
	}
	if err := s.book(tx, actor, &r, MoveReceipt, r.StartKg, 0, d.Note); err != nil {
		return zero, err
	}
	if err := s.reels.Update(tx, &r); err != nil {
		return zero, err
	}
	return r, s.audit.Add(tx, actor, "received", "reel", r.ID, fmt.Sprintf("%s, %d mm, %g kg", g.Code, r.Width, r.Net))
}

func (s *Service) openDelivery(tx *store.Tx, id int64) (Delivery, error) {
	d, err := s.deliveries.Get(tx, id)
	if err == nil && d.Closed {
		err = fault.Invalid("", "This delivery is closed.")
	}
	return d, err
}

// AddReel takes one reel of an open delivery into stock.
func (s *Service) AddReel(actor string, deliveryID int64, in ReelInput) (r Reel, err error) {
	err = s.db.Update(func(tx *store.Tx) error {
		d, err := s.openDelivery(tx, deliveryID)
		if err != nil {
			return err
		}
		r, err = s.addReel(tx, actor, d, in)
		return err
	})
	return r, err
}

// importColumns are the columns of a reel list. The first four are required.
var importColumns = []string{"supplier_no", "grade", "width_mm", "net_kg", "core_kg", "core_mm", "diameter_mm"}

// ImportReels reads the reel list of a supplier as CSV with a header line, and
// takes all reels in, or none when a line is wrong.
func (s *Service) ImportReels(actor string, deliveryID int64, raw []byte) (n int, err error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	raw = bytes.ReplaceAll(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\r"), []byte("\n"))
	rd := csv.NewReader(bytes.NewReader(raw))
	if first, _, _ := bytes.Cut(raw, []byte("\n")); bytes.Count(first, []byte(";")) > bytes.Count(first, []byte(",")) {
		rd.Comma = ';'
	}
	rd.TrimLeadingSpace = true
	head, err := rd.Read()
	if err != nil {
		return 0, fault.Invalid("file", "The file is empty or not a CSV file.")
	}
	at := map[string]int{}
	for i, h := range head {
		at[strings.ToLower(strings.TrimSpace(h))] = i
	}
	for _, c := range importColumns[:4] {
		if _, ok := at[c]; !ok {
			return 0, fault.Invalid("file", "The column %s is missing. The first line must name the columns: %s.", c, strings.Join(importColumns, ", "))
		}
	}
	err = s.db.Update(func(tx *store.Tx) error {
		d, err := s.openDelivery(tx, deliveryID)
		if err != nil {
			return err
		}
		for {
			rec, err := rd.Read()
			if errors.Is(err, io.EOF) {
				break
			}
			line, _ := rd.FieldPos(0)
			if err != nil {
				return fault.Invalid("file", "The file could not be read: %v.", err)
			}
			if n++; n > 2000 {
				return fault.Invalid("file", "The file has more than 2,000 reels.")
			}
			bad := ""
			number := func(name string) float64 {
				i, ok := at[name]
				if !ok || strings.TrimSpace(rec[i]) == "" {
					return 0
				}
				// A decimal comma is possible only in a file separated by semicolons.
				v, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(rec[i]), ",", ".", 1), 64)
				if err != nil {
					bad = name
				}
				return v
			}
			in := ReelInput{SupplierNo: rec[at["supplier_no"]], GradeCode: rec[at["grade"]], Declared: number("net_kg"), CoreKg: number("core_kg"), CoreMM: number("core_mm"), Diameter: number("diameter_mm")}
			width := number("width_mm")
			if in.Width = int64(width); float64(in.Width) != width {
				bad = "width_mm"
			}
			if bad != "" {
				return fault.Invalid("file", "Line %d: %s is not a valid number.", line, bad)
			}
			if strings.TrimSpace(in.GradeCode) == "" {
				return fault.Invalid("file", "Line %d: the grade is missing.", line)
			}
			if _, err := s.addReel(tx, actor, d, in); err != nil {
				if f, ok := fault.As(err); ok {
					return fault.Invalid("file", "Line %d: %s", line, f.Message)
				}
				return err
			}
		}
		if n == 0 {
			return fault.Invalid("file", "The file has no reels.")
		}
		return s.audit.Add(tx, actor, "reel list imported", "delivery", deliveryID, fmt.Sprintf("%d reels", n))
	})
	return n, err
}

// CloseDelivery ends the receipt. Reels that are too light need a claim number,
// or a note why there is no claim.
func (s *Service) CloseDelivery(actor string, id int64, claim string) error {
	return s.db.Update(func(tx *store.Tx) error {
		d, err := s.openDelivery(tx, id)
		if err != nil {
			return err
		}
		r := s.deliveryRow(tx, d)
		if r.Reels == 0 {
			return fault.Invalid("", "The delivery has no reels.")
		}
		if r.Unweighed > 0 && claim == "" {
			return fault.Invalid("claim", "%d reel(s) were not weighed. Weigh them, or write down why not.", r.Unweighed)
		}
		if r.Short > 0 && claim == "" {
			return fault.Invalid("claim", "%d reel(s) are %g kg too light in all. Enter the claim number, or why there is no claim.", r.Short, round1(r.ShortKg))
		}
		d.Closed, d.Claim = true, claim
		if err := s.deliveries.Update(tx, &d); err != nil {
			return err
		}
		return s.audit.Add(tx, actor, "closed", "delivery", id, fmt.Sprintf("%d reels, %g kg declared, %g kg received. %s", r.Reels, round1(r.Declared), round1(r.Received), claim))
	})
}
