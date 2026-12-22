// Command paper-reel-inventory-system keeps the stock of a paper reel store by
// weight: deliveries, part used reels, machines, jobs, slitting and counts.
package main

import (
	"log"

	"zenvosoft.com/paper-reel-inventory-system/internal/domain"
	"zenvosoft.com/paper-reel-inventory-system/internal/handlers"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/auth"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/web"
	"zenvosoft.com/paper-reel-inventory-system/ui"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	app, err := web.New(web.Config{
		Name:      "Paper Reel Store",
		Tagline:   "Know what is left on every reel, where it stands, and which one to use next.",
		Accent:    "#92400e",
		Port:      8123,
		RoleNames: map[string]string{auth.Operator: "Reel store operator", auth.Supervisor: "Store supervisor"},
		Nav: []web.NavItem{
			{Label: "Dashboard", Path: "/dashboard", Role: auth.Viewer},
			{Label: "Machines", Path: "/floor", Role: auth.Viewer},
			{Label: "Reels", Path: "/reels", Role: auth.Viewer},
			{Label: "Stock by grade", Path: "/stock", Role: auth.Viewer},
			{Label: "Jobs", Path: "/jobs", Role: auth.Viewer},
			{Label: "Deliveries", Path: "/deliveries", Role: auth.Viewer},
			{Label: "Stock counts", Path: "/counts", Role: auth.Viewer},
			{Label: "Paper used", Path: "/usage", Role: auth.Viewer},
			{Label: "Weight ledger", Path: "/ledger", Role: auth.Viewer},
			{Label: "Locations", Path: "/locations", Role: auth.Viewer},
			{Label: "Grades", Path: "/grades", Role: auth.Viewer},
			{Label: "Suppliers", Path: "/suppliers", Role: auth.Viewer},
			{Label: "Machine list", Path: "/machines", Role: auth.Supervisor},
			{Label: "Limits", Path: "/settings", Role: auth.Supervisor},
		},
		Templates: ui.Templates,
		Static:    ui.Static,
	})
	if err != nil {
		return err
	}
	handlers.Register(app, domain.New(app.DB, app.Audit))
	return app.Run()
}
