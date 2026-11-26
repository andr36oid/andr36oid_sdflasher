package ui

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"github.com/andr36oid/andr36oid-sdflasher/internal/catalog"
	"github.com/andr36oid/andr36oid-sdflasher/internal/firmware"
	"github.com/andr36oid/andr36oid-sdflasher/internal/flash"
	"github.com/andr36oid/andr36oid-sdflasher/internal/i18n"
	"github.com/andr36oid/andr36oid-sdflasher/internal/jobs"
	"github.com/andr36oid/andr36oid-sdflasher/internal/platform"
)

// stepButtons are a step page's Back and Next.
func (s *screen) stepButtons(step int) (*widget.Button, *widget.Button) {
	var back *widget.Button
	if step > 0 {
		back = widget.NewButton(s.t("Back"), func() { s.showStep(s.before(step)) })
		s.backs[step] = back
	}
	next := widget.NewButton(s.t("Next"), func() { s.next(step) })
	next.Importance = widget.HighImportance
	s.nexts[step] = next
	return back, next
}

// 1. Start: what the user wants to do.

func (s *screen) startPage() fyne.CanvasObject {
	texts := [3][2]string{
		{"Set up a new card", "Erases the card and installs andr36oid."},
		{"Update a card", "Keeps apps, settings, saves and games."},
		{"Fix or change a card", "Hotfixes, device trees, kernel, boot options, restore an interrupted update."},
	}
	list := container.NewVBox()
	for i, x := range texts {
		task := i
		s.startCards[i] = newChoiceCard(s.t(x[0]), s.t(x[1]), func() { s.setTask(task) })
		list.Add(s.startCards[i])
	}
	s.setTask(s.task)
	_, next := s.stepButtons(stepStart)
	return pageView(title(s.t("What do you want to do?")), wrapped(s.t("Nothing is written to a card before the last step.")), list, nil, next)
}

// setTask chooses between a new card, an update and the fix flows.
func (s *screen) setTask(task int) {
	s.task = task
	for i, c := range s.startCards {
		if c != nil {
			c.setSelected(i == task)
		}
	}
	if task == taskFix {
		s.ready()
		return
	}
	updating := task == taskUpdate
	if updating != s.updating {
		s.eraseOK = false
	}
	s.updating = updating
	if s.im != nil && s.consoleList != nil {
		// an update takes the card's own profile; a new card waits for a pick
		s.autoProfile()
	}
	if s.updating && s.card != nil {
		s.noROMs.SetChecked(s.card.NoROMs)
	}
	if s.noROMs != nil {
		if s.updating || s.busy {
			s.noROMs.Disable()
		} else {
			s.noROMs.Enable()
		}
	}
	s.refreshCards()
	s.ready()
}

// 2. Release: the newest is chosen; another one or a file from disk on request.

func (s *screen) releasePage() fyne.CanvasObject {
	s.releaseCard = newChoiceCard("", "", nil)
	s.releaseCard.selected = true
	s.releaseLabel = wrapped("")
	s.progress = widget.NewProgressBar()
	s.progress.Hide()
	other := quiet(s.t("Other releases..."), s.releases)
	local := quiet(s.t("Use a file from this computer..."), s.chooseImage)
	s.stopLoad = widget.NewButton(s.t("Stop"), func() {
		if s.cancel != nil {
			s.cancel()
		}
	})
	s.stopLoad.Hide()
	back, next := s.stepButtons(stepImage)
	s.variantBox = container.NewVBox()
	s.variantBox.Hide()
	body := container.NewVBox(s.releaseCard, s.variantBox, container.NewHBox(other, layout.NewSpacer(), local), s.releaseLabel, s.progress)
	s.releaseLead = wrapped("")
	return pageView(title(s.t("Which release?")), s.releaseLead, body, nil, back, s.stopLoad, next)
}

// fileText is a release file from this computer in words: its size, and the build
// date and the kernel and graphics its name tells.
func (s *screen) fileText(name string, size int64) string {
	parts := []string{humanBytes(size)}
	if t, ok := firmware.BuildDate(name); ok {
		parts = append(parts, s.t("built %s", t.Format("2006-01-02")))
	}
	if k, g, ok := catalog.Variant(name); ok {
		parts = append(parts, s.variantText(k, g))
	}
	return strings.Join(parts, " - ")
}

// releaseLeadText is the sentence under the Release page's title: how the release
// shown was chosen.
func (s *screen) releaseLeadText() string {
	switch {
	case s.localFile != "" && s.asset == nil:
		return s.t("You chose a file from this computer.")
	case s.asset != nil && len(s.assets) > 0 && s.assets[0].URL != s.asset.URL:
		return s.t("You chose another release.")
	}
	return s.t("The newest release is chosen for you.")
}

func (s *screen) refreshRelease() {
	if s.releaseCard == nil {
		return
	}
	c := s.releaseCard
	if s.releaseLead != nil {
		s.releaseLead.SetText(s.releaseLeadText())
	}
	switch {
	case s.im != nil && s.asset == nil && s.localFile != "":
		name := filepath.Base(s.localFile)
		c.setText(shown(s.im.Version), name+"\n"+s.fileText(name, s.localSize)+" - "+s.t("%d device profiles", len(s.im.Profiles)))
		c.setTag("")
	case s.im != nil && (s.asset == nil || s.im.Source == s.asset.URL):
		c.setText(shown(s.im.Version), filepath.Base(s.im.Source)+" - "+s.t("%d device profiles", len(s.im.Profiles)))
		c.setTag("")
	case s.asset == nil && s.localFile != "":
		// being unpacked and checked
		name := filepath.Base(s.localFile)
		c.setText(name, s.fileText(name, s.localSize))
		c.setTag("")
	case s.asset != nil:
		detail := s.t("%s to download", humanBytes(s.asset.Size))
		if k, g, ok := catalog.Variant(s.asset.Name); ok {
			detail += " - " + s.variantText(k, g)
		}
		c.setText(s.asset.Release, detail+"\n"+s.asset.Name)
		c.setTag("")
		if len(s.assets) > 0 && s.assets[0].URL == s.asset.URL {
			c.setTag(s.t("newest"))
		}
	case s.assetsLooking:
		c.setText(s.t("Checking GitHub releases..."), "")
		c.setTag("")
	case s.assetsErr != nil:
		c.setText(s.t("The list of releases could not be loaded."), s.explain(s.assetsErr)+"\n"+s.t("Use a file from this computer, or try Other releases again."))
		c.setTag("")
	default:
		c.setText(s.t("Choose a release to see its supported consoles and panels."), "")
		c.setTag("")
	}
	s.refreshVariant()
	// Stop is there while a release is downloaded or checked, nothing is written then
	if s.stopLoad != nil {
		if s.busy && s.cancel != nil && s.progress.Visible() {
			s.stopLoad.Show()
		} else {
			s.stopLoad.Hide()
		}
	}
}

// 3. Card: every drive as a row; what is on the chosen card on its row.

func (s *screen) cardPage() fyne.CanvasObject {
	s.cardRows = container.NewVBox()
	s.cardLabel = wrapped("")
	s.cardNote = container.NewVBox()
	s.refresh = quiet(s.t("Refresh cards"), s.listDrives)
	s.allCheck = widget.NewCheck(s.t("Show all drives (advanced)"), nil)
	s.allCheck.SetChecked(s.allDrives)
	s.allCheck.OnChanged = s.setAllDrives
	back, next := s.stepButtons(stepCard)
	body := container.NewVBox(s.cardRows, s.cardLabel, s.cardNote, container.NewHBox(s.refresh), s.allCheck)
	return pageView(title(s.t("Which card?")), wrapped(s.t("Put the microSD card into this computer.")+" "+s.t("The card is only read now. Nothing is written before the last step.")), body, nil, back, next)
}

// builtInSlot: the computer's own SD slot, which Linux names mmcblk and macOS
// "Built In SDXC Reader".
func builtInSlot(d platform.Drive) bool {
	return strings.HasPrefix(filepath.Base(d.Path), "mmcblk") || strings.Contains(strings.ToLower(d.Name), "built in sd")
}

// driveTitle is a drive in words: what it is and its size, and its device path
// when another listed drive has the same name and size.
func (s *screen) driveTitle(d platform.Drive) string {
	title := s.plainDriveTitle(d)
	for _, o := range s.drives {
		if o.Path != d.Path && s.plainDriveTitle(o) == title {
			return title + " (" + d.Path + ")"
		}
	}
	return title
}

func (s *screen) plainDriveTitle(d platform.Drive) string {
	name := shown(d.Name)
	if builtInSlot(d) {
		name = s.t("SD card in the built-in slot")
	}
	return name + " - " + cardSize(d.Size)
}

// cardSize is the size of a card or drive as every page shows it, as in "62.6 GB".
func cardSize(n int64) string {
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

// driveLabel is a drive with its device path, where one line has to say it all.
func (s *screen) driveLabel(d platform.Drive) string {
	label := s.driveTitle(d) + " - " + d.Path
	if d.Fixed {
		label = s.t("Not a removable card") + ": " + label
	}
	if d.WriteProtected {
		label += " - " + s.t(platform.WriteProtectedReason)
	}
	return label
}

// driveUsable: the row can be chosen.
func (s *screen) driveUsable(d platform.Drive) bool {
	return !d.WriteProtected && (!d.Fixed || s.allDrives)
}

func (s *screen) chosen(d platform.Drive) bool {
	return s.drive != nil && platform.Same(*s.drive, d)
}

// cardText says what is on the inspected card.
func (s *screen) cardText() string {
	c := s.card
	switch {
	case c == nil:
		return ""
	case c.Installed && !c.Treble:
		return s.t("Legacy andr36oid - will migrate to Treble")
	case c.Installed && c.DataCard:
		return s.t("Holds the data of an andr36oid eMMC install")
	case c.Installed:
		name := c.Profile
		if s.im != nil {
			// a hidden copy at a board's old folder is named as the listed profile
			id := firmware.ListedAs(s.im.Profiles, c.Profile)
			for _, p := range s.im.Profiles {
				if p.ID == id {
					name = shown(p.Name)
				}
			}
		}
		if name == "" {
			return s.t("Holds andr36oid")
		}
		return s.t("Holds andr36oid for %s", name)
	}
	return s.t("New installation required") + ": " + s.cardReason(c.Reason)
}

// cardReason says in plain words why a card holds no andr36oid that can be
// updated (flash.InspectCard's Reason).
func (s *screen) cardReason(reason string) string {
	switch {
	case reason == "BOOT filesystem was not recognized":
		return s.t("Its BOOT partition could not be read.")
	case reason == "This is not a recognized andr36oid installation":
		return s.t("It does not hold andr36oid.")
	case reason == "The existing Android device tree was not found":
		return s.t("Its BOOT partition has no Android device tree.")
	case reason == "Unrecognized legacy MBR layout":
		return s.t("Its partitions are not laid out the way andr36oid lays them out.")
	case strings.HasPrefix(reason, "This card has not finished its first boot"):
		return s.t("It was written, but it has not finished its first start in a console yet, so it has no data partition.")
	case reason == "The userdata filesystem was not recognized":
		return s.t("Its data partition (userdata) is not formatted. The card has not finished its first start in a console yet, or its data partition was damaged.")
	case reason != "":
		// layout.Read: no partition table, or one that is not andr36oid's
		return s.t("It has no andr36oid partition table. It may be new, or hold another system or other files.") + " (" + reason + ")"
	}
	return s.t("It does not hold andr36oid.")
}

func (s *screen) refreshCards() {
	if s.cardRows == nil {
		return
	}
	s.cardRows.RemoveAll()
	for _, d := range s.drives {
		d := d
		var lines []string
		if d.External {
			lines = append(lines, s.t("This reader reports a fixed disk. Check that this is your SD card."))
		}
		if d.WriteProtected {
			lines = append(lines, s.t("This card can't be used: %s.", s.t(platform.WriteProtectedReason)))
		}
		if s.chosen(d) {
			if s.inspecting {
				lines = append(lines, s.t("Inspecting the card. Your computer may request administrator access."))
			} else if text := s.cardText(); text != "" {
				lines = append(lines, text)
			}
		}
		// an andr36oid card, known from the partition names of the listing (no
		// administrator rights needed): updating it is the way to keep its data
		ours := !s.updating && s.driveUsable(d) && d.LooksLikeAndr36oid() && !(s.chosen(d) && s.card != nil && !s.card.Installed)
		if ours && !(s.chosen(d) && s.card != nil) {
			lines = append(lines, s.t("Holds andr36oid"))
		}
		lines = append(lines, d.Path)
		row := newChoiceCard(s.driveTitle(d), strings.Join(lines, "\n"), func() { s.pickDrive(d) })
		if ours && !s.busy {
			update := widget.NewButton(s.t("Update it instead"), func() {
				s.setTask(taskUpdate)
				s.pickDrive(d)
			})
			update.Importance = widget.HighImportance
			row.setAction(update)
		}
		switch {
		case d.Fixed:
			row.setTag(s.t("Not a removable card"))
		}
		row.setSelected(s.chosen(d))
		row.setDisabled(s.busy || !s.driveUsable(d))
		s.cardRows.Add(row)
	}
	switch {
	case s.listing:
		s.cardLabel.SetText(s.t("Looking for cards..."))
	case s.lostDrive != "" && s.drive == nil:
		s.cardLabel.SetText(s.t("The card you chose (%s) is no longer there, or another card is in its place. Nothing was written to it. Put it in again and choose it, or choose another card.", s.lostDrive))
	case s.listed && len(s.drives) == 0:
		s.cardLabel.SetText(s.t("No removable cards found. Insert a card and refresh."))
	case s.listed && s.drive == nil:
		s.cardLabel.SetText(s.t("Insert a microSD card, then select it below."))
	default:
		s.cardLabel.SetText("")
	}
	s.cardLabel.Importance = widget.MediumImportance
	if s.cardLabel.Text == "" {
		s.cardLabel.Hide()
	} else {
		s.cardLabel.Show()
	}
}

// refreshCardNote says, under the rows, when the chosen card doesn't fit the task,
// with the way on.
func (s *screen) refreshCardNote() {
	if s.cardNote == nil {
		return
	}
	s.cardNote.RemoveAll()
	if s.card == nil || s.drive == nil || s.inspecting {
		return
	}
	switch {
	case s.updating && !s.card.Installed:
		s.cardNote.Add(noteCard(noteWarning, wrapped(s.t("This card has no andr36oid to update.")+" "+s.cardReason(s.card.Reason)+" "+s.t("Choose another card, or set this one up as a new card. That erases it.")),
			container.NewHBox(widget.NewButton(s.t("Set it up as a new card"), func() { s.setTask(taskNew) }))))
	case s.tooSmall():
		s.cardNote.Add(noteCard(noteError, wrapped(s.tooSmallText())))
	case !s.updating && s.card.Installed:
		note := []fyne.CanvasObject{wrapped(s.t("This card already holds andr36oid. Setting it up again erases everything on it, including apps, saves and games. To keep them, update it instead."))}
		if !s.drive.LooksLikeAndr36oid() {
			// otherwise the card's row has the button
			note = append(note, container.NewHBox(widget.NewButton(s.t("Update it instead"), func() { s.setTask(taskUpdate) })))
		}
		s.cardNote.Add(noteCard(notePlain, note...))
	case s.updating && s.card.DataCard:
		s.cardNote.Add(noteCard(notePlain, wrapped(s.t("This is the data card of an eMMC install. Updating it makes it bootable again, and the console will start from it instead of the eMMC.")+" "+s.t(dataCardFirstStart))))
	}
}

// setAllDrives switches listing fixed disks on (after the warning) or off.
func (s *screen) setAllDrives(on bool) { s.changeAllDrives(on, s.allCheck, s.listDrives) }

func (s *screen) changeAllDrives(on bool, check *widget.Check, refresh func()) {
	if !on {
		s.allDrives = false
		refresh()
		return
	}
	if s.allDrives {
		return
	}
	s.agreeDialog(s.t("Show all drives?"), s.t("This also lists hard drives, SSDs and other disks that are not a USB card reader or an SD slot. Pick the wrong one and everything on it is gone for good: your files, other operating systems, backups.\n\nThe disk your computer runs from is never listed, but every other disk is. andr36oid only supports microSD cards, so nobody can help with a disk written this way.\n\nUse this only if you know exactly which disk is your card, for example a card reader that shows up as an internal disk."), s.t("I understand that choosing the wrong disk erases it, and that this is unsupported."), func(ok bool) {
		s.allDrives = ok
		setCheckSilently(s.allCheck, ok)
		if !ok {
			setCheckSilently(check, false)
			return
		}
		refresh()
	})
}

func setCheckSilently(check *widget.Check, value bool) {
	if check == nil {
		return
	}
	changed := check.OnChanged
	check.OnChanged = nil
	check.SetChecked(value)
	check.OnChanged = changed
}

// listDrives looks for cards again. The chosen card stays chosen while it is there.
func (s *screen) listDrives() {
	if s.listing {
		return
	}
	s.listing = true
	s.refreshCards()
	if s.refresh != nil {
		s.refresh.Disable()
	}
	all := s.allDrives
	background(func() {
		ds, e := listDrives(all)
		s.do(func() {
			s.listing = false
			s.listed = true
			if s.refresh != nil && !s.busy {
				s.refresh.Enable()
			}
			if e != nil {
				s.logf("listing drives failed: %v", e)
				s.refreshCards()
				s.cardLabel.SetText(s.listError(e))
				s.cardLabel.Show()
				return
			}
			s.logf("%d drive(s) found", len(ds))
			for _, d := range ds {
				s.logf("  %s (%s, %d bytes, fixed %v, external %v, write-protected %v)", d.Path, d.Name, d.Size, d.Fixed, d.External, d.WriteProtected)
			}
			s.setDrives(ds)
		})
	})
}

// listError is the card step's text when the computer's disks could not be
// listed: what is known about the error (an i18n message or cause), or the way on.
func (s *screen) listError(e error) string {
	text := s.t("Could not list cards") + ". "
	if key, args, ok := i18n.Find(e); ok {
		text += s.t(key, args...)
	} else {
		text += s.t("Nothing was written to any card. Choose Refresh to look again; if it keeps failing, close the flasher and start it again.")
	}
	return text + "\n" + s.t("Technical details") + ": " + e.Error()
}

// listDrives lists the cards, or every drive with all; background runs slow work
// off the window's goroutine. The tests replace both.
var listDrives = func(all bool) ([]platform.Drive, error) {
	if all {
		return platform.ListAll()
	}
	return platform.List()
}

var background = func(f func()) { go f() }

// setDrives shows a new listing; a chosen card that is gone is no longer chosen.
func (s *screen) setDrives(ds []platform.Drive) {
	s.drives, s.listed = ds, true
	if s.drive != nil {
		still := false
		for _, d := range ds {
			if platform.Same(d, *s.drive) && s.driveUsable(d) {
				still = true
			}
		}
		if !still {
			s.logf("the chosen card %s is gone", s.drive.Path)
			s.lostDrive = s.driveTitle(*s.drive)
			s.drive, s.card = nil, nil
		}
	}
	s.refreshCards()
	s.ready()
}

func (s *screen) pickDrive(d platform.Drive) {
	if s.busy || !s.driveUsable(d) || (s.chosen(d) && s.card != nil) {
		return
	}
	s.inspectDrive(d)
}

func (s *screen) inspectDrive(d platform.Drive) { s.inspectDriveThen(d, nil) }

var inspectCard = func(d platform.Drive) (jobs.Result, error) {
	return jobs.Run(jobs.Request{Action: "inspect", Drive: d}, nil)
}

// inspectDriveThen only continues after a fresh card fingerprint is available.
func (s *screen) inspectDriveThen(d platform.Drive, then func()) {
	s.lostDrive = ""
	s.drive = &d
	s.card = nil
	s.eraseOK = false
	s.inspecting = true
	s.logf("inspecting %s", d.Path)
	s.setBusy(true)
	s.activity = actReadCard
	background(func() {
		result, e := inspectCard(d)
		s.do(func() {
			s.inspecting = false
			if e != nil {
				s.logf("inspection failed: %v", e)
				s.drive = nil
				s.setBusy(false)
				// inspecting only reads the card
				e = fmt.Errorf("%w; %w", e, flash.StateUntouched.New())
				if s.errorIs(e, i18n.CauseElevationRefused, i18n.CauseHelperStopped) {
					// the administrator prompt was cancelled: offered once more
					s.ask(s.t("The card could not be read"), s.explain(e)+"\n\n"+s.t("Technical details")+":\n"+e.Error(), s.t("Try again"), func(ok bool) {
						if ok {
							s.pickDrive(d)
						}
					})
					return
				}
				s.showError(e)
				return
			}
			s.card = result.Card
			if s.card != nil {
				s.logf("card: installed %v, treble %v, profile %q, data card %v", s.card.Installed, s.card.Treble, s.card.Profile, s.card.DataCard)
				if s.card.Installed && s.updating {
					s.noROMs.SetChecked(s.card.NoROMs)
				}
			}
			s.autoProfile()
			s.setBusy(false)
			if then != nil && s.card != nil {
				then()
			}
		})
	})
}

// 4. Console: a search box and two groups, tested first.

func (s *screen) consolePage() fyne.CanvasObject {
	s.search = widget.NewEntry()
	s.search.SetPlaceHolder(s.t("Search"))
	s.search.OnChanged = func(string) { s.refreshConsoles() }
	s.consoleLead = wrapped("")
	s.consoleList = container.NewVBox()
	s.expBox = container.NewVBox()
	unknown := quiet(s.t("I don’t know my board or panel"), func() {
		s.info(s.t("Finding your board and panel"), s.t("An existing andr36oid card may identify its selected profile. For a new card, use your console’s board markings and the panel information from its supplier. Similar-looking R36S consoles can have different wiring. Choose the board family first; a panel number alone is not enough. If your console is missing here, this release does not ship its profile."), s.win)
	})
	own := quiet(s.t(ownDTBButton), s.chooseOwnDTB)
	s.customLabel = wrapped(s.dtbText())
	s.customClear = quiet(s.t("Use shipped DTB"), s.clearCustom)
	back, next := s.stepButtons(stepConsole)
	body := container.NewVBox(s.search, s.consoleList, container.NewVBox(container.NewHBox(unknown), container.NewHBox(own)),
		container.NewBorder(nil, nil, nil, s.customClear, s.customLabel))
	// the experimental warning sits above the buttons: its tick box and Next are
	// always in sight, its text scrolls inside the card
	return pageView(title(s.t("Which console?")), s.consoleLead, body, s.expBox, back, next)
}

// consoleGroups are the release's profiles that match the search, tested and
// experimental apart (by the image's "experimental" flag, not by folder), in the
// release's order. A hidden profile (a copy at a board's old folder, kept for older
// flashers) is never listed.
func consoleGroups(profiles []firmware.Profile, query string) (tested, experimental []firmware.Profile) {
	words := strings.Fields(strings.ToLower(query))
	for _, p := range profiles {
		if p.Hidden {
			continue
		}
		text := strings.ToLower(shown(p.Name) + " " + p.Name + " " + p.Console + " " + strings.Join(p.AlsoFor, " ") + " " + p.ID)
		ok := true
		for _, w := range words {
			if !strings.Contains(text, w) {
				ok = false
			}
		}
		if !ok {
			continue
		}
		if p.Experimental {
			experimental = append(experimental, p)
		} else {
			tested = append(tested, p)
		}
	}
	return
}

func (s *screen) refreshConsoles() {
	if s.consoleList == nil {
		return
	}
	s.consoleLead.SetText(s.t("Choose your console’s board and screen."))
	last := s.lastProfile()
	if s.card != nil && s.card.Profile != "" && s.im != nil {
		name := ""
		for _, p := range s.im.Profiles {
			if p.ID == last {
				name = shown(p.Name)
			}
		}
		switch {
		case name == "":
			s.consoleLead.SetText(s.t("The card was set up for %s, which the chosen release does not carry. Choose your console below, or go back and choose another release.", shown(s.card.Profile)))
		case s.updating:
			s.consoleLead.SetText(s.t("The card was set up for %s. Change it if this card is for another console.", name))
		default:
			// a new installation: the card's profile is only a hint, the user picks
			s.consoleLead.SetText(s.t("Last time, this card was set up for %s. Choose it again if it is still right.", name))
		}
	}
	s.consoleList.RemoveAll()
	if s.im == nil {
		return
	}
	tested, experimental := consoleGroups(s.im.Profiles, s.search.Text)
	group := func(name string, list []firmware.Profile) {
		if len(list) == 0 {
			return
		}
		s.consoleList.Add(heading(name))
		var items []fyne.CanvasObject
		for _, p := range list {
			id := p.ID
			item := newRadioItem(shown(p.Name), func() { s.chooseProfile(id) })
			item.setSelected(p.ID == s.profile)
			if p.ID == last && !s.updating {
				item.setTag(s.t("last time"))
			}
			items = append(items, item)
		}
		s.consoleList.Add(container.NewGridWithColumns(3, items...))
	}
	group(s.t("Tested"), tested)
	group(s.t("Experimental (nobody on the team has tried these)"), experimental)
	if len(tested)+len(experimental) == 0 {
		s.consoleList.Add(wrapped(s.t("No console matches your search.")))
	}
	s.refreshExperimental()
}

func (s *screen) chooseProfile(id string) {
	if s.busy {
		return
	}
	s.profile, s.profilePicked = id, true
	s.logf("profile %s", id)
	s.refreshConsoles()
	s.ready()
}

// refreshExperimental shows the warning of a chosen experimental profile inside
// the page; Next stays off until it is ticked.
func (s *screen) refreshExperimental() {
	s.expBox.RemoveAll()
	p := s.chosenProfile()
	if p == nil || !p.Experimental {
		return
	}
	id := p.ID
	body := wrapped(s.t("Nobody on the andr36oid team has tested this device tree on real hardware. It can leave the screen black or the buttons dead, and in the worst case put a wrong voltage on part of the board.\n\nSupport for experimental device trees is very limited. If something doesn't work:\n- Report it only in the clone issue tracker: %s\n- Attach all the boot files from a system that works on your console, for example from the SD card it came with: every .dtb file and the other files at the top of its first drive.\n- Answer every question in the issue form.\n\nReports without those files will be closed.", cloneTracker))
	link, _ := url.Parse(cloneTracker)
	check, _, row := wrappedCheck(s.t("I understand that this may not work, that support is very limited, and that I must attach my console's working boot files to any report."), nil)
	check.SetChecked(s.experimentalOK[id])
	check.OnChanged = func(v bool) {
		if s.experimentalOK == nil {
			s.experimentalOK = map[string]bool{}
		}
		s.experimentalOK[id] = v
		s.ready()
	}
	text := container.NewVScroll(container.NewVBox(body, widget.NewHyperlink(cloneTracker, link)))
	text.SetMinSize(fyne.NewSize(0, 120))
	s.expBox.Add(noteCard(noteWarning, heading(s.t("Experimental device tree")+": "+shown(p.Name)), text, row))
}

// 5. Options: storage, the game system, bug fixes; the rest under Advanced.

func (s *screen) optionsPage() fyne.CanvasObject {
	storageCard := noteCard(notePlain, heading(s.t("Storage")), s.storageKept, s.storageBox)
	var fixRow fyne.CanvasObject
	s.fixCheck, s.fixLabel, fixRow = wrappedCheck("", func(v bool) {
		s.applyFixes = v
		s.ready()
	})
	s.fixCheck.SetChecked(s.applyFixes)
	s.fixInfo = wrapped("")
	s.fixBox = noteCard(notePlain, fixRow, s.fixInfo)
	s.fixBox.Hide()
	// one level: every advanced setting is shown at once under Advanced..., each
	// with its help directly below its control
	s.advancedBox = container.NewVBox(
		heading(s.t("Boot options")), s.bootloaderSection(), widget.NewSeparator(),
		heading(s.t("DTB")), s.imageDTBSection(), widget.NewSeparator(),
		heading(s.t("System image")), s.systemSection())
	s.advancedBox.Hide()
	var advanced *widget.Button
	advanced = quiet(s.t("Advanced..."), func() {
		if s.advancedBox.Visible() {
			s.advancedBox.Hide()
		} else {
			s.advancedBox.Show()
		}
	})
	back, next := s.stepButtons(stepOptions)
	body := container.NewVBox(storageCard, s.guestBox, s.fixBox, container.NewHBox(advanced), s.advancedBox)
	return pageView(title(s.t("Options")), nil, body, nil, back, next)
}

// 6. Check and write: everything that will happen; erasing needs the tick box.

func (s *screen) writePage() fyne.CanvasObject {
	s.writeTitle = title("")
	s.summary = container.NewVBox()
	s.writeNotes = container.NewVBox()
	var label *tapLabel
	s.eraseCheck, label, s.eraseRow = wrappedCheck("", func(v bool) {
		s.eraseOK = v
		s.ready()
	})
	label.TextStyle = fyne.TextStyle{Bold: true}
	s.action = widget.NewButton("", s.confirm)
	back, _ := s.stepButtons(stepWrite)
	s.nexts[stepWrite] = nil
	return pageView(s.writeTitle, nil, container.NewVBox(noteCard(notePlain, s.summary), s.writeNotes), s.eraseRow, back, s.action)
}

// needsTick: the write must be confirmed with the tick box (every erase, and any
// write to a drive that may not be the card).
func (s *screen) needsTick() bool {
	return !s.updating || s.drive != nil && (s.drive.Fixed || s.drive.Large())
}

// alsoText lists what happens next to writing andr36oid.
func (s *screen) alsoText() string {
	var parts []string
	if g := s.guestOffer(); g != nil {
		src, _ := catalog.FindGuestSource(g.Distribution)
		parts = append(parts, s.t("%s (%s download)", src.Display, humanBytes(g.DownloadBytes())))
	}
	if s.fixCount > 0 && s.applyFixes {
		parts = append(parts, s.t("bug fixes for this release (%d)", s.fixCount))
	}
	if s.system != "" {
		parts = append(parts, s.systemText())
	}
	if len(parts) == 0 {
		return s.t("Nothing else")
	}
	return strings.Join(parts, ", ")
}

// summarize fills the last page: what will be written where, and what else happens.
// releaseText is the loaded release with its kernel and graphics, as in
// "andr36oid 2026-11-19 - 5.10 - Vulkan".
func (s *screen) releaseText() string {
	text := shown(s.im.Version)
	if k, g, ok := catalog.Variant(filepath.Base(s.im.Source)); ok {
		gpu := "OpenGL ES"
		if g == "vulkan" {
			gpu = "Vulkan"
		}
		text += " - " + k + " - " + gpu
	}
	return text
}

func (s *screen) summarize() {
	if s.summary == nil {
		return
	}
	f := widget.NewForm()
	add := func(key, value string) { f.Append(s.t(key), wrapped(value)) }
	if s.im != nil {
		add("Release", s.releaseText())
	}
	if s.drive != nil {
		// as the card's row on the Card page shows it, with its device path
		add("Card", s.plainDriveTitle(*s.drive)+" - "+s.drive.Path)
	}
	add("Console", s.profileName())
	if s.updating {
		add("Storage", s.t("Kept as it is"))
	} else {
		add("Storage", s.storageText())
	}
	add("Also", s.alsoText())
	if s.custom != "" {
		add("DTB", s.dtbText())
	}
	// boot options only when they differ from what the image brings
	if s.bootloaderOptions != nil {
		if c := s.bootloaderOptions.selection(); c != nil {
			switch {
			case c.Changed():
				add("Boot options", s.bootloaderOptions.summary.Text)
			case c.Build != nil:
				add("Boot options", s.bootloaderSummary(&firmware.BootloaderRecord{Choice: c.Choice, Version: c.Build.Version, Tag: c.Build.Tag}))
			}
		}
	}
	s.summary.Objects = []fyne.CanvasObject{f}
	s.summary.Refresh()

	// what the user is told before anything happens
	var lines []fyne.CanvasObject
	kind := notePlain
	if s.updating {
		s.writeTitle.SetText(s.t("Ready to update"))
		s.action.SetText(s.t("Update this card"))
		s.action.Importance = widget.HighImportance
		lines = append(lines, wrapped(s.t("BOOT, system, and vendor will be updated together. The dedicated cache will be cleared. Userdata and games stay in place. A recovery backup will be saved before writing.")))
		if k := s.guestKept(); k != "" {
			lines = append(lines, wrapped(k))
		}
		if s.card != nil && s.card.DataCard {
			lines = append(lines, wrapped(s.t("This is the data card of an eMMC install. Updating it makes it bootable again, and the console will start from it instead of the eMMC.")+" "+s.t(dataCardFirstStart)))
		}
	} else {
		s.writeTitle.SetText(s.t("Ready to write"))
		s.action.SetText(s.t("Erase and write"))
		s.action.Importance = widget.DangerImportance
		kind = noteError
		lines = append(lines, heading(s.t("Everything currently on this card will be erased.")))
	}
	tick := s.t("I understand everything on this card is erased")
	if s.drive != nil {
		switch {
		case s.drive.Fixed:
			kind = noteError
			lines = append(lines, heading(s.t("Write to a disk that is not a removable card?")), wrapped(s.t("%s is not a removable card. If it is the wrong disk, what is on it is destroyed and cannot be recovered. Check the name and the size once more before you go on.", s.driveLabel(*s.drive))))
			tick = s.t("This is the right disk. Write to it.")
		case s.drive.Large():
			kind = noteError
			size := cardSize(s.drive.Size)
			lines = append(lines, heading(s.t("Is this really your SD card?")), wrapped(s.t("%s (%s) is larger than most SD cards, or it says it is a hard drive. If it is not your SD card, everything on it is lost for good. Check the size and the name once more.", shown(s.drive.Name), size)))
			tick = s.t("This %s drive (%s) is my SD card. Write to it.", size, shown(s.drive.Name))
		}
		if len(s.drive.Volumes) > 0 {
			lines = append(lines, wrapped(s.t("Drives of this card that are open on this computer (%s) are closed first.", strings.Join(s.drive.Volumes, ", "))))
		}
	}
	if s.convert {
		lines = append(lines, wrapped(s.t(ownDTBWarning)))
	} else if s.custom != "" {
		lines = append(lines, wrapped(s.t(firmware.CustomWarning)))
	}
	s.writeNotes.Objects = []fyne.CanvasObject{noteCard(kind, lines...)}
	s.writeNotes.Refresh()
	if tick != s.eraseText {
		// another drive or another task: the tick is asked again
		s.eraseText = tick
		s.eraseOK = false
	}
	if row, ok := s.eraseRow.(*fyne.Container); ok {
		if label, ok := row.Objects[0].(*tapLabel); ok {
			label.SetText(tick)
		}
	}
	s.eraseCheck.OnChanged, s.eraseCheck.Checked = nil, s.eraseOK
	s.eraseCheck.Refresh()
	s.eraseCheck.OnChanged = func(v bool) {
		s.eraseOK = v
		s.ready()
	}
	if s.needsTick() {
		s.eraseRow.Show()
	} else {
		s.eraseRow.Hide()
	}
	s.action.Refresh()
}
