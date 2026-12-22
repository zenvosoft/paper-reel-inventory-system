package domain

import (
	"math"
	"testing"
)

func TestMetresAndKilograms(t *testing.T) {
	// 1,000 kg of 125 g/m² at 2,000 mm: 1,000,000 g / (125 x 2) = 4,000 m.
	if m := Metres(1000, 125, 2000); m != 4000 {
		t.Errorf("metres = %g", m)
	}
	if kg := Kilograms(4000, 125, 2000); kg != 1000 {
		t.Errorf("kilograms = %g", kg)
	}
	if Metres(1000, 0, 2000) != 0 || Metres(1000, 125, 0) != 0 {
		t.Error("no basis weight or width must give 0")
	}
}

func TestFromDiameter(t *testing.T) {
	r := Reel{CoreMM: 100, RefMM: 1200, RefKg: 1430}
	if kg, ok := r.FromDiameter(1200); !ok || kg != 1430 {
		t.Errorf("full reel: %g %t", kg, ok)
	}
	if kg, ok := r.FromDiameter(100); !ok || kg != 0 {
		t.Errorf("bare core: %g %t", kg, ok)
	}
	// Half the diameter leaves about a quarter: 1430 x (600² - 100²) / (1200² - 100²) = 350.
	if kg, _ := r.FromDiameter(600); kg != 350 {
		t.Errorf("half diameter: %g", kg)
	}
	if _, ok := r.FromDiameter(90); ok {
		t.Error("smaller than the core must be refused")
	}
	if _, ok := (Reel{RefKg: 1000}).FromDiameter(500); ok {
		t.Error("unknown core must be refused")
	}
}

func offer(metres float64, used bool) Offer {
	return Offer{ReelRow: ReelRow{Reel: Reel{Net: metres / 10, Used: used}, Metres: metres}}
}

func TestPick(t *testing.T) {
	// Part used reels first, then the smallest reel that covers the rest.
	o := []Offer{offer(800, true), offer(6000, false), offer(5000, false), offer(9000, false)}
	if !pick(o, 5500) || !o[0].Pick || o[1].Pick || !o[2].Pick || o[3].Pick {
		t.Fatalf("picked %v %v %v %v", o[0].Pick, o[1].Pick, o[2].Pick, o[3].Pick)
	}
	if math.Abs(o[2].Leaves-30) > 0.01 { // 5,000 - 4,700 = 300 m of 500 kg / 5,000 m
		t.Errorf("leaves %g kg", o[2].Leaves)
	}
	o = []Offer{offer(800, true)}
	if pick(o, 5500) || !o[0].Pick {
		t.Error("too little paper must be offered but not count as enough")
	}
	if !pick(nil, 0) {
		t.Error("nothing open needs no reel")
	}
}

func TestBarcode(t *testing.T) {
	if len(code128) != 106 {
		t.Fatalf("%d symbols", len(code128))
	}
	seen := map[string]bool{}
	for i, s := range code128 {
		sum := 0
		for _, c := range s {
			sum += int(c - '0')
		}
		if len(s) != 6 || sum != 11 || seen[s] {
			t.Errorf("symbol %d is wrong: %s", i, s)
		}
		seen[s] = true
	}
	// Start, 7 characters, check symbol and stop: 9 x 11 + 13 modules and 2 x 10 quiet zone.
	bars, width := Barcode("R000042")
	if width != 9*11+13+20 || len(bars) != 9*3+4 {
		t.Errorf("width %d, %d bars", width, len(bars))
	}
	if bars, _ := Barcode("Ä"); bars != nil {
		t.Error("text outside ASCII must be refused")
	}
}
