// Package domain holds the rules of a paper reel store: reels tracked one by
// one with their weight, what machines take off them, deliveries, reservations
// for jobs, slitting and stock counts. It knows nothing about HTTP.
package domain

import (
	"fmt"
	"math"
	"strings"
	"time"

	"zenvosoft.com/paper-reel-inventory-system/internal/platform/audit"
	"zenvosoft.com/paper-reel-inventory-system/internal/platform/store"
)

// Reel states.
const (
	InStock  = "stock"
	Mounted  = "mounted"
	OnHold   = "hold"
	Missing  = "missing" // not found in a stock count
	Empty    = "empty"
	Scrapped = "scrapped"
	Returned = "returned" // back to the supplier
	Slit     = "slit"     // cut into narrower reels
)

// Ledger kinds. Kilograms are signed; the lines of a reel add up to its weight.
const (
	MoveReceipt  = "receipt"
	MoveWeighed  = "weighed"
	MoveUsed     = "used"
	MoveStripped = "stripped"
	MoveSlit     = "slit"
	MoveTrim     = "trim"
	MoveScrap    = "scrap"
	MoveReturn   = "return"
	MoveLost     = "lost"
)

// How the rest on a reel was found when it came off the machine.
const (
	ByScale    = "scale"
	ByDiameter = "diameter"
	ByMetres   = "metres"
	ByEmpty    = "empty"
)

// Job states.
const (
	JobOpen      = "open"
	JobRunning   = "running"
	JobDone      = "done"
	JobCancelled = "cancelled"
)

// Settings are the limits of the site. There is at most one record.
type Settings struct {
	store.Meta
	StubKg     float64 `json:"stub_kg"`     // a rest below this is not worth mounting again
	MaxTrim    int64   `json:"max_trim"`    // mm a reel may be wider than the job
	WastePct   float64 `json:"waste_pct"`   // added to the need of a job
	ScaleKg    float64 `json:"scale_kg"`    // a reel may come back this much heavier
	VariancePc float64 `json:"variance_pc"` // used against calculated weight, percent
	Currency   string  `json:"currency"`
}

// Grade is a paper quality with its basis weight.
type Grade struct {
	store.Meta
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	GSM        float64 `json:"gsm"`
	MinKg      float64 `json:"min_kg"`
	RetestDays int64   `json:"retest_days"` // check the paper again after this age, 0 = never
	MoistMin   float64 `json:"moist_min"`
	MoistMax   float64 `json:"moist_max"` // 0 = moisture is not checked
	Cost       float64 `json:"cost"`      // per tonne, for new reels
	Active     bool    `json:"active"`
}

// Label is the code, name and basis weight.
func (g Grade) Label() string { return fmt.Sprintf("%s %s, %g g/m²", g.Code, g.Name, g.GSM) }

// Supplier delivers reels.
type Supplier struct {
	store.Meta
	Name      string  `json:"name"`
	Contact   string  `json:"contact"`
	Tolerance float64 `json:"tolerance"` // percent a reel may weigh less than declared
	Active    bool    `json:"active"`
}

// Location is a place in the reel store.
type Location struct {
	store.Meta
	Code     string `json:"code"`
	Zone     string `json:"zone"`
	Capacity int64  `json:"capacity"` // reels, 0 = not limited
	Active   bool   `json:"active"`
}

// Machine uses reels.
type Machine struct {
	store.Meta
	Code     string `json:"code"`
	Name     string `json:"name"`
	Stands   int64  `json:"stands"`    // reels that can be mounted at a time
	MaxWidth int64  `json:"max_width"` // mm
	Active   bool   `json:"active"`
}

// Label is the code and name.
func (m Machine) Label() string { return m.Code + " " + m.Name }

// Delivery is one truck load or delivery note.
type Delivery struct {
	store.Meta
	SupplierID int64     `json:"supplier_id"`
	Note       string    `json:"note"` // delivery note number
	Order      string    `json:"order"`
	Date       time.Time `json:"date"`
	Closed     bool      `json:"closed"`
	Claim      string    `json:"claim"` // reference of the claim sent to the supplier
}

// Reel is one reel of paper with its own identity.
type Reel struct {
	store.Meta
	SupplierNo string    `json:"supplier_no"`
	GradeID    int64     `json:"grade_id"`
	Width      int64     `json:"width"` // mm
	DeliveryID int64     `json:"delivery_id"`
	ParentID   int64     `json:"parent_id"` // the reel it was slit from
	Declared   float64   `json:"declared"`  // net kg on the supplier's label
	CoreKg     float64   `json:"core_kg"`
	CoreMM     float64   `json:"core_mm"`  // outer diameter of the core
	RefMM      float64   `json:"ref_mm"`   // diameter when the weight was RefKg
	RefKg      float64   `json:"ref_kg"`   // net kg at that diameter
	StartKg    float64   `json:"start_kg"` // net kg of the unused reel
	Net        float64   `json:"net"`
	Weighed    bool      `json:"weighed"`   // weighed on our own scale since it came
	Estimated  bool      `json:"estimated"` // the current weight was not measured on a scale
	Used       bool      `json:"used"`      // was on a machine
	Status     string    `json:"status"`
	Reason     string    `json:"reason"` // of a hold
	LocationID int64     `json:"location_id"`
	PlacedAt   time.Time `json:"placed_at"` // when it was last put there
	MachineID  int64     `json:"machine_id"`
	JobID      int64     `json:"job_id"` // reserved for, or running on
	ReceivedAt time.Time `json:"received_at"`
	CheckedAt  time.Time `json:"checked_at"` // last quality check
	Cost       float64   `json:"cost"`       // per tonne
}

// Number is the number on the reel label.
func (r Reel) Number() string { return fmt.Sprintf("R%06d", r.ID) }

// Here reports whether the reel is physically on site.
func (r Reel) Here() bool { return r.Status == InStock || r.Status == Mounted || r.Status == OnHold }

// Gross is net weight plus core.
func (r Reel) Gross() float64 { return round1(r.Net + r.CoreKg) }

// Value is net tonnes x cost per tonne.
func (r Reel) Value() float64 { return r.Net / 1000 * r.Cost }

// UsedPct is how much of the reel is gone.
func (r Reel) UsedPct() float64 {
	if r.StartKg <= 0 {
		return 0
	}
	return max(0, (r.StartKg-r.Net)/r.StartKg*100)
}

// LeftPct is how much of the reel is left.
func (r Reel) LeftPct() float64 { return 100 - r.UsedPct() }

// WeightDiff is our first weight less the declared one.
func (r Reel) WeightDiff() float64 { return round1(r.StartKg - r.Declared) }

// ShortKg is what our scale found less than the supplier declared.
func (r Reel) ShortKg() float64 {
	if !r.Weighed || r.ParentID != 0 {
		return 0
	}
	return round1(r.Declared - r.StartKg)
}

// StatusText is the state in words.
func (r Reel) StatusText() string {
	switch r.Status {
	case InStock:
		if r.Used {
			return "Part used"
		}
		return "Full"
	case Mounted:
		return "On machine"
	case OnHold:
		return "On hold"
	case Missing:
		return "Missing"
	case Empty:
		return "Used up"
	case Scrapped:
		return "Scrapped"
	case Returned:
		return "Returned"
	}
	return "Slit"
}

// StatusKind is the badge colour.
func (r Reel) StatusKind() string {
	switch r.Status {
	case InStock:
		return "good"
	case Mounted:
		return "info"
	case OnHold:
		return "warn"
	case Missing:
		return "bad"
	}
	return "muted"
}

// Metres is the length of paper on a reel:
// kg x 1000 / (g/m² x width in m).
func Metres(kg, gsm float64, width int64) float64 {
	if gsm <= 0 || width <= 0 {
		return 0
	}
	return kg * 1e6 / (gsm * float64(width))
}

// Kilograms is the weight of a length of paper: m x width in m x g/m² / 1000.
func Kilograms(metres, gsm float64, width int64) float64 {
	return metres * gsm * float64(width) / 1e6
}

// FromDiameter estimates the net weight from the outer diameter. Paper on a
// reel is wound evenly, so the weight follows the area of the ring:
// reference kg x (D² - core²) / (reference D² - core²).
func (r Reel) FromDiameter(mm float64) (float64, bool) {
	full := r.RefMM*r.RefMM - r.CoreMM*r.CoreMM
	if r.RefMM <= 0 || r.CoreMM <= 0 || full <= 0 || mm < r.CoreMM {
		return 0, false
	}
	return round1(r.RefKg * (mm*mm - r.CoreMM*r.CoreMM) / full), true
}

// Move is one line of the weight ledger.
type Move struct {
	store.Meta
	ReelID  int64   `json:"reel_id"`
	GradeID int64   `json:"grade_id"`
	RunID   int64   `json:"run_id"`
	Kind    string  `json:"kind"`
	Kg      float64 `json:"kg"`
	Balance float64 `json:"balance"`
	Note    string  `json:"note"`
	By      string  `json:"by"`
}

// KindText is the movement in words.
func (m Move) KindText() string {
	switch m.Kind {
	case MoveReceipt:
		return "Received"
	case MoveWeighed:
		return "Weight corrected"
	case MoveUsed:
		return "Used on machine"
	case MoveStripped:
		return "Damaged layers removed"
	case MoveSlit:
		return "Slit"
	case MoveTrim:
		return "Trim from slitting"
	case MoveScrap:
		return "Scrapped"
	case MoveReturn:
		return "Returned to supplier"
	}
	return "Written off as lost"
}

// Run is one stay of a reel on a machine.
type Run struct {
	store.Meta
	ReelID    int64     `json:"reel_id"`
	GradeID   int64     `json:"grade_id"`
	MachineID int64     `json:"machine_id"`
	JobID     int64     `json:"job_id"`
	StartKg   float64   `json:"start_kg"`
	EndKg     float64   `json:"end_kg"`
	StripKg   float64   `json:"strip_kg"` // damaged layers removed at the machine
	Metres    float64   `json:"metres"`   // from the counter of the machine, 0 = not known
	Method    string    `json:"method"`   // empty while the reel is on the machine
	EndedAt   time.Time `json:"ended_at"`
	By        string    `json:"by"`
}

// Open reports whether the reel is still on the machine.
func (r Run) Open() bool { return r.Method == "" }

// UsedKg is what the machine used, without the removed layers.
func (r Run) UsedKg() float64 {
	if r.Open() {
		return 0
	}
	return round1(r.StartKg - r.EndKg - r.StripKg)
}

// MethodText says how the rest was found.
func (r Run) MethodText() string {
	switch r.Method {
	case ByScale:
		return "Weighed"
	case ByDiameter:
		return "Estimated from the diameter"
	case ByMetres:
		return "Calculated from the metres"
	case ByEmpty:
		return "Used up"
	}
	return "Still on the machine"
}

// Job needs paper of one grade and width.
type Job struct {
	store.Meta
	Number    string    `json:"number"`
	Customer  string    `json:"customer"`
	GradeID   int64     `json:"grade_id"`
	Width     int64     `json:"width"`
	Metres    float64   `json:"metres"`
	WastePct  float64   `json:"waste_pct"`
	MachineID int64     `json:"machine_id"`
	Due       time.Time `json:"due"`
	Status    string    `json:"status"`
	EndedAt   time.Time `json:"ended_at"`
}

// Need is the metres to reserve: net metres x (1 + waste / 100).
func (j Job) Need() float64 { return j.Metres * (1 + j.WastePct/100) }

// Active reports whether paper can still be reserved.
func (j Job) Active() bool { return j.Status == JobOpen || j.Status == JobRunning }

// Late reports whether the date has passed.
func (j Job) Late() bool { return j.Active() && j.Due.Before(Today()) }

// StatusText is the state in words.
func (j Job) StatusText() string {
	switch j.Status {
	case JobOpen:
		return "Open"
	case JobRunning:
		return "Running"
	case JobDone:
		return "Done"
	}
	return "Cancelled"
}

// StatusKind is the badge colour.
func (j Job) StatusKind() string {
	switch j.Status {
	case JobOpen:
		return "warn"
	case JobRunning:
		return "info"
	case JobDone:
		return "good"
	}
	return "muted"
}

// Check is a quality check of a reel in stock.
type Check struct {
	store.Meta
	ReelID   int64   `json:"reel_id"`
	Moisture float64 `json:"moisture"`
	Passed   bool    `json:"passed"`
	Note     string  `json:"note"`
	By       string  `json:"by"`
}

// Count is a stock count of a zone or of the whole store.
type Count struct {
	store.Meta
	Zone     string    `json:"zone"` // empty = everything
	ClosedAt time.Time `json:"closed_at"`
	Expected int64     `json:"expected"`
	Lost     int64     `json:"lost"`
	By       string    `json:"by"`
}

// Open reports whether reels can still be scanned.
func (c Count) Open() bool { return c.ClosedAt.IsZero() }

// Title names the count.
func (c Count) Title() string {
	if c.Zone == "" {
		return fmt.Sprintf("Count %d, whole store", c.ID)
	}
	return fmt.Sprintf("Count %d, zone %s", c.ID, c.Zone)
}

// Scan is one reel seen during a count.
type Scan struct {
	store.Meta
	CountID    int64  `json:"count_id"`
	ReelID     int64  `json:"reel_id"`
	LocationID int64  `json:"location_id"`
	Finding    string `json:"finding"` // what was wrong, empty = as expected
	By         string `json:"by"`
}

// Service holds the tables and applies the rules.
type Service struct {
	db    *store.DB
	audit *audit.Log

	settings   *store.Table[Settings, *Settings]
	grades     *store.Table[Grade, *Grade]
	suppliers  *store.Table[Supplier, *Supplier]
	locations  *store.Table[Location, *Location]
	machines   *store.Table[Machine, *Machine]
	deliveries *store.Table[Delivery, *Delivery]
	reels      *store.Table[Reel, *Reel]
	moves      *store.Table[Move, *Move]
	runs       *store.Table[Run, *Run]
	jobs       *store.Table[Job, *Job]
	checks     *store.Table[Check, *Check]
	counts     *store.Table[Count, *Count]
	scans      *store.Table[Scan, *Scan]
}

// New registers the tables. Call it before the application runs.
func New(db *store.DB, log *audit.Log) *Service {
	return &Service{
		db: db, audit: log,
		settings:   store.NewTable[Settings](db, "settings"),
		grades:     store.NewTable[Grade](db, "grades"),
		suppliers:  store.NewTable[Supplier](db, "suppliers"),
		locations:  store.NewTable[Location](db, "locations"),
		machines:   store.NewTable[Machine](db, "machines"),
		deliveries: store.NewTable[Delivery](db, "deliveries"),
		reels:      store.NewTable[Reel](db, "reels"),
		moves:      store.NewTable[Move](db, "moves"),
		runs:       store.NewTable[Run](db, "runs"),
		jobs:       store.NewTable[Job](db, "jobs"),
		checks:     store.NewTable[Check](db, "checks"),
		counts:     store.NewTable[Count](db, "counts"),
		scans:      store.NewTable[Scan](db, "scans"),
	}
}

// Today is local midnight at the start of the current day.
func Today() time.Time {
	y, m, d := time.Now().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.Local)
}

// has is a case-insensitive "contains" for searches.
func has(text, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(text), strings.ToLower(q))
}

func code(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// round1 keeps weights to 100 g, the resolution of a floor scale.
func round1(v float64) float64 { return math.Round(v*10) / 10 }

func every[T any](T) bool { return true }
