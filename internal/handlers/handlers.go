// Package handlers connects the web pages and the API to the domain.
package handlers

import (
	"fmt"
	"time"

	"zenvosoft.com/paper-reel-inventory-system/internal/domain"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/auth"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/web"
)

type server struct {
	svc *domain.Service
}

// Register adds every route of the application.
func Register(app *web.App, svc *domain.Service) {
	s := &server{svc: svc}

	app.Page("GET /dashboard", auth.Viewer, s.dashboard)

	app.Page("GET /floor", auth.Viewer, s.floor)
	app.Page("POST /floor/mount", auth.Operator, s.mount)
	app.Page("GET /reels/{id}/off", auth.Operator, s.offForm)
	app.Page("POST /reels/{id}/off", auth.Operator, s.offSave)

	app.Page("GET /reels", auth.Viewer, s.reelList)
	app.Page("GET /reels/export.csv", auth.Viewer, s.reelExport)
	app.Page("GET /reels/find", auth.Viewer, s.reelFind)
	app.Page("GET /reels/{id}", auth.Viewer, s.reelView)
	app.Page("GET /reels/{id}/label", auth.Viewer, s.reelLabel)
	app.Page("POST /reels/{id}/move", auth.Operator, act(s.reelMove))
	app.Page("POST /reels/{id}/weigh", auth.Operator, act(s.reelWeigh))
	app.Page("POST /reels/{id}/strip", auth.Operator, act(s.reelStrip))
	app.Page("POST /reels/{id}/hold", auth.Operator, act(s.reelHold))
	app.Page("POST /reels/{id}/check", auth.Operator, s.reelCheck)
	app.Page("POST /reels/{id}/slit", auth.Operator, s.reelSlit)
	app.Page("POST /reels/{id}/unreserve", auth.Operator, act(s.reelUnreserve))
	app.Page("POST /reels/{id}/end", auth.Supervisor, act(s.reelEnd))

	app.Page("GET /stock", auth.Viewer, s.stock)
	app.Page("GET /stock/export.csv", auth.Viewer, s.stockExport)
	app.Page("GET /usage", auth.Viewer, s.usage)
	app.Page("GET /usage/export.csv", auth.Viewer, s.usageExport)
	app.Page("GET /ledger", auth.Viewer, s.ledger)
	app.Page("GET /ledger/export.csv", auth.Viewer, s.ledgerExport)

	app.Page("GET /jobs", auth.Viewer, s.jobList)
	app.Page("GET /jobs/new", auth.Operator, s.jobNew)
	app.Page("POST /jobs/new", auth.Operator, s.jobCreate)
	app.Page("GET /jobs/{id}", auth.Viewer, s.jobView)
	app.Page("GET /jobs/{id}/edit", auth.Operator, s.jobEdit)
	app.Page("POST /jobs/{id}/edit", auth.Operator, s.jobUpdate)
	app.Page("POST /jobs/{id}/reserve", auth.Operator, act(s.jobReserve))
	app.Page("POST /jobs/{id}/end", auth.Operator, act(s.jobEnd))

	app.Page("GET /deliveries", auth.Viewer, s.deliveryList)
	app.Page("GET /deliveries/new", auth.Operator, s.deliveryNew)
	app.Page("POST /deliveries/new", auth.Operator, s.deliveryCreate)
	app.Page("GET /deliveries/{id}", auth.Viewer, s.deliveryView)
	app.Page("POST /deliveries/{id}/reels", auth.Operator, s.deliveryAdd)
	app.Page("POST /deliveries/{id}/import", auth.Operator, s.deliveryImport)
	app.Page("POST /deliveries/{id}/close", auth.Operator, act(s.deliveryClose))

	app.Page("GET /counts", auth.Viewer, s.countList)
	app.Page("POST /counts", auth.Operator, s.countStart)
	app.Page("GET /counts/{id}", auth.Viewer, s.countView)
	app.Page("POST /counts/{id}/scan", auth.Operator, s.countScan)
	app.Page("POST /counts/{id}/close", auth.Supervisor, s.countClose)

	app.Page("GET /locations", auth.Viewer, s.locationList)
	app.Page("GET /locations/new", auth.Supervisor, s.locationNew)
	app.Page("POST /locations/new", auth.Supervisor, s.locationCreate)
	app.Page("GET /locations/{id}/edit", auth.Supervisor, s.locationEdit)
	app.Page("POST /locations/{id}/edit", auth.Supervisor, s.locationUpdate)
	app.Page("GET /grades", auth.Viewer, s.gradeList)
	app.Page("GET /grades/new", auth.Supervisor, s.gradeNew)
	app.Page("POST /grades/new", auth.Supervisor, s.gradeCreate)
	app.Page("GET /grades/{id}/edit", auth.Supervisor, s.gradeEdit)
	app.Page("POST /grades/{id}/edit", auth.Supervisor, s.gradeUpdate)
	app.Page("GET /suppliers", auth.Viewer, s.supplierList)
	app.Page("GET /suppliers/new", auth.Supervisor, s.supplierNew)
	app.Page("POST /suppliers/new", auth.Supervisor, s.supplierCreate)
	app.Page("GET /suppliers/{id}/edit", auth.Supervisor, s.supplierEdit)
	app.Page("POST /suppliers/{id}/edit", auth.Supervisor, s.supplierUpdate)
	app.Page("GET /machines", auth.Supervisor, s.machineList)
	app.Page("GET /machines/new", auth.Supervisor, s.machineNew)
	app.Page("POST /machines/new", auth.Supervisor, s.machineCreate)
	app.Page("GET /machines/{id}/edit", auth.Supervisor, s.machineEdit)
	app.Page("POST /machines/{id}/edit", auth.Supervisor, s.machineUpdate)
	app.Page("GET /settings", auth.Supervisor, s.settingsForm)
	app.Page("POST /settings", auth.Supervisor, s.settingsSave)

	app.API("GET /api/v1/reels", auth.Viewer, s.apiReels)
	app.API("GET /api/v1/reels/{number}", auth.Viewer, s.apiReel)
	app.API("POST /api/v1/reels/{number}/weigh", auth.Operator, s.apiWeigh)
	app.API("POST /api/v1/reels/{number}/move", auth.Operator, s.apiMove)
	app.API("POST /api/v1/reels/{number}/mount", auth.Operator, s.apiMount)
	app.API("POST /api/v1/reels/{number}/off", auth.Operator, s.apiOff)
	app.API("GET /api/v1/stock", auth.Viewer, s.apiStock)
}

func (s *server) dashboard(c *web.Ctx) error {
	d, err := s.svc.Overview()
	if err != nil {
		return err
	}
	return c.Render("dashboard", "Dashboard", d)
}

type listPage struct {
	F      *web.Form
	Rows   any
	Pager  web.Pager
	Opt    map[string][]web.Option
	Export string
	X      any
}

type stockPage struct {
	Grades   []domain.GradeStock
	Currency string
	Kg       float64
	Value    float64
}

func (s *server) stock(c *web.Ctx) error {
	rows, err := s.svc.Stock()
	if err != nil {
		return err
	}
	cfg, err := s.svc.Settings()
	if err != nil {
		return err
	}
	d := stockPage{Grades: rows, Currency: cfg.Currency}
	for _, g := range rows {
		d.Kg += g.Kg
		d.Value += g.Value
	}
	return c.Render("stock", "Stock by grade", d)
}

func (s *server) stockExport(c *web.Ctx) error {
	rows, err := s.svc.Stock()
	if err != nil {
		return err
	}
	out := [][]string{}
	for _, g := range rows {
		for _, w := range g.Widths {
			out = append(out, []string{
				g.Grade.Code, g.Grade.Name, web.FormatFloat(g.Grade.GSM), whole(w.Width), whole(int64(w.Full)), kilo(w.FullKg), whole(int64(w.Part)), kilo(w.PartKg),
				kilo(w.StubKg), kilo(w.HoldKg), kilo(w.Reserved), kilo(w.Metres()), money(w.Value),
			})
		}
	}
	return c.CSV("paper-stock.csv", []string{
		"grade", "name", "gsm", "width_mm", "full_reels", "full_kg", "part_reels", "part_kg", "stub_kg", "hold_kg", "reserved_kg", "metres", "value",
	}, out)
}

var usageBy = []web.Option{{Value: "grade", Label: "Grade"}, {Value: "machine", Label: "Machine"}, {Value: "job", Label: "Job"}}

type usagePage struct {
	F      *web.Form
	By     []web.Option
	Rows   []domain.UseRow
	Total  domain.UseRow
	Bars   []web.Point
	Export string
}

func (s *server) usageData(c *web.Ctx) (d usagePage, err error) {
	from, to := period(c)
	by := c.Query("by")
	if by == "" {
		by = "grade"
	}
	d.F = web.NewForm(map[string]string{"from": web.FormatDate(from), "to": web.FormatDate(to), "by": by})
	d.By, d.Export = usageBy, exportLink(c, "/usage/export.csv")
	d.Rows, d.Total, err = s.svc.Usage(from, to.AddDate(0, 0, 1), by)
	for _, r := range d.Rows[:min(12, len(d.Rows))] {
		d.Bars = append(d.Bars, web.Point{Label: r.Key, Value: r.Kg, Text: fmt.Sprintf("%.0f kg", r.Kg)})
	}
	return d, err
}

func (s *server) usage(c *web.Ctx) error {
	d, err := s.usageData(c)
	if err != nil {
		return err
	}
	return c.Render("usage", "Paper used", d)
}

func (s *server) usageExport(c *web.Ctx) error {
	d, err := s.usageData(c)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(d.Rows))
	for _, r := range d.Rows {
		out = append(out, []string{r.Key, whole(int64(r.Runs)), kilo(r.Kg), kilo(r.Stripped), money(r.StripPct()), kilo(r.Metres), kilo(r.Expected), money(r.Variance()), whole(int64(r.Odd))})
	}
	return c.CSV("paper-used.csv", []string{d.F.Get("by"), "runs", "used_kg", "removed_layers_kg", "removed_percent", "counted_metres", "calculated_kg", "difference_percent", "runs_outside_limit"}, out)
}

var moveKinds = []web.Option{
	{Value: domain.MoveReceipt, Label: "Received"}, {Value: domain.MoveUsed, Label: "Used on machine"}, {Value: domain.MoveStripped, Label: "Damaged layers removed"},
	{Value: domain.MoveWeighed, Label: "Weight corrected"}, {Value: domain.MoveSlit, Label: "Slit"}, {Value: domain.MoveTrim, Label: "Trim from slitting"},
	{Value: domain.MoveScrap, Label: "Scrapped"}, {Value: domain.MoveReturn, Label: "Returned to supplier"}, {Value: domain.MoveLost, Label: "Written off as lost"},
}

func (s *server) moves(c *web.Ctx) ([]domain.MoveRow, error) {
	to := queryDate(c, "to")
	if !to.IsZero() {
		to = to.AddDate(0, 0, 1)
	}
	return s.svc.Ledger(c.Query("q"), c.Query("kind"), queryDate(c, "from"), to)
}

func (s *server) ledger(c *web.Ctx) error {
	rows, err := s.moves(c)
	if err != nil {
		return err
	}
	d := listPage{F: query(c, "q", "kind", "from", "to"), Export: exportLink(c, "/ledger/export.csv"), Opt: map[string][]web.Option{"kind": moveKinds}}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("ledger", "Weight ledger", d)
}

func (s *server) ledgerExport(c *web.Ctx) error {
	rows, err := s.moves(c)
	if err != nil {
		return err
	}
	out := make([][]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, []string{r.CreatedAt.UTC().Format(time.RFC3339), r.Reel.Number(), r.Reel.SupplierNo, r.Grade.Code, whole(r.Reel.Width), r.KindText(), kilo(r.Kg), kilo(r.Balance), r.Note, r.By})
	}
	return c.CSV("weight-ledger.csv", []string{"time_utc", "reel", "supplier_no", "grade", "width_mm", "movement", "change_kg", "balance_kg", "note", "by"}, out)
}
