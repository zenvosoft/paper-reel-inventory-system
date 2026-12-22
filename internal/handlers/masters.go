package handlers

import (
	"zenvosoft.com/paper-reel-inventory-system/internal/domain"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/web"
)

// masterForm is the page of a simple record that is changed in a form of its own.
func masterForm(f *web.Form, base, name string, id int64) editPage {
	if id == 0 {
		return editPage{F: f, Title: "Add " + name, Action: base + "/new", Back: base, New: true}
	}
	return editPage{F: f, Title: "Edit " + name, Action: base + path("/%d/edit", id), Back: base}
}

// saveMaster reads the ID of the address when there is one, and saves the form.
func saveMaster(c *web.Ctx, page, base, name string, read func(f *web.Form) func(id int64) error) error {
	var id int64
	if c.R.PathValue("id") != "" {
		var err error
		if id, err = c.PathID(); err != nil {
			return err
		}
	}
	f := c.Form()
	save := read(f)
	return submit(c, page, masterForm(f, base, name, id), func() (string, string, error) {
		return base, "Saved.", save(id)
	})
}

func (s *server) gradeList(c *web.Ctx) error {
	rows, err := s.svc.Grades(false)
	if err != nil {
		return err
	}
	d := listPage{}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("grades", "Grades", d)
}

func (s *server) gradeNew(c *web.Ctx) error {
	return c.Render("grade_form", "Add grade", masterForm(web.NewForm(nil), "/grades", "grade", 0))
}

func (s *server) gradeEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	g, err := s.svc.GradeByID(id)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{
		"code": g.Code, "name": g.Name, "gsm": web.FormatFloat(g.GSM), "min_kg": web.FormatFloat(g.MinKg), "retest_days": whole(g.RetestDays),
		"moist_min": web.FormatFloat(g.MoistMin), "moist_max": web.FormatFloat(g.MoistMax), "cost": web.FormatFloat(g.Cost), "active": web.Checked(g.Active),
	})
	return c.Render("grade_form", "Edit grade", masterForm(f, "/grades", "grade", id))
}

func (s *server) gradeCreate(c *web.Ctx) error { return s.gradeUpdate(c) }

func (s *server) gradeUpdate(c *web.Ctx) error {
	return saveMaster(c, "grade_form", "/grades", "grade", func(f *web.Form) func(int64) error {
		in := domain.Grade{
			Code: f.Text("code", "Code", 20, true), Name: f.Text("name", "Name", 80, true), GSM: f.Float("gsm", "Basis weight", 5, 2000, true), MinKg: f.Float("min_kg", "Minimum stock", 0, 10_000_000, false),
			RetestDays: f.Int("retest_days", "Age limit", 0, 3650, false), MoistMin: f.Float("moist_min", "Lowest moisture", 0, 100, false), MoistMax: f.Float("moist_max", "Highest moisture", 0, 100, false),
			Cost: f.Float("cost", "Cost per tonne", 0, 100_000, false), Active: f.Bool("active"),
		}
		return func(id int64) error { return s.svc.SaveGrade(c.Actor(), id, in) }
	})
}

func (s *server) supplierList(c *web.Ctx) error {
	rows, err := s.svc.Suppliers(false)
	if err != nil {
		return err
	}
	d := listPage{}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("suppliers", "Suppliers", d)
}

func (s *server) supplierNew(c *web.Ctx) error {
	return c.Render("supplier_form", "Add supplier", masterForm(web.NewForm(map[string]string{"tolerance": "1"}), "/suppliers", "supplier", 0))
}

func (s *server) supplierEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	x, err := s.svc.SupplierByID(id)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"name": x.Name, "contact": x.Contact, "tolerance": web.FormatFloat(x.Tolerance), "active": web.Checked(x.Active)})
	return c.Render("supplier_form", "Edit supplier", masterForm(f, "/suppliers", "supplier", id))
}

func (s *server) supplierCreate(c *web.Ctx) error { return s.supplierUpdate(c) }

func (s *server) supplierUpdate(c *web.Ctx) error {
	return saveMaster(c, "supplier_form", "/suppliers", "supplier", func(f *web.Form) func(int64) error {
		in := domain.Supplier{Name: f.Text("name", "Name", 100, true), Contact: f.Text("contact", "Contact", 200, false), Tolerance: f.Float("tolerance", "Tolerance", 0, 20, false), Active: f.Bool("active")}
		return func(id int64) error { return s.svc.SaveSupplier(c.Actor(), id, in) }
	})
}

func (s *server) machineList(c *web.Ctx) error {
	rows, err := s.svc.Machines(false)
	if err != nil {
		return err
	}
	d := listPage{}
	d.Rows, d.Pager = web.Paginate(c, rows, 50)
	return c.Render("machines", "Machine list", d)
}

func (s *server) machineNew(c *web.Ctx) error {
	return c.Render("machine_form", "Add machine", masterForm(web.NewForm(map[string]string{"stands": "1"}), "/machines", "machine", 0))
}

func (s *server) machineEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	m, err := s.svc.MachineByID(id)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"code": m.Code, "name": m.Name, "stands": whole(m.Stands), "max_width": whole(m.MaxWidth), "active": web.Checked(m.Active)})
	return c.Render("machine_form", "Edit machine", masterForm(f, "/machines", "machine", id))
}

func (s *server) machineCreate(c *web.Ctx) error { return s.machineUpdate(c) }

func (s *server) machineUpdate(c *web.Ctx) error {
	return saveMaster(c, "machine_form", "/machines", "machine", func(f *web.Form) func(int64) error {
		in := domain.Machine{Code: f.Text("code", "Code", 20, true), Name: f.Text("name", "Name", 80, true), Stands: f.Int("stands", "Reel stands", 1, 50, true), MaxWidth: f.Int("max_width", "Widest reel", 10, 10_000, true), Active: f.Bool("active")}
		return func(id int64) error { return s.svc.SaveMachine(c.Actor(), id, in) }
	})
}

func (s *server) locationList(c *web.Ctx) error {
	rows, err := s.svc.Locations(false)
	if err != nil {
		return err
	}
	d := listPage{}
	d.Rows, d.Pager = web.Paginate(c, rows, 100)
	return c.Render("locations", "Locations", d)
}

func (s *server) locationNew(c *web.Ctx) error {
	return c.Render("location_form", "Add location", masterForm(web.NewForm(nil), "/locations", "location", 0))
}

func (s *server) locationEdit(c *web.Ctx) error {
	id, err := c.PathID()
	if err != nil {
		return err
	}
	l, err := s.svc.LocationByID(id)
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{"code": l.Code, "zone": l.Zone, "capacity": whole(l.Capacity), "active": web.Checked(l.Active)})
	return c.Render("location_form", "Edit location", masterForm(f, "/locations", "location", id))
}

func (s *server) locationCreate(c *web.Ctx) error { return s.locationUpdate(c) }

func (s *server) locationUpdate(c *web.Ctx) error {
	return saveMaster(c, "location_form", "/locations", "location", func(f *web.Form) func(int64) error {
		in := domain.Location{Code: f.Text("code", "Code", 20, true), Zone: f.Text("zone", "Zone", 30, true), Capacity: f.Int("capacity", "Capacity", 0, 100_000, false), Active: f.Bool("active")}
		return func(id int64) error { return s.svc.SaveLocation(c.Actor(), id, in) }
	})
}

func (s *server) settingsForm(c *web.Ctx) error {
	v, err := s.svc.Settings()
	if err != nil {
		return err
	}
	f := web.NewForm(map[string]string{
		"stub_kg": web.FormatFloat(v.StubKg), "max_trim": whole(v.MaxTrim), "waste_pct": web.FormatFloat(v.WastePct), "scale_kg": web.FormatFloat(v.ScaleKg),
		"variance_pc": web.FormatFloat(v.VariancePc), "currency": v.Currency,
	})
	return c.Render("settings", "Limits", editPage{F: f, Title: "Limits"})
}

func (s *server) settingsSave(c *web.Ctx) error {
	f := c.Form()
	in := domain.Settings{
		StubKg: f.Float("stub_kg", "Stub", 0, 1000, false), MaxTrim: f.Int("max_trim", "Trim", 0, 5000, false), WastePct: f.Float("waste_pct", "Waste", 0, 100, false),
		ScaleKg: f.Float("scale_kg", "Scale tolerance", 0, 100, false), VariancePc: f.Float("variance_pc", "Difference", 0.1, 100, true), Currency: f.Text("currency", "Currency", 8, true),
	}
	return submit(c, "settings", editPage{F: f, Title: "Limits"}, func() (string, string, error) {
		return "/settings", "Limits saved.", s.svc.SaveSettings(c.Actor(), in)
	})
}
