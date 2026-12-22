package handlers

import (
	"fmt"
	"strconv"

	"zenvosoft.com/paper-reel-inventory-system/internal/domain"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/web"
)

var jobStates = []web.Option{
	{Value: domain.JobOpen, Label: "Open"}, {Value: domain.JobRunning, Label: "Running"}, {Value: domain.JobDone, Label: "Done"}, {Value: domain.JobCancelled, Label: "Cancelled"}, {Value: "all", Label: "All"},
}

func (s *server) jobList(c *web.Ctx) error {
	rows, err := s.svc.Jobs(c.Query("q"), c.Query("state"))
	if err != nil {
		return err
	}
	d := listPage{F: query(c, "q", "state"), Opt: map[string][]web.Option{"state": jobStates}}
	d.Rows, d.Pager = web.Paginate(c, rows, 25)
	return c.Render("jobs", "Jobs", d)
}

type jobPage struct {
	domain.JobView
	Trim int64 // mm a reel may be wider than the job
}

// MaxWidth is the widest reel that is offered.
func (p jobPage) MaxWidth() int64 { return p.Width + p.Trim }

func (s *server) jobView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.JobByID(id)
	if err != nil {
		return err
	}
	cfg, err := s.svc.Settings()
	if err != nil {
		return err
	}
	return c.Render("job", "Job "+v.Number, jobPage{JobView: v, Trim: cfg.MaxTrim})
}

func (s *server) jobForm(f *web.Form, id int64) (editPage, error) {
	d := editPage{F: f, Title: "Add job", Action: "/jobs/new", Back: "/jobs", New: true}
	if id != 0 {
		d.Title, d.Action, d.Back, d.New = "Edit job", path("/jobs/%d/edit", id), path("/jobs/%d", id), false
	}
	var err error
	d.Opt, err = s.options("grade", "machine")
	return d, err
}

func readJob(f *web.Form) domain.Job {
	return domain.Job{
		Number: f.Text("number", "Job number", 30, true), Customer: f.Text("customer", "Customer", 100, false), GradeID: f.ID("grade_id", "Grade", true), Width: f.Int("width", "Width", 10, 10_000, true),
		Metres: f.Float("metres", "Metres", 1, 10_000_000, true), WastePct: f.Float("waste_pct", "Waste", 0, 100, false), MachineID: f.ID("machine_id", "Machine", true), Due: f.Date("due", "Date", true),
	}
}

func (s *server) jobNew(c *web.Ctx) error {
	cfg, err := s.svc.Settings()
	if err != nil {
		return err
	}
	d, err := s.jobForm(web.NewForm(map[string]string{"waste_pct": web.FormatFloat(cfg.WastePct)}), 0)
	if err != nil {
		return err
	}
	return c.Render("job_form", d.Title, d)
}

func (s *server) jobCreate(c *web.Ctx) error {
	f := c.Form()
	in := readJob(f)
	d, err := s.jobForm(f, 0)
	if err != nil {
		return err
	}
	return submit(c, "job_form", d, func() (string, string, error) {
		id, err := s.svc.SaveJob(c.Actor(), 0, in)
		return path("/jobs/%d", id), "Job added. Reserve reels for it now.", err
	})
}

func (s *server) jobEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.JobByID(id)
	if err != nil {
		return err
	}
	d, err := s.jobForm(web.NewForm(map[string]string{
		"number": v.Number, "customer": v.Customer, "grade_id": web.IDString(v.GradeID), "width": whole(v.Width), "metres": web.FormatFloat(v.Metres),
		"waste_pct": web.FormatFloat(v.WastePct), "machine_id": web.IDString(v.MachineID), "due": web.FormatDate(v.Due),
	}), id)
	if err != nil {
		return err
	}
	return c.Render("job_form", d.Title, d)
}

func (s *server) jobUpdate(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	in := readJob(f)
	d, err := s.jobForm(f, id)
	if err != nil {
		return err
	}
	return submit(c, "job_form", d, func() (string, string, error) {
		_, err := s.svc.SaveJob(c.Actor(), id, in)
		return path("/jobs/%d", id), "Job saved.", err
	})
}

func (s *server) jobReserve(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	var ids []int64
	for _, v := range f.Values["reel"] {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			f.Fail("reel", "Choose reels from the list.")
			break
		}
		ids = append(ids, n)
	}
	return path("/jobs/%d", id), fmt.Sprintf("%d reel(s) reserved.", len(ids)), func() error { return s.svc.Reserve(c.Actor(), id, ids) }
}

func (s *server) jobEnd(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	to := f.Get("to")
	return path("/jobs/%d", id), "The job is " + to + ". Its reels are free.", func() error { return s.svc.EndJob(c.Actor(), id, to) }
}

var deliveryStates = []web.Option{{Value: "open", Label: "Open"}, {Value: "short", Label: "With reels that are too light"}}

func (s *server) deliveryList(c *web.Ctx) error {
	rows, err := s.svc.Deliveries(c.Query("q"), c.Query("state"))
	if err != nil {
		return err
	}
	d := listPage{F: query(c, "q", "state"), Opt: map[string][]web.Option{"state": deliveryStates}}
	d.Rows, d.Pager = web.Paginate(c, rows, 25)
	return c.Render("deliveries", "Deliveries", d)
}

func (s *server) deliveryNew(c *web.Ctx) error {
	d := editPage{F: web.NewForm(map[string]string{"date": web.FormatDate(domain.Today())}), Title: "New delivery", Action: "/deliveries/new", Back: "/deliveries"}
	var err error
	if d.Opt, err = s.options("supplier"); err != nil {
		return err
	}
	return c.Render("delivery_form", d.Title, d)
}

func (s *server) deliveryCreate(c *web.Ctx) error {
	f := c.Form()
	in := domain.Delivery{SupplierID: f.ID("supplier_id", "Supplier", true), Note: f.Text("note", "Delivery note", 40, true), Order: f.Text("order", "Purchase order", 40, false), Date: f.Date("date", "Date", true)}
	d := editPage{F: f, Title: "New delivery", Action: "/deliveries/new", Back: "/deliveries"}
	var err error
	if d.Opt, err = s.options("supplier"); err != nil {
		return err
	}
	return submit(c, "delivery_form", d, func() (string, string, error) {
		id, err := s.svc.CreateDelivery(c.Actor(), in)
		return path("/deliveries/%d", id), "Delivery opened. Add the reels.", err
	})
}

type deliveryPage struct {
	domain.DeliveryView
	F   *web.Form
	Opt map[string][]web.Option
}

func (s *server) deliveryPage(f *web.Form, id int64) (d deliveryPage, err error) {
	d.F = f
	if d.DeliveryView, err = s.svc.DeliveryByID(id); err != nil {
		return d, err
	}
	d.Opt, err = s.options("grade", "location")
	return d, err
}

func (s *server) deliveryView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	// The next reel of a load is usually of the same kind.
	d, err := s.deliveryPage(query(c, "grade_id", "width", "core_kg", "core_mm", "diameter", "location_id"), id)
	if err != nil {
		return err
	}
	return c.Render("delivery", "Delivery "+d.Note, d)
}

func (s *server) deliveryAdd(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	in := domain.ReelInput{
		SupplierNo: f.Text("supplier_no", "Reel number of the supplier", 40, true), GradeID: f.ID("grade_id", "Grade", true), Width: f.Int("width", "Width", 10, 10_000, true),
		Declared: f.Float("declared", "Net weight on the label", 1, 10_000, true), CoreKg: f.Float("core_kg", "Core weight", 0, 500, true), CoreMM: f.Float("core_mm", "Core diameter", 0, 1000, false),
		Diameter: f.Float("diameter", "Reel diameter", 0, 3000, false), Gross: f.Float("gross", "Gross weight", 0, 20_000, false), LocationID: f.ID("location_id", "Location", false),
	}
	if f.OK() {
		r, err := s.svc.AddReel(c.Actor(), id, in)
		if err == nil {
			keep := web.NewForm(nil).Values
			for _, n := range []string{"grade_id", "width", "core_kg", "core_mm", "diameter", "location_id"} {
				keep.Set(n, f.Get(n))
			}
			return c.Redirect(path("/deliveries/%d", id)+"?"+keep.Encode(), "ok", r.Number()+" added.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d, err := s.deliveryPage(f, id)
	if err != nil {
		return err
	}
	return c.RenderInvalid("delivery", "Delivery "+d.Note, d)
}

func (s *server) deliveryImport(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	raw := []byte(c.Form().Values.Get("text"))
	if len(raw) == 0 {
		if raw, err = c.Upload("file"); err != nil {
			return err
		}
	}
	n, err := s.svc.ImportReels(c.Actor(), id, raw)
	if err != nil {
		return err
	}
	return c.Redirect(path("/deliveries/%d", id), "ok", fmt.Sprintf("%d reel(s) taken in. Weigh them and put them away.", n))
}

func (s *server) deliveryClose(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	claim := f.Text("claim", "Claim", 200, false)
	return path("/deliveries/%d", id), "Delivery closed.", func() error { return s.svc.CloseDelivery(c.Actor(), id, claim) }
}

type countsPage struct {
	Rows  []domain.CountRow
	Zones []web.Option
	Pager web.Pager
}

func (s *server) countList(c *web.Ctx) error {
	rows, zones, err := s.svc.Counts()
	if err != nil {
		return err
	}
	d := countsPage{}
	for _, z := range zones {
		if z != "" {
			d.Zones = append(d.Zones, web.Option{Value: z, Label: z})
		}
	}
	d.Rows, d.Pager = web.Paginate(c, rows, 25)
	return c.Render("counts", "Stock counts", d)
}

func (s *server) countStart(c *web.Ctx) error {
	id, err := s.svc.StartCount(c.Actor(), c.Form().Get("zone"))
	if err != nil {
		return err
	}
	return c.Redirect(path("/counts/%d", id), "ok", "Count started. Scan every reel.")
}

type countPage struct {
	domain.CountView
	F *web.Form
}

func (s *server) countView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.CountByID(id)
	if err != nil {
		return err
	}
	return c.Render("count", v.Title(), countPage{CountView: v, F: query(c, "location")})
}

func (s *server) countScan(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	location, reel := f.Text("location", "Location", 40, true), f.Text("reel", "Reel", 40, true)
	if f.OK() {
		finding, err := s.svc.ScanReel(c.Actor(), id, reel, location)
		if err == nil {
			if finding == "" {
				finding = "As expected"
			}
			keep := web.NewForm(map[string]string{"location": location}).Values
			return c.Redirect(path("/counts/%d", id)+"?"+keep.Encode(), "ok", reel+": "+finding+".")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	v, err := s.svc.CountByID(id)
	if err != nil {
		return err
	}
	f.Values.Set("reel", "")
	return c.RenderInvalid("count", v.Title(), countPage{CountView: v, F: f})
}

func (s *server) countClose(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	lost, err := s.svc.CloseCount(c.Actor(), id)
	if err != nil {
		return err
	}
	return c.Redirect(path("/counts/%d", id), "ok", fmt.Sprintf("Count closed. %d reel(s) are missing.", lost))
}
