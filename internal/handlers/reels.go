package handlers

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"zenvosoft.com/paper-reel-inventory-system/internal/domain"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/fault"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/web"
)

var reelStates = []web.Option{
	{Value: "full", Label: "Full"}, {Value: "part", Label: "Part used"}, {Value: "stub", Label: "Stubs, too small to use"}, {Value: "free", Label: "Free to reserve"},
	{Value: domain.Mounted, Label: "On a machine"}, {Value: domain.OnHold, Label: "On hold"}, {Value: "retest", Label: "To be checked again"}, {Value: domain.Missing, Label: "Missing"},
	{Value: domain.Empty, Label: "Used up"}, {Value: domain.Slit, Label: "Slit"}, {Value: domain.Scrapped, Label: "Scrapped"}, {Value: domain.Returned, Label: "Returned"}, {Value: "all", Label: "All"},
}

func (s *server) gradeOptions() ([]web.Option, error) {
	rows, err := s.svc.Grades(true)
	out := make([]web.Option, 0, len(rows))
	for _, g := range rows {
		out = append(out, web.Option{Value: web.IDString(g.ID), Label: g.Label()})
	}
	return out, err
}

func (s *server) locationOptions() ([]web.Option, error) {
	rows, err := s.svc.Locations(true)
	out := make([]web.Option, 0, len(rows))
	for _, l := range rows {
		label := l.Code
		if l.Capacity > 0 {
			label = fmt.Sprintf("%s (%d of %d)", l.Code, l.Reels, l.Capacity)
		}
		out = append(out, web.Option{Value: web.IDString(l.ID), Label: label})
	}
	return out, err
}

func (s *server) machineOptions() ([]web.Option, error) {
	rows, err := s.svc.Machines(true)
	out := make([]web.Option, 0, len(rows))
	for _, m := range rows {
		out = append(out, web.Option{Value: web.IDString(m.ID), Label: m.Label()})
	}
	return out, err
}

// options collects several lists of choices by name.
func (s *server) options(names ...string) (map[string][]web.Option, error) {
	out := map[string][]web.Option{}
	for _, n := range names {
		var err error
		switch n {
		case "grade":
			out[n], err = s.gradeOptions()
		case "location":
			out[n], err = s.locationOptions()
		case "machine":
			out[n], err = s.machineOptions()
		case "job":
			var rows []domain.JobRow
			rows, err = s.svc.Jobs("", "")
			for _, j := range rows {
				out[n] = append(out[n], web.Option{Value: web.IDString(j.ID), Label: fmt.Sprintf("%s, %s %d mm", j.Number, j.Grade.Code, j.Width)})
			}
		case "supplier":
			var rows []domain.Supplier
			rows, err = s.svc.Suppliers(true)
			for _, x := range rows {
				out[n] = append(out[n], web.Option{Value: web.IDString(x.ID), Label: x.Name})
			}
		}
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func queryInt(c *web.Ctx, name string) int64 {
	n, err := strconv.ParseInt(c.Query(name), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func (s *server) reelRows(c *web.Ctx) ([]domain.ReelRow, error) {
	return s.svc.Reels(domain.ReelFilter{
		Q: c.Query("q"), State: c.Query("state"), GradeID: queryInt(c, "grade"), Location: queryInt(c, "location"), MinWidth: queryInt(c, "min_width"), MaxWidth: queryInt(c, "max_width"),
	})
}

func (s *server) reelList(c *web.Ctx) error {
	rows, err := s.reelRows(c)
	if err != nil {
		return err
	}
	d := listPage{F: query(c, "q", "state", "grade", "location", "min_width", "max_width"), Export: exportLink(c, "/reels/export.csv")}
	if d.Opt, err = s.options("grade", "location"); err != nil {
		return err
	}
	d.Opt["state"] = reelStates
	kg := 0.0
	for _, r := range rows {
		kg += r.Net
	}
	d.X = kg
	d.Rows, d.Pager = web.Paginate(c, rows, 25)
	return c.Render("reels", "Reels", d)
}

func (s *server) reelExport(c *web.Ctx) error {
	rows, err := s.reelRows(c)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{
			r.Number(), r.SupplierNo, r.Grade.Code, web.FormatFloat(r.Grade.GSM), whole(r.Width), kilo(r.Net), kilo(r.Gross()), kilo(r.Metres), kilo(r.StartKg), r.StatusText(),
			r.Place(), r.Job.Number, web.FormatDate(r.ReceivedAt), money(r.Value()), strconv.FormatBool(r.Estimated),
		})
	}
	return c.CSV("reels.csv", []string{
		"reel", "supplier_no", "grade", "gsm", "width_mm", "net_kg", "gross_kg", "metres", "first_net_kg", "status", "place", "job", "received", "value", "estimated",
	}, out)
}

// reelFind opens the page of a scanned reel.
func (s *server) reelFind(c *web.Ctx) error {
	id, err := s.svc.FindReel(c.Query("reel"))
	if f, ok := fault.As(err); ok {
		return c.Redirect("/reels", "error", f.Message)
	}
	if err != nil {
		return err
	}
	return c.Redirect(path("/reels/%d", id), "ok", "")
}

type reelPage struct {
	domain.ReelView
	Opt      map[string][]web.Option
	Settings domain.Settings
}

func (s *server) reelView(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d := reelPage{}
	if d.ReelView, err = s.svc.ReelByID(id); err != nil {
		return err
	}
	if d.Opt, err = s.options("location"); err != nil {
		return err
	}
	if d.Settings, err = s.svc.Settings(); err != nil {
		return err
	}
	return c.Render("reel", d.Number(), d)
}

type labelPage struct {
	domain.ReelView
	Bars    []domain.Bar
	Bars128 int // width of the barcode in modules
	Printed time.Time
}

func (s *server) reelLabel(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	v, err := s.svc.ReelByID(id)
	if err != nil {
		return err
	}
	d := labelPage{ReelView: v, Printed: time.Now()}
	d.Bars, d.Bars128 = domain.Barcode(v.Number())
	return c.Render("label", "Label "+v.Number(), d)
}

func (s *server) reelMove(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	to := f.ID("location_id", "Location", true)
	return path("/reels/%d", id), "Reel moved.", func() error { return s.svc.MoveReel(c.Actor(), id, to) }
}

func (s *server) reelWeigh(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	gross, dia := f.Float("gross", "Gross weight", 0.1, 20_000, true), f.Float("diameter", "Diameter", 0, 3000, false)
	return path("/reels/%d", id), "Weight booked.", func() error { return s.svc.Weigh(c.Actor(), id, gross, dia) }
}

func (s *server) reelStrip(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	kg, reason := f.Float("kg", "Weight", 0.1, 10_000, true), f.Text("reason", "Reason", 200, true)
	return path("/reels/%d", id), "Removed layers booked.", func() error { return s.svc.Strip(c.Actor(), id, kg, reason) }
}

func (s *server) reelHold(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	hold, reason := f.Get("to") == "hold", f.Text("reason", "Reason", 200, true)
	message := "The reel can be used again."
	if hold {
		message = "The reel is on hold."
	}
	return path("/reels/%d", id), message, func() error { return s.svc.Hold(c.Actor(), id, hold, reason) }
}

func (s *server) reelCheck(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	moisture, note := f.Float("moisture", "Moisture", 0, 100, false), f.Text("note", "Note", 300, false)
	if err := formFault(f); err != nil {
		return err
	}
	failed, err := s.svc.CheckReel(c.Actor(), id, moisture, f.Get("result") == "pass", note)
	if err != nil {
		return err
	}
	if failed {
		return c.Redirect(path("/reels/%d", id), "ok", "Check recorded. The reel failed and is on hold.")
	}
	return c.Redirect(path("/reels/%d", id), "ok", "Check passed.")
}

func (s *server) reelSlit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	text, core, to := f.Text("widths", "Widths", 200, true), f.Float("core_kg", "Core weight", 0, 500, false), f.ID("location_id", "Location", true)
	var widths []int64
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '+' }) {
		n, err := strconv.ParseInt(w, 10, 64)
		if err != nil || n > 10_000 {
			f.Fail("widths", "Enter the widths in whole millimetres, separated by commas.")
			break
		}
		widths = append(widths, n)
	}
	if err := formFault(f); err != nil {
		return err
	}
	ids, err := s.svc.SlitReel(c.Actor(), id, widths, core, to)
	if err != nil {
		return err
	}
	return c.Redirect(path("/reels/%d", id), "ok", fmt.Sprintf("Slit into %d reel(s). Print their labels, and weigh them when you can.", len(ids)))
}

func (s *server) reelUnreserve(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	to := path("/reels/%d", id)
	if job := f.ID("job", "Job", false); job > 0 {
		to = path("/jobs/%d", job)
	}
	return to, "The reel is free again.", func() error { return s.svc.Unreserve(c.Actor(), id) }
}

func (s *server) reelEnd(c *web.Ctx, f *web.Form, id int64) (string, string, func() error) {
	how, reason := f.Get("how"), f.Text("reason", "Reason", 200, true)
	return path("/reels/%d", id), "The reel is off the books.", func() error { return s.svc.End(c.Actor(), id, how, reason) }
}

type floorPage struct {
	Boards []domain.Board
	F      *web.Form
	Opt    map[string][]web.Option
}

func (s *server) floorPage(f *web.Form) (d floorPage, err error) {
	d.F = f
	if d.Boards, err = s.svc.Boards(); err != nil {
		return d, err
	}
	d.Opt, err = s.options("machine", "job")
	return d, err
}

func (s *server) floor(c *web.Ctx) error {
	d, err := s.floorPage(query(c, "reel", "machine_id", "job_id"))
	if err != nil {
		return err
	}
	return c.Render("floor", "Machines", d)
}

func (s *server) mount(c *web.Ctx) error {
	f := c.Form()
	reel, machine, job := f.Text("reel", "Reel", 40, true), f.ID("machine_id", "Machine", true), f.ID("job_id", "Job", false)
	if f.OK() {
		_, err := s.svc.Mount(c.Actor(), reel, machine, job)
		if err == nil {
			return c.Redirect("/floor", "ok", "Reel mounted.")
		}
		if !f.Absorb(err) {
			return err
		}
	}
	d, err := s.floorPage(f)
	if err != nil {
		return err
	}
	return c.RenderInvalid("floor", "Machines", d)
}

var methods = []web.Option{
	{Value: domain.ByScale, Label: "Weighed on the scale"}, {Value: domain.ByDiameter, Label: "Diameter measured"},
	{Value: domain.ByMetres, Label: "Only the counter of the machine"}, {Value: domain.ByEmpty, Label: "The reel is used up"},
}

func (s *server) offPage(f *web.Form, id int64) (editPage, error) {
	v, err := s.svc.ReelByID(id)
	if err != nil {
		return editPage{}, err
	}
	opt, err := s.options("location")
	if err != nil {
		return editPage{}, err
	}
	opt["method"] = methods
	return editPage{F: f, Title: "Take off " + v.Number(), Action: path("/reels/%d/off", id), Back: "/floor", Opt: opt, X: v}, nil
}

func (s *server) offForm(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	d, err := s.offPage(web.NewForm(map[string]string{"method": domain.ByScale}), id)
	if err != nil {
		return err
	}
	return c.Render("off", d.Title, d)
}

func (s *server) offSave(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	f := c.Form()
	in := domain.Dismount{
		Method: f.Choice("method", "Method", methods, true), Gross: f.Float("gross", "Gross weight", 0, 20_000, false), Diameter: f.Float("diameter", "Diameter", 0, 3000, false),
		Metres: f.Float("metres", "Metres", 0, 1_000_000, false), StripKg: f.Float("strip_kg", "Removed layers", 0, 10_000, false), LocationID: f.ID("location_id", "Location", false),
	}
	d, err := s.offPage(f, id)
	if err != nil {
		return err
	}
	return submit(c, "off", d, func() (string, string, error) {
		run, err := s.svc.TakeOff(c.Actor(), id, in)
		message := fmt.Sprintf("Booked: %g kg used.", run.UsedKg())
		if run.Odd() {
			message += fmt.Sprintf(" This is %+.1f %% against the counter. Check the core weight, the basis weight and the reading.", run.Variance())
		}
		return path("/reels/%d", id), message, err
	})
}

type apiReel struct {
	Number     string  `json:"number"`
	SupplierNo string  `json:"supplier_no"`
	Grade      string  `json:"grade"`
	GSM        float64 `json:"gsm"`
	Width      int64   `json:"width_mm"`
	Net        float64 `json:"net_kg"`
	Core       float64 `json:"core_kg"`
	Metres     float64 `json:"metres"`
	Status     string  `json:"status"`
	Place      string  `json:"place"`
	Job        string  `json:"job,omitempty"`
	PartUsed   bool    `json:"part_used"`
	Estimated  bool    `json:"estimated"`
}

func reelJSON(r domain.ReelRow) apiReel {
	return apiReel{
		Number: r.Number(), SupplierNo: r.SupplierNo, Grade: r.Grade.Code, GSM: r.Grade.GSM, Width: r.Width, Net: r.Net, Core: r.CoreKg, Metres: float64(int64(r.Metres + 0.5)),
		Status: r.Status, Place: r.Place(), Job: r.Job.Number, PartUsed: r.Used, Estimated: r.Estimated,
	}
}

func (s *server) apiReels(c *web.Ctx) error {
	rows, err := s.reelRows(c)
	if err != nil {
		return err
	}
	rows, pager := web.Paginate(c, rows, 200)
	out := make([]apiReel, 0, len(rows))
	for _, r := range rows {
		out = append(out, reelJSON(r))
	}
	return c.JSON(200, map[string]any{"reels": out, "page": pager.Page, "pages": pager.Pages, "total": pager.Total})
}

func (s *server) sendReel(c *web.Ctx, id int64) error {
	v, err := s.svc.ReelByID(id)
	if err != nil {
		return err
	}
	return c.JSON(200, reelJSON(v.ReelRow))
}

func (s *server) apiReel(c *web.Ctx) error {
	id, err := s.svc.FindReel(c.R.PathValue("number"))
	if err != nil {
		return err
	}
	return s.sendReel(c, id)
}

// apiWeigh takes the reading of a scale.
func (s *server) apiWeigh(c *web.Ctx) error {
	var in struct {
		Gross    float64 `json:"gross_kg"`
		Diameter float64 `json:"diameter_mm"`
	}
	return s.apiChange(c, &in, func(id int64) error {
		if in.Gross <= 0 || in.Gross > 20_000 || in.Diameter < 0 || in.Diameter > 3000 {
			return fault.Invalid("gross_kg", "Send gross_kg above 0 and at most 20000.")
		}
		return s.svc.Weigh(c.Actor(), id, in.Gross, in.Diameter)
	})
}

func (s *server) apiMove(c *web.Ctx) error {
	var in struct {
		Location string `json:"location"`
	}
	return s.apiChange(c, &in, func(id int64) error {
		l, err := s.svc.LocationByCode(in.Location)
		if err != nil {
			return err
		}
		return s.svc.MoveReel(c.Actor(), id, l.ID)
	})
}

func (s *server) apiMount(c *web.Ctx) error {
	var in struct {
		Machine string `json:"machine"`
		Job     string `json:"job"`
	}
	return s.apiChange(c, &in, func(id int64) error {
		machines, err := s.svc.Machines(true)
		if err != nil {
			return err
		}
		var machine, job int64
		for _, m := range machines {
			if strings.EqualFold(m.Code, in.Machine) {
				machine = m.ID
			}
		}
		if in.Job != "" {
			jobs, err := s.svc.Jobs("", "")
			if err != nil {
				return err
			}
			for _, j := range jobs {
				if strings.EqualFold(j.Number, in.Job) {
					job = j.ID
				}
			}
			if job == 0 {
				return fault.Invalid("job", "There is no open job %s.", in.Job)
			}
		}
		_, err = s.svc.Mount(c.Actor(), fmt.Sprintf("R%d", id), machine, job)
		return err
	})
}

func (s *server) apiOff(c *web.Ctx) error {
	var in struct {
		Method   string  `json:"method"`
		Gross    float64 `json:"gross_kg"`
		Diameter float64 `json:"diameter_mm"`
		Metres   float64 `json:"metres"`
		Strip    float64 `json:"strip_kg"`
		Location string  `json:"location"`
	}
	return s.apiChange(c, &in, func(id int64) error {
		if in.Metres < 0 || in.Metres > 1_000_000 {
			return fault.Invalid("metres", "The metres are out of range.")
		}
		x := domain.Dismount{Method: in.Method, Gross: in.Gross, Diameter: in.Diameter, Metres: in.Metres, StripKg: in.Strip}
		if in.Location != "" {
			l, err := s.svc.LocationByCode(in.Location)
			if err != nil {
				return err
			}
			x.LocationID = l.ID
		}
		_, err := s.svc.TakeOff(c.Actor(), id, x)
		return err
	})
}

// apiChange reads the request, changes the reel of the address and answers with
// its new state.
func (s *server) apiChange(c *web.Ctx, in any, run func(id int64) error) error {
	id, err := s.svc.FindReel(c.R.PathValue("number"))
	if err != nil {
		return err
	}
	if err := c.ReadJSON(in); err != nil {
		return err
	}
	if err := run(id); err != nil {
		return err
	}
	return s.sendReel(c, id)
}

type apiStockRow struct {
	Grade    string  `json:"grade"`
	Width    int64   `json:"width_mm"`
	Reels    int     `json:"reels"`
	PartUsed int     `json:"part_used"`
	Kg       float64 `json:"kg"`
	Reserved float64 `json:"reserved_kg"`
	Metres   float64 `json:"metres"`
}

func (s *server) apiStock(c *web.Ctx) error {
	rows, err := s.svc.Stock()
	if err != nil {
		return err
	}
	out := []apiStockRow{}
	for _, g := range rows {
		for _, w := range g.Widths {
			out = append(out, apiStockRow{g.Grade.Code, w.Width, w.Full + w.Part, w.Part, float64(int64(w.Kg()*10+0.5)) / 10, float64(int64(w.Reserved*10+0.5)) / 10, float64(int64(w.Metres() + 0.5))})
		}
	}
	return c.JSON(200, map[string]any{"stock": out})
}
