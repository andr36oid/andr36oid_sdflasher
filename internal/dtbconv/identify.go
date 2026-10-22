package dtbconv

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
)

// Fact is a hardware value, independent of a DTB's phandle numbering.
// Cosmetic facts never affect whether a profile is safe to recommend.
type Fact struct {
	Value    string `json:"value"`
	Cosmetic bool   `json:"cosmetic,omitempty"`
}

// Description describes the file itself, even when conversion is unsupported.
// Firmware is an inference from driver bindings, not proof of a distribution.
type Description struct {
	Firmware      string   `json:"firmware"`
	Model         string   `json:"model"`
	Compatible    []string `json:"compatible"`
	Panel         string   `json:"panel"`
	Width, Height uint32
	Refresh       float64         `json:"refresh"`
	Init          string          `json:"init"`
	Buttons       []string        `json:"buttons"`
	Driver        string          `json:"driver"`
	Sticks        string          `json:"sticks"`
	EMMC          string          `json:"emmc"`
	WiFi          string          `json:"wifi"`
	Facts         map[string]Fact `json:"facts"`
}

func active(n *Node) bool {
	for ; n != nil; n = n.parent {
		if !n.Enabled() {
			return false
		}
	}
	return true
}

func firstActive(t *Tree, compatible ...string) *Node {
	var found *Node
	t.Walk(func(n *Node) {
		if found != nil || !active(n) {
			return
		}
		for _, c := range compatible {
			if n.Compatible(c) {
				found = n
				return
			}
		}
	})
	return found
}

// Mainline kernels may reuse the odroidgo3 gamepad binding. Panel bindings
// and the split input drivers distinguish them from the 4.4 BSP trees.
func mainlineTree(t *Tree) bool {
	if firstActive(t, "adc-joystick", "rocknix-singleadc-joypad", "rockchip,rk3326-odroid-go3", "hardkernel,rk3326-odroid-go3") != nil {
		return true
	}
	p := panelNode(t)
	if p != nil && !p.Has("panel-init-sequence") {
		for _, c := range p.Strings("compatible") {
			if strings.HasPrefix(c, "gameconsole,") || strings.HasPrefix(c, "sitronix,") || strings.HasPrefix(c, "elida,") {
				return true
			}
		}
	}
	return false
}

func panelNode(t *Tree) *Node {
	if n := t.Node(pathPanel); n != nil && active(n) {
		return n
	}
	var panel *Node
	t.Walk(func(n *Node) {
		if panel == nil && active(n) && (n.Has("panel-init-sequence") || strings.SplitN(n.Name, "@", 2)[0] == "panel") {
			panel = n
		}
	})
	return panel
}

func panelTiming(t *Tree, panel *Node) *Node {
	if panel == nil {
		return nil
	}
	if dt := panel.Child("display-timings"); dt != nil {
		if ph, ok := dt.U32("native-mode"); ok {
			if n := t.Phandle(ph); n != nil && n.parent == dt {
				return n
			}
		}
		if len(dt.Children) == 1 {
			return dt.Children[0]
		}
		for _, n := range dt.Children {
			if strings.Contains(n.Name, "60") {
				return n
			}
		}
	}
	return panel.Child("panel-timing")
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b))[:16] }

// initCommands drops packet wait times, while retaining packet types and payloads.
// The waits are compared separately and are never called cosmetic.
func initCommands(b []byte) ([]byte, bool) {
	var out []byte
	for len(b) > 0 {
		if len(b) < 3 || int(b[2])+3 > len(b) {
			return nil, false
		}
		n := int(b[2])
		kind := b[0]
		switch kind {
		case 0x05, 0x15, 0x39:
			kind = 'D'
		case 0x03, 0x13, 0x23, 0x29:
			kind = 'G'
		}
		out = append(out, kind, b[2])
		out = append(out, b[3:3+n]...)
		b = b[3+n:]
	}
	return out, len(out) > 0
}

// Describe uses the same tree, GPIO and joypad parsers as Convert. It never writes.
func Describe(input []byte) (*Description, error) {
	t, e := Parse(input)
	if e != nil {
		return nil, refuse("This is not a valid DTB file (%v).", e)
	}
	d := &Description{Model: t.Root.String("model"), Compatible: t.Root.Strings("compatible"), Firmware: "Unknown firmware", Sticks: "Not described", Panel: "Not described", Driver: "Not described", Facts: map[string]Fact{}, EMMC: "Not described", WiFi: "Not described"}
	put := func(k, v string, cosmetic bool) {
		if v != "" {
			d.Facts[k] = Fact{v, cosmetic}
		}
	}
	props := func(n *Node, prefix string, names []string, cosmetic bool) {
		if n == nil {
			return
		}
		for _, p := range names {
			if v, ok := n.Get(p); ok {
				value := fmt.Sprintf("%x", v)
				if len(v) == 0 {
					value = "yes"
				} else if cs, ok := n.Cells(p); ok && len(cs) <= 4 {
					value = fmt.Sprint(cs)
				}
				put(prefix+" / "+p, value, cosmetic)
			}
		}
	}
	gpios := func(n *Node, prop, key string) {
		if n == nil {
			return
		}
		if n.Has(prop) {
			gs, err := t.GPIOs(n, prop)
			if err != nil {
				put(key, "Unreadable GPIO", false)
				return
			}
			var v []string
			for _, g := range gs {
				v = append(v, g.String())
			}
			put(key, strings.Join(v, ", "), false)
		}
	}
	refs := func(n *Node, prop, key string) {
		if n == nil {
			return
		}
		cs, ok := n.Cells(prop)
		if !ok || len(cs) == 0 {
			return
		}
		var values []string
		for len(cs) > 0 {
			ref := t.Phandle(cs[0])
			if ref == nil {
				put(key, "Unresolved reference", false)
				return
			}
			count := uint32(0)
			cellProp := map[string]string{"io-channels": "#io-channel-cells", "pwms": "#pwm-cells", "sound-dai": "#sound-dai-cells"}[prop]
			if cellProp != "" {
				var ok bool
				count, ok = ref.U32(cellProp)
				if !ok {
					put(key, "Unknown reference format", false)
					return
				}
			}
			if uint64(count)+1 > uint64(len(cs)) {
				put(key, "Truncated reference", false)
				return
			}
			values = append(values, fmt.Sprintf("%s %v", ref.Path(), cs[1:1+count]))
			cs = cs[1+count:]
		}
		put(key, strings.Join(values, ", "), false)
	}

	var supply func(*Node, string, int) string
	supply = func(n *Node, p string, depth int) string {
		if n == nil || depth > 4 {
			return ""
		}
		ph, ok := n.U32(p)
		if !ok {
			return ""
		}
		r := t.Phandle(ph)
		if r == nil {
			return "Unresolved power supply"
		}
		label := r.String("regulator-name")
		if label == "" {
			label = r.Name
		}
		// Fixed regulator labels vary between firmwares; the switch and voltage do not.
		if r.Compatible("regulator-fixed") {
			label = "Fixed rail"
		}
		min, _ := r.U32("regulator-min-microvolt")
		max, _ := r.U32("regulator-max-microvolt")
		value := fmt.Sprintf("%s (%d–%d µV)", label, min, max)
		for _, p := range []string{"gpio", "gpios"} {
			if g, ok, _ := t.GPIO(r, p); ok {
				value += " " + g.String()
			}
		}
		if r.Has("enable-active-high") {
			value += " enable high"
		}
		if parent := supply(r, "vin-supply", depth+1); parent != "" {
			value += " from " + parent
		}
		return value
	}
	panel := panelNode(t)
	if panel != nil {
		d.Panel = strings.Join(panel.Strings("compatible"), ", ")
		if init, ok := panel.Get("panel-init-sequence"); ok {
			commands, valid := initCommands(init)
			if valid {
				d.Init = digest(commands)
			} else {
				d.Init = "unreadable: " + digest(init)
			}
			put("Panel start-up commands", d.Init, false)
			var waits []string
			rest := init
			command := 0
			for len(rest) >= 3 && int(rest[2])+3 <= len(rest) {
				command++
				if rest[1] != 0 {
					waits = append(waits, fmt.Sprintf("command %d: %d ms", command, rest[1]))
				}
				rest = rest[3+int(rest[2]):]
			}
			if len(waits) == 0 {
				waits = append(waits, "no waits")
			}
			put("Panel command waits", strings.Join(waits, ", "), false)
		}
		props(panel, "Panel", []string{"dsi,flags", "dsi,format", "dsi,lanes", "prepare-delay-ms", "reset-delay-ms", "init-delay-ms", "enable-delay-ms", "disable-delay-ms", "unprepare-delay-ms", "panel-exit-sequence"}, false)
		props(panel, "Panel size", []string{"width-mm", "height-mm"}, true)
		gpios(panel, "reset-gpios", "Panel reset")
		gpios(panel, "enable-gpios", "Panel enable")
		put("Panel power", supply(panel, "power-supply", 0), false)
		if nt := panelTiming(t, panel); nt != nil {
			value := func(p string) uint32 {
				cs, ok := nt.Cells(p)
				if !ok {
					return 0
				}
				if len(cs) == 1 {
					return cs[0]
				}
				if len(cs) == 3 {
					return cs[1]
				}
				return 0
			}
			get := func(p string) float64 { return float64(value(p)) }
			d.Width, d.Height = value("hactive"), value("vactive")
			ht := get("hactive") + get("hfront-porch") + get("hsync-len") + get("hback-porch")
			vt := get("vactive") + get("vfront-porch") + get("vsync-len") + get("vback-porch")
			if ht > 0 && vt > 0 {
				d.Refresh = get("clock-frequency") / (ht * vt)
			}
			for _, p := range timingProps {
				if cs, ok := nt.Cells(p); ok {
					if len(cs) == 3 {
						cs = cs[1:2]
					}
					put("Panel timing / "+p, fmt.Sprint(cs), false)
				}
			}
		}
	}
	c := &conv{in: t, res: &Result{}}
	err := c.findJoypad()
	pad := c.inPad
	android := err == ErrAlreadyAndroid
	switch {
	case android:
		d.Firmware = "andr36oid / Android (351droid-style bindings)"
		c.buttons = map[uint32]GPIO{}
		for _, ch := range pad.Children {
			if code, ok := ch.U32("linux,code"); ok {
				if g, has, _ := t.GPIO(ch, "gpios"); has {
					c.buttons[code] = g
				}
			}
		}
	case err == nil && c.padKind == "arkos":
		d.Firmware = "ArkOS / dArkOS (Linux BSP)"
	case err == nil && c.padKind == "emuelec":
		d.Firmware = "Stock EmuELEC (Linux BSP)"
	case firstActive(t, "adc-joystick") != nil:
		d.Firmware = "Mainline Linux (ROCKNIX / AmberELEC-style bindings)"
		pad = firstActive(t, "adc-joystick")
	}
	if mainlineTree(t) {
		d.Firmware = "Mainline Linux (ROCKNIX / AmberELEC-style bindings)"
	}

	if pad != nil {
		d.Driver = strings.Join(pad.Strings("compatible"), ", ")
		d.Sticks = "Not described"
		if count, ok := pad.U32("amux-count"); ok {
			d.Sticks = fmt.Sprintf("%d analog axes (%d sticks)", count, count/2)
		} else if pad.Compatible("adc-joystick") {
			d.Sticks = fmt.Sprintf("%d analog axes", len(pad.Children))
		} else if pad.Has("rocker-gpios") {
			d.Sticks = "2 analog sticks (EmuELEC multiplexer)"
		}
		put("Gamepad driver", d.Driver, false)
		for code, g := range c.buttons {
			name := keyNames[code]
			if name == "" {
				name = fmt.Sprintf("key %d", code)
			}
			d.Buttons = append(d.Buttons, name)
			put("Button "+name, g.String(), false)
		}
		for _, p := range []string{"amux-a-gpios", "amux-b-gpios", "amux-en-gpios", "rocker0-gpios", "rocker1-gpios", "rocker-gpios"} {
			gpios(pad, p, "Sticks / "+p)
		}
		refs(pad, "io-channels", "Sticks / ADC channels")
		props(pad, "Sticks", []string{"amux-channel-mapping", "invert-absx", "invert-absy", "invert-absrx", "invert-absry"}, false)
	}
	t.Walk(func(n *Node) {
		if !active(n) {
			return
		}
		if n.Compatible("gpio-keys") || n.Compatible("adc-keys") || n.Compatible("gpio-keys-polled") {
			for _, ch := range n.Children {
				if !active(ch) {
					continue
				}
				code, ok := ch.U32("linux,code")
				if !ok {
					continue
				}
				name := keyNames[code]
				switch code {
				case 114:
					name = "volume down"
				case 115:
					name = "volume up"
				case 704:
					name = "Fn"
				}
				if name == "" {
					name = fmt.Sprintf("key %d", code)
				}
				d.Buttons = append(d.Buttons, name)
				gpios(ch, "gpios", "Button "+name)
				props(ch, "Button "+name, []string{"press-threshold-microvolt"}, false)
			}
			refs(n, "io-channels", "Buttons / ADC channel")
		}
		if n.Compatible("pwm-backlight") {
			gpios(n, "enable-gpios", "Backlight enable")
			refs(n, "pwms", "Backlight PWM")
			if pwm, ok := n.Cells("pwms"); ok && len(pwm) > 0 {
				if controller := t.Phandle(pwm[0]); controller != nil {
					if groups, ok := controller.Cells("pinctrl-0"); ok {
						var pins []string
						for _, ph := range groups {
							group := t.Phandle(ph)
							if group == nil {
								continue
							}
							if entries, e := t.Pins(group); e == nil {
								for _, p := range entries {
									pins = append(pins, GPIO{Bank: p.Bank, Pin: p.Pin}.Name())
								}
							}
						}
						sort.Strings(pins)
						put("Backlight PWM pins", strings.Join(pins, ", "), false)
					}
				}
			}
		}
		if n.Compatible("gpio-leds") {
			for _, ch := range n.Children {
				if !active(ch) {
					continue
				}
				if g, ok, _ := t.GPIO(ch, "gpios"); ok {
					put("LED "+g.Name(), g.String(), false)
					put("LED "+g.Name()+" label", ch.String("label"), true)
					put("LED "+g.Name()+" trigger", ch.String("linux,default-trigger"), true)
				}
			}
		}
		for _, p := range n.Props {
			lower := strings.ToLower(p.Name)
			key := ""
			switch lower {
			case "hp-det-gpio", "hp-det-gpios", "hp-detect-gpios", "simple-audio-card,hp-det-gpio", "simple-audio-card,hp-det-gpios":
				key = "Headphone detect"
			case "dc_det_gpio", "dc-det-gpios":
				key = "Charger detect"
			case "rumble-gpio", "rumble-gpios", "motor-gpio", "motor-gpios", "moto-gpio", "moto-gpios":
				key = "Vibration"
			case "spk-ctl-gpios", "spk-con-gpio":
				key = "Speaker switch"
			case "wifi,poweren_gpio":
				key = "Wi-Fi power"
			case "wifi,host_wake_irq":
				key = "Wi-Fi wake"
			case "charge_blue_gpio", "charge_red_gpio", "work_blue_gpio", "work_red_gpio", "red-gpio", "green-gpio", "blue-gpio":
				key = "LED / " + lower
			}
			if key != "" {
				gpios(n, p.Name, key)
			}
		}
		if n.Compatible("regulator-fixed") && strings.Contains(strings.ToLower(n.Name+" "+n.String("regulator-name")), "host") {
			gpios(n, "gpio", "USB host power")
			put("USB host enable high", fmt.Sprint(n.Has("enable-active-high")), false)
		}
		for _, comp := range n.Strings("compatible") {
			if strings.Contains(comp, "rk817") && strings.Contains(comp, "codec") {
				put("Audio codec", comp, false)
			}
			if comp == "rockchip,rk805" || comp == "rockchip,rk808" || comp == "rockchip,rk809" || comp == "rockchip,rk816" || comp == "rockchip,rk817" {
				put("PMIC", comp, false)
			}
		}
		if n.Compatible("rockchip,rk817") {
			put("PMIC", "rockchip,rk817", false)
			refs(n, "interrupt-parent", "PMIC interrupt controller")
			props(n, "PMIC", []string{"interrupts"}, false)
		}
		if strings.Contains(n.Name, "sound") || strings.Contains(n.Name, "codec") {
			for _, p := range []string{"audio-routing", "simple-audio-card,routing", "routing"} {
				if n.Has(p) {
					put("Audio routing / "+p, strings.Join(n.Strings(p), " → "), false)
				}
			}
			if n.Has("use-ext-amplifier") {
				put("Audio external amplifier", "yes", false)
			}
		}
		if n.Has("sound-dai") {
			refs(n, "sound-dai", "Audio connection / "+n.Name)
		}
		if n.Name == "dwmmc@ff390000" || n.Name == "mmc@ff390000" {
			d.EMMC = "Enabled in DTB (presence is not probed)"
		}
		if n.Has("wifi_chip_type") {
			d.WiFi = n.String("wifi_chip_type")
			put("Wi-Fi chip", d.WiFi, false)
		}
		if n.Has("supports-sdio") && !n.Has("supports-sd") {
			if d.WiFi == "Not described" {
				d.WiFi = "SDIO device; chip unknown"
			}
			put("Wi-Fi SDIO", "enabled", false)
		}
	})
	if n := t.Node("/dwmmc@ff390000"); n != nil && !active(n) {
		d.EMMC = "Disabled in DTB (physical presence unknown)"
	}
	sort.Strings(d.Buttons)
	return d, nil
}

// ProfileDTB is a release profile's andr36oid kernel DTB, never its U-Boot DTB.
type ProfileDTB struct {
	ID, Name string
	DTB      []byte
}
type Match struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Kind        string   `json:"kind"`  // exact, close
	Score       int      `json:"score"` // similarity, not a probability
	Cosmetic    bool     `json:"cosmetic"`
	Differences []string `json:"differences"`
}

// Compare requires the same SoC, panel commands, resolution and basic button
// wiring. A similar panel or family alone is not enough to identify a console.
func Compare(a, b *Description) *Match {
	rk := func(d *Description) bool {
		for _, s := range d.Compatible {
			if s == "rockchip,rk3326" || s == "rockchip,px30" {
				return true
			}
		}
		return false
	}
	if !rk(a) || !rk(b) || a.Init == "" || strings.HasPrefix(a.Init, "unreadable:") || a.Init != b.Init || a.Width == 0 || a.Width != b.Width || a.Height != b.Height {
		return nil
	}
	for _, key := range []string{"Button up", "Button A"} {
		if a.Facts[key].Value == "" || a.Facts[key].Value != b.Facts[key].Value {
			return nil
		}
	}
	m := &Match{Kind: "exact", Score: 100, Cosmetic: true, Differences: []string{}}
	keys := map[string]bool{}
	for k := range a.Facts {
		keys[k] = true
	}
	for k := range b.Facts {
		keys[k] = true
	}
	total, same := 0, 0
	for _, k := range sortedKeys(keys) {
		x, y := a.Facts[k], b.Facts[k]
		weight := 1
		if !x.Cosmetic && !y.Cosmetic {
			weight = 3
		}
		total += weight
		if x.Value == y.Value && !strings.HasPrefix(x.Value, "Unreadable") && !strings.HasPrefix(x.Value, "Unresolved") && !strings.HasPrefix(x.Value, "Unknown") && !strings.HasPrefix(x.Value, "Truncated") {
			same += weight
			continue
		}
		av, bv := x.Value, y.Value
		if av == "" {
			av = "not described"
		}
		if bv == "" {
			bv = "not described"
		}
		m.Differences = append(m.Differences, fmt.Sprintf("%s: your DTB %s; profile %s.", k, av, bv))
		if !x.Cosmetic && !y.Cosmetic {
			m.Cosmetic = false
		}
	}
	if total > 0 {
		m.Score = 100 * same / total
	}
	if len(m.Differences) > 0 {
		m.Kind = "close"
		if m.Score == 100 {
			m.Score = 99
		}
	}
	if m.Score < 70 {
		return nil
	}
	return m
}

// MatchProfiles compares converted hardware with release hardware. Source facts
// which conversion deliberately ignores are retained, so defaults cannot hide a
// different headphone, PWM, ADC, PMIC, audio or power connection.
func MatchProfiles(input []byte, converted *Result, profiles []ProfileDTB) ([]Match, error) {
	raw, e := Describe(input)
	if e != nil {
		return nil, e
	}
	hardware := raw
	if converted != nil {
		hardware, e = Describe(converted.Kernel)
		if e != nil {
			return nil, e
		}
		sourceFact := func(k string) bool {
			return k == "Headphone detect" || k == "PMIC" || k == "Audio codec" || strings.HasPrefix(k, "Backlight") || strings.Contains(k, "ADC") || strings.HasPrefix(k, "Audio routing")
		}
		for k := range hardware.Facts {
			if sourceFact(k) {
				if _, ok := raw.Facts[k]; !ok {
					delete(hardware.Facts, k)
				}
			}
		}
		for k, v := range raw.Facts {
			if k == "Headphone detect" {
				// The BSP and Android drivers interpret headphone polarity differently.
				if i := strings.Index(v.Value, " ("); i >= 0 {
					v.Value = v.Value[:i]
				}
			}
			if sourceFact(k) {
				hardware.Facts[k] = v
			}
		}
		// Missing controls must not be invented by the family base.
		for k := range hardware.Facts {
			if strings.HasPrefix(k, "Button ") {
				if _, ok := raw.Facts[k]; !ok {
					delete(hardware.Facts, k)
				}
			}
		}
	}
	var matches []Match
	for _, p := range profiles {
		d, err := Describe(p.DTB)
		if err != nil {
			return nil, fmt.Errorf("profile %s: %w", p.ID, err)
		}
		// Headphone polarity in BSP is driver-specific, but the pin is hardware.
		if converted != nil {
			if f, ok := d.Facts["Headphone detect"]; ok {
				if i := strings.Index(f.Value, " ("); i >= 0 {
					f.Value = f.Value[:i]
				}
				d.Facts["Headphone detect"] = f
			}
		}
		if m := Compare(hardware, d); m != nil {
			m.ID, m.Name = p.ID, p.Name
			if converted != nil && len(converted.Warnings) > 0 {
				m.Kind = "close"
				m.Cosmetic = false
				if m.Score == 100 {
					m.Score = 99
				}
				for _, w := range converted.Warnings {
					m.Differences = append(m.Differences, "Conversion uncertainty: "+w)
				}
			}
			matches = append(matches, *m)
		}
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].Score != matches[j].Score {
			return matches[i].Score > matches[j].Score
		}
		if matches[i].Kind != matches[j].Kind {
			return matches[i].Kind == "exact"
		}
		return matches[i].ID < matches[j].ID
	})
	return matches, nil
}
