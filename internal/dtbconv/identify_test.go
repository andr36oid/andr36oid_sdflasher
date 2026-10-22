package dtbconv

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, e := os.ReadFile("testdata/" + name + ".dtb")
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func TestIdentifyRealDTBs(t *testing.T) {
	profile := ProfileDTB{ID: "Experimental/EE-K36-Panel1", Name: "K36 — Panel 1", DTB: fixture(t, "andr36oid-k36-panel1")}
	for _, tc := range []struct {
		name, firmware, match string
		convert               bool
	}{
		{"kinhank-k36-emuelec", "Stock EmuELEC", "close", true},
		{"andr36oid-k36-panel1", "andr36oid / Android", "exact", false},
		{"unrelated-rk3399", "Unknown", "", false},
		{"rocknix-r36s", "Mainline Linux", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := fixture(t, tc.name)
			d, e := Describe(b)
			if e != nil {
				t.Fatal(e)
			}
			if !strings.Contains(d.Firmware, tc.firmware) {
				t.Errorf("firmware %q", d.Firmware)
			}
			r, err := Convert(b, bases)
			if tc.convert && err != nil {
				t.Fatal(err)
			}
			if !tc.convert && err == nil {
				t.Fatal("unexpected conversion")
			}
			if tc.name == "rocknix-r36s" && !strings.Contains(err.Error(), "mainline") {
				t.Fatalf("wrong refusal: %v", err)
			}
			ms, e := MatchProfiles(b, r, []ProfileDTB{profile})
			if e != nil {
				t.Fatal(e)
			}
			if tc.match == "" {
				if len(ms) != 0 {
					t.Fatalf("unrelated matched: %+v", ms)
				}
				return
			}
			if len(ms) != 1 || ms[0].Kind != tc.match {
				t.Fatalf("matches %+v", ms)
			}
			t.Logf("%s: %s %d/100; %v", tc.name, ms[0].Kind, ms[0].Score, ms[0].Differences)
			if tc.match == "exact" && ms[0].Score != 100 {
				t.Fatal("exact score")
			}
		})
	}
}

func TestHardwareMatchDifferences(t *testing.T) {
	b := fixture(t, "andr36oid-k36-panel1")
	original, e := Describe(b)
	if e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		name     string
		change   func(*Tree)
		kind     string
		cosmetic bool
	}{
		{"metadata", func(tr *Tree) {
			tr.Root.SetString("model", "a different firmware name")
			tr.Root.SetString("serial-number", "123")
		}, "exact", true},
		{"cosmetic size", func(tr *Tree) { tr.Node(pathPanel).SetU32("width-mm", 999) }, "close", true},
		{"panel reset", func(tr *Tree) {
			if e := tr.SetGPIOs(tr.Node(pathPanel), "reset-gpios", GPIO{0, 31, 1}); e != nil {
				t.Fatal(e)
			}
		}, "close", false},
		{"panel flags", func(tr *Tree) { tr.Node(pathPanel).SetU32("dsi,flags", 0) }, "close", false},
		{"different commands", func(tr *Tree) { tr.Node(pathPanel).Set("panel-init-sequence", []byte{0x15, 0, 2, 0xff, 0xff}) }, "", false},
		{"unrelated wiring", func(tr *Tree) {
			p := findCompatible(tr, "odroidgo3-joypad")
			for _, ch := range p.Children {
				if c, _ := ch.U32("linux,code"); c == keyUp {
					tr.SetGPIOs(ch, "gpios", GPIO{0, 31, 1})
				}
			}
		}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr, _ := Parse(b)
			tc.change(tr)
			d, e := Describe(tr.Bytes())
			if e != nil {
				t.Fatal(e)
			}
			m := Compare(d, original)
			if tc.kind == "" {
				if m != nil {
					t.Fatalf("matched %+v", m)
				}
				return
			}
			if m == nil || m.Kind != tc.kind || m.Cosmetic != tc.cosmetic {
				t.Fatalf("match %+v", m)
			}
		})
	}
}

func TestMatchIgnoresPhandleNumbers(t *testing.T) {
	b := fixture(t, "andr36oid-k36-panel1")
	tr, e := Parse(b)
	if e != nil {
		t.Fatal(e)
	}
	// Change every allocated phandle and every reference property in this real tree.
	refs := map[string]bool{"phandle": true, "linux,phandle": true, "gpios": true, "reset-gpios": true, "enable-gpios": true, "gpio": true, "amux-a-gpios": true, "amux-b-gpios": true, "amux-en-gpios": true, "io-channels": true, "interrupt-parent": true, "sound-dai": true, "pwms": true, "native-mode": true, "simple-audio-card,hp-det-gpio": true, "spk-ctl-gpios": true, "pinctrl-0": true, "dc_det_gpio": true, "rumble-gpios": true}
	tr.Walk(func(n *Node) {
		for _, p := range n.Props {
			if refs[p.Name] || strings.HasSuffix(p.Name, "-supply") {
				cs, ok := n.Cells(p.Name)
				if !ok || len(cs) == 0 {
					continue
				}
				step := len(cs)
				if p.Name == "io-channels" {
					step = 2
				}
				if strings.HasSuffix(p.Name, "gpios") || p.Name == "gpio" {
					step = 3
				}
				for i := 0; i < len(cs); i += step {
					cs[i] += 10000
				}
				n.SetCells(p.Name, cs...)
			}
		}
	})
	changed, e := Describe(tr.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	original, _ := Describe(b)
	m := Compare(changed, original)
	if m == nil || m.Kind != "exact" {
		t.Fatalf("phandle numbering changed match: %+v", m)
	}
}

func TestMissingControlsCannotBeAnExactMatch(t *testing.T) {
	tr := toArkOS(t, bases.EE)
	pad := findCompatible(tr, "odroidgo3-joypad")
	for _, ch := range append([]*Node(nil), pad.Children...) {
		if code, _ := ch.U32("linux,code"); arkosKeys[code] == keyFN {
			pad.RemoveChild(ch.Name)
		}
	}
	input := tr.Bytes()
	r, e := Convert(input, bases)
	if e != nil {
		t.Fatal(e)
	}
	ms, e := MatchProfiles(input, r, []ProfileDTB{{ID: "ee", DTB: bases.EE}})
	if e != nil {
		t.Fatal(e)
	}
	if len(ms) != 1 || ms[0].Kind != "close" || ms[0].Cosmetic {
		t.Fatalf("invented controls: %+v", ms)
	}
}

func TestInitPacketEncodingAndWaits(t *testing.T) {
	tr, _ := Parse(bases.EE)
	panel := tr.Node(pathPanel)
	init, _ := panel.Get("panel-init-sequence")
	commands, ok := initCommands(init)
	if !ok {
		t.Fatal("invalid real init")
	}
	changed := append([]byte(nil), init...)
	for offset := 0; offset < len(changed); offset += 3 + int(changed[offset+2]) {
		if changed[offset] == 0x15 {
			changed[offset] = 0x39
		}
		changed[offset+1]++
	}
	other, ok := initCommands(changed)
	if !ok || !bytes.Equal(commands, other) {
		t.Fatal("packet type or waits changed command fingerprint")
	}
	original, _ := Describe(tr.Bytes())
	panel.Set("panel-init-sequence", changed)
	d, _ := Describe(tr.Bytes())
	m := Compare(d, original)
	if m == nil || m.Kind != "close" || m.Cosmetic {
		t.Fatalf("waits cannot be called cosmetic: %+v", m)
	}
}

func TestDescribeRealHardware(t *testing.T) {
	for _, tc := range []struct {
		name, driver  string
		width, height uint32
	}{
		{"kinhank-k36-emuelec", "play_joystick", 640, 480},
		{"rx6h-emuelec", "play_joystick", 640, 480},
		{"andr36oid-k36-panel1", "odroidgo3-joypad", 640, 480},
		// Mainline panel timing and initialization live in its panel driver.
		{"rocknix-r36s", "odroidgo3-joypad", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, e := Describe(fixture(t, tc.name))
			if e != nil {
				t.Fatal(e)
			}
			if d.Width != tc.width || d.Height != tc.height || d.Driver != tc.driver {
				t.Fatalf("description %+v", d)
			}
			controls := strings.Join(d.Buttons, ",")
			for _, button := range []string{"FN", "L2", "R2", "L3", "R3", "volume up", "volume down"} {
				if !strings.Contains(controls, button) {
					t.Errorf("missing control %s in %s", button, controls)
				}
			}
			if d.Facts["PMIC"].Value != "rockchip,rk817" || d.Sticks == "Not described" {
				t.Fatalf("missing board facts: %+v", d)
			}
		})
	}
}

func TestDescribeTimingRanges(t *testing.T) {
	tr, _ := Parse(bases.EE)
	original, e := Describe(tr.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	timing, e := (&conv{}).nativeTiming(tr)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range timingProps {
		if v, ok := timing.U32(p); ok {
			timing.SetCells(p, v, v, v)
		}
	}
	d, e := Describe(tr.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	if d.Width != original.Width || d.Height != original.Height || d.Refresh != original.Refresh {
		t.Fatalf("range timing lost geometry: %+v", d)
	}
	if m := Compare(d, original); m == nil || m.Kind != "exact" {
		t.Fatalf("equivalent timing ranges changed match: %+v", m)
	}
}

func TestPanelWaitPositionIsFunctional(t *testing.T) {
	tr, _ := Parse(bases.EE)
	panel := tr.Node(pathPanel)
	panel.Set("panel-init-sequence", []byte{0x15, 10, 2, 0xaa, 1, 0x15, 0, 2, 0xbb, 2})
	a, e := Describe(tr.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	panel.Set("panel-init-sequence", []byte{0x15, 0, 2, 0xaa, 1, 0x15, 10, 2, 0xbb, 2})
	b, e := Describe(tr.Bytes())
	if e != nil {
		t.Fatal(e)
	}
	m := Compare(a, b)
	if m == nil || m.Kind != "close" || m.Cosmetic {
		t.Fatalf("moving a wait changed no hardware facts: %+v", m)
	}
}
