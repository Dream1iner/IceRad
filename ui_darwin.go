package main

import (
	"log"

	"github.com/ebitengine/purego/objc"
)

const (
	panelW      = 320
	headerH     = 148
	tileH       = 52
	tileGap     = 6
	gridPad     = 10
	quitH       = 28
	panelH      = headerH + gridPad + 3*tileH + 2*tileGap + gridPad + quitH + gridPad
	colorBG     = 0x10161d
	colorMuted  = 0xb9c4ce
	colorDanger = 0xb3261e
)

// ui is the menu bar icon and its panel. All methods except refresh run on
// the main thread.
type ui struct {
	player     *player
	configPath string
	volume     int
	lastVolume int // volume before muting

	refreshSEL  objc.SEL
	target      objc.ID // Objective-C object that receives clicks
	item        objc.ID // menu bar icon
	panel       objc.ID // created when first opened
	shown       bool    // the panel is on screen
	monitor     objc.ID // watches for clicks in other apps while the panel is open
	outside     objc.Block
	media       *media // created when first played
	mediaFailed bool

	header, title, artist    objc.ID
	playButton, mute, slider objc.ID
	iconPlay, iconPause      objc.ID
	iconSound, iconMuted     objc.ID
	tiles                    []objc.ID
	quit, quitConfirm        []objc.ID // bottom row: normal and "are you sure"
	shownStation             int
}

func (u *ui) run() error {
	if err := loadAppKit(); err != nil {
		return err
	}
	pool := send(send(class("NSAutoreleasePool"), "alloc"), "init")
	app := send(class("NSApplication"), "sharedApplication")
	send(app, "setActivationPolicy:", 1) // accessory: no Dock icon

	target, err := u.newTarget()
	if err != nil {
		return err
	}
	u.target = target
	send(app, "setDelegate:", target)

	send(pool, "drain")

	send(app, "run")
	return nil
}

// addStatusItem puts the icon in the menu bar.
func (u *ui) addStatusItem() {
	bar := send(class("NSStatusBar"), "systemStatusBar")
	u.item = send(send(bar, "statusItemWithLength:", -1.0), "retain")
	button := send(u.item, "button")
	if icon := symbol("snowflake", "IceRadio", 14); icon != 0 {
		send(button, "setImage:", icon)
		send(button, "setImagePosition:", 1) // image only
	} else {
		log.Print("system icon not found, showing text")
		send(button, "setTitle:", nsString("IceRadio"))
	}
	send(button, "setTarget:", u.target)
	send(button, "setAction:", sel("togglePanel:"))
	send(u.target, "performSelector:withObject:afterDelay:", sel("reportItem:"), objc.ID(0), 1.0)
}

// reportItem logs where the icon ended up: the camera notch or the menu bar
// settings can hide it.
func (u *ui) reportItem() {
	window := send(send(u.item, "button"), "window")
	f := objc.Send[rect](window, sel("frame"))
	s := objc.Send[rect](send(window, "screen"), sel("frame"))
	log.Printf("IceRadio is running. Icon: visible=%v, x=%.0f y=%.0f, size %.0f×%.0f; screen %.0f×%.0f",
		objc.Send[bool](u.item, sel("isVisible")), f.Origin.X, f.Origin.Y, f.Size.W, f.Size.H, s.Size.W, s.Size.H)
}

func (u *ui) newTarget() (objc.ID, error) {
	action := func(name string, f func(sender objc.ID)) objc.MethodDef {
		return objc.MethodDef{Cmd: sel(name), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) { f(sender) }}
	}
	mediaCommand := func(name string, f func()) objc.MethodDef {
		return objc.MethodDef{Cmd: sel(name), Fn: func(objc.ID, objc.SEL, objc.ID) int {
			f()
			return 0 // MPRemoteCommandHandlerStatusSuccess
		}}
	}
	c, err := objc.RegisterClass("IceRadioTarget", objc.GetClass("NSObject"), nil, nil, []objc.MethodDef{
		action("togglePanel:", func(objc.ID) { u.togglePanel() }),
		action("togglePlay:", func(objc.ID) { u.player.toggle() }),
		action("toggleMute:", func(objc.ID) { u.toggleMute() }),
		action("volumeChanged:", func(s objc.ID) {
			u.setVolume(int(objc.Send[float64](s, sel("doubleValue")) + 0.5))
		}),
		action("pickStation:", func(s objc.ID) { u.player.play(int(send(s, "tag"))) }),
		action("askQuit:", func(objc.ID) { u.showQuitConfirm(true) }),
		action("cancelQuit:", func(objc.ID) { u.showQuitConfirm(false) }),
		action("quit:", func(s objc.ID) { send(class("NSApplication"), "sharedApplication").Send(sel("terminate:"), s) }),
		action("refresh:", func(objc.ID) { u.draw() }),
		action("reportItem:", func(objc.ID) { u.reportItem() }),
		action("applicationDidFinishLaunching:", func(objc.ID) { u.addStatusItem() }),
		// Launching the app again opens the panel even if the icon is hidden.
		{Cmd: sel("applicationShouldHandleReopen:hasVisibleWindows:"), Fn: func(objc.ID, objc.SEL, objc.ID, bool) bool {
			if !u.shown {
				u.togglePanel()
			}
			return false
		}},
		action("windowDidResignKey:", func(objc.ID) { u.lostFocus() }),
		mediaCommand("mediaToggle:", u.player.toggle),
		mediaCommand("mediaPlay:", u.player.resume),
		mediaCommand("mediaPause:", u.player.stop),
		mediaCommand("mediaPrevious:", func() { u.player.step(-1) }),
		mediaCommand("mediaNext:", func() { u.player.step(1) }),
		action("applicationWillTerminate:", func(objc.ID) { u.saveConfig() }),
	})
	if err != nil {
		return 0, err
	}
	u.refreshSEL = sel("refresh:")
	return send(send(objc.ID(c), "alloc"), "init"), nil
}

var performSEL = objc.RegisterName("performSelectorOnMainThread:withObject:waitUntilDone:")

// refresh asks the main thread to redraw the UI. Safe to call from anywhere.
func (u *ui) refresh() {
	u.target.Send(performSEL, u.refreshSEL, objc.ID(0), false)
}

func (u *ui) saveConfig() {
	config{Station: u.player.status().station, Volume: u.volume}.save(u.configPath)
}

func (u *ui) setVolume(v int) {
	u.volume = v
	u.player.setVolume(v)
	u.drawMute()
}

func (u *ui) toggleMute() {
	v := 0
	if u.volume > 0 {
		u.lastVolume = u.volume
	} else if v = u.lastVolume; v == 0 {
		v = 60
	}
	send(u.slider, "setDoubleValue:", float64(v))
	u.setVolume(v)
}

func (u *ui) togglePanel() {
	if u.shown {
		u.closePanel()
		return
	}
	if u.panel == 0 {
		u.buildPanel()
	}
	u.showQuitConfirm(false)
	u.shown = true
	u.draw()
	send(u.panel, "setFrameOrigin:", u.panelOrigin())
	send(u.panel, "makeKeyAndOrderFront:", objc.ID(0))
	send(u.panel, "invalidateShadow")

	const mouseDown = 1<<1 | 1<<3 | 1<<25 // left, right, other
	u.monitor = send(send(class("NSEvent"), "addGlobalMonitorForEventsMatchingMask:handler:", mouseDown, u.outside), "retain")
}

func (u *ui) closePanel() {
	if !u.shown {
		return
	}
	u.shown = false
	send(class("NSEvent"), "removeMonitor:", u.monitor)
	send(u.monitor, "release")
	u.monitor = 0
	send(u.panel, "orderOut:", objc.ID(0))
	u.saveConfig()
}

// Both handlers below ignore clicks on our own icon: the icon's action is about
// to close the panel, and closing it earlier would make that action reopen it.

func (u *ui) clickedElsewhere() {
	if !u.iconFrame().contains(mouseLocation()) {
		u.closePanel()
	}
}

func (u *ui) lostFocus() {
	pressed := objc.Send[int](class("NSEvent"), sel("pressedMouseButtons")) != 0
	if !pressed || !u.iconFrame().contains(mouseLocation()) {
		u.closePanel()
	}
}

func (u *ui) iconFrame() rect {
	return objc.Send[rect](send(send(u.item, "button"), "window"), sel("frame"))
}

func mouseLocation() point { return objc.Send[point](class("NSEvent"), sel("mouseLocation")) }

// panelOrigin puts the panel under the icon. The position is computed from the
// screen, not from the menu bar: in full screen mode the bar slides away, and
// the panel must stay where it is.
func (u *ui) panelOrigin() point {
	const gap, margin = 6, 8
	icon, mouse := u.iconFrame(), mouseLocation()
	screen := objc.Send[rect](send(send(send(u.item, "button"), "window"), "screen"), sel("frame"))
	x := icon.Origin.X + icon.Size.W/2

	// With several displays the icon is on each of them: use the clicked one.
	screens := send(class("NSScreen"), "screens")
	for i := range int(send(screens, "count")) {
		s := objc.Send[rect](send(screens, "objectAtIndex:", i), sel("frame"))
		if s.contains(mouse) && mouse.Y > s.Origin.Y+s.Size.H-icon.Size.H-2 {
			screen = s
			if x < s.Origin.X || x > s.Origin.X+s.Size.W {
				x = mouse.X
			}
		}
	}
	left := screen.Origin.X + margin
	right := screen.Origin.X + screen.Size.W - panelW - margin
	return point{
		X: max(left, min(right, x-panelW/2)),
		Y: screen.Origin.Y + screen.Size.H - icon.Size.H - gap - panelH,
	}
}

// showQuitConfirm switches the bottom row between "Quit" and the question.
func (u *ui) showQuitConfirm(ask bool) {
	for _, v := range u.quit {
		send(v, "setHidden:", ask)
	}
	for _, v := range u.quitConfirm {
		send(v, "setHidden:", !ask)
	}
}

func (u *ui) buildPanel() {
	flipped, err := objc.RegisterClass("IceRadioView", objc.GetClass("NSView"), nil, nil, []objc.MethodDef{
		// Top-down coordinates, as in the mockup.
		{Cmd: sel("isFlipped"), Fn: func(objc.ID, objc.SEL) bool { return true }},
	})
	if err != nil {
		panic(err)
	}
	newView := func(frame rect) objc.ID {
		return send(send(objc.ID(flipped), "alloc"), "initWithFrame:", frame)
	}

	root := newView(makeRect(0, 0, panelW, panelH))
	setBackground(root, rgb(colorBG))
	send(send(root, "layer"), "setCornerRadius:", 12.0)
	send(send(root, "layer"), "setMasksToBounds:", true)
	u.header = newView(makeRect(0, 0, panelW, headerH))
	send(u.header, "setWantsLayer:", true)
	send(root, "addSubview:", u.header)

	u.iconPlay = send(symbol("play.fill", "Play", 18), "retain")
	u.iconPause = send(symbol("pause.fill", "Pause", 18), "retain")
	u.iconSound = send(symbol("speaker.wave.2.fill", "Mute", 15), "retain")
	u.iconMuted = send(symbol("speaker.slash.fill", "Unmute", 15), "retain")

	u.playButton = newButton(u.header, makeRect(16, 16, 44, 44), u.target, "togglePlay:")
	send(u.playButton, "setWantsLayer:", true)
	send(send(u.playButton, "layer"), "setCornerRadius:", 22.0)
	send(u.playButton, "setImagePosition:", 1) // image only

	u.title = newLabel(u.header, makeRect(72, 16, 234, 40), font(16, weightSemibold), white(1), 2)
	u.artist = newLabel(u.header, makeRect(72, 58, 234, 18), font(13, weightRegular), white(1), 1)

	u.mute = newButton(u.header, makeRect(14, 102, 32, 32), u.target, "toggleMute:")
	send(u.mute, "setImagePosition:", 1)
	u.slider = send(class("NSSlider"), "sliderWithValue:minValue:maxValue:target:action:",
		float64(u.volume), 0.0, 100.0, u.target, sel("volumeChanged:"))
	send(u.slider, "setFrame:", makeRect(54, 106, 250, 24))
	send(u.slider, "setAccessibilityLabel:", nsString("Volume"))
	send(u.header, "addSubview:", u.slider)

	const tileW = (panelW - 2*gridPad - 2*tileGap) / 3.0
	for i, st := range stations {
		x := gridPad + float64(i%3)*(tileW+tileGap)
		y := headerH + gridPad + float64(i/3)*(tileH+tileGap)
		b := newButton(root, makeRect(x, y, tileW, tileH), u.target, "pickStation:")
		setBackground(b, rgb(st.color))
		send(send(b, "layer"), "setCornerRadius:", 8.0)
		setButtonTitle(b, st.name, font(13, weightMedium), rgb(st.ink()))
		send(b, "setTag:", i)
		u.tiles = append(u.tiles, b)
	}

	const quitY = panelH - gridPad - quitH
	quitFont := font(13, weightMedium)
	button := func(x, w float64, text string, color objc.ID, action string) objc.ID {
		b := newButton(root, makeRect(x, quitY, w, quitH), u.target, action)
		setButtonTitle(b, text, quitFont, color)
		return b
	}
	u.quit = []objc.ID{button(panelW-gridPad-64, 64, "Quit", rgb(colorMuted), "askQuit:")}

	question := newLabel(root, makeRect(gridPad+4, quitY+6, 150, 18), quitFont, white(1), 1)
	send(question, "setStringValue:", nsString("Quit IceRadio?"))
	yes := button(panelW-gridPad-64, 64, "Quit", white(1), "quit:")
	setBackground(yes, rgb(colorDanger))
	send(send(yes, "layer"), "setCornerRadius:", 6.0)
	u.quitConfirm = []objc.ID{question, button(panelW-gridPad-64-6-70, 70, "Cancel", rgb(colorMuted), "cancelQuit:"), yes}

	// NSPopover would follow the menu bar off the screen in full screen mode,
	// so this is a plain panel. It does not activate the app, which keeps the
	// full screen app in front.
	panelClass, err := objc.RegisterClass("IceRadioPanel", objc.GetClass("NSPanel"), nil, nil, []objc.MethodDef{
		{Cmd: sel("canBecomeKeyWindow"), Fn: func(objc.ID, objc.SEL) bool { return true }},
		{Cmd: sel("cancelOperation:"), Fn: func(objc.ID, objc.SEL, objc.ID) { u.closePanel() }}, // Esc
	})
	if err != nil {
		panic(err)
	}
	const (
		nonactivatingPanel  = 1 << 7
		backingBuffered     = 2
		levelPopUpMenu      = 101
		moveToActiveSpace   = 1 << 1
		fullScreenAuxiliary = 1 << 8
	)
	u.panel = send(send(objc.ID(panelClass), "alloc"), "initWithContentRect:styleMask:backing:defer:",
		makeRect(0, 0, panelW, panelH), nonactivatingPanel, backingBuffered, true)
	send(u.panel, "setReleasedWhenClosed:", false)
	send(u.panel, "setHidesOnDeactivate:", false)
	send(u.panel, "setAllowsToolTipsWhenApplicationIsInactive:", true)
	send(u.panel, "setLevel:", levelPopUpMenu)
	send(u.panel, "setCollectionBehavior:", moveToActiveSpace|fullScreenAuxiliary)
	send(u.panel, "setOpaque:", false)
	send(u.panel, "setBackgroundColor:", send(class("NSColor"), "clearColor"))
	send(u.panel, "setHasShadow:", true)
	send(u.panel, "setAppearance:", send(class("NSAppearance"), "appearanceNamed:", nsString("NSAppearanceNameDarkAqua")))
	send(u.panel, "setContentView:", root)
	send(u.panel, "setDelegate:", u.target)
	u.outside = objc.NewBlock(func(objc.Block, objc.ID) { u.clickedElsewhere() })
	u.shownStation = -1
}

// draw brings the screen in line with the player. While the panel is closed,
// only the system's Now Playing info is updated.
func (u *ui) draw() {
	st := u.player.status()
	u.updateMedia(st)
	if !u.shown {
		return
	}

	if st.station != u.shownStation {
		u.shownStation = st.station
		u.paintHeader(stations[st.station])
		for i, b := range u.tiles {
			if i == st.station {
				setBorder(b, 3, rgb(stations[i].ink()))
			} else {
				setBorder(b, 0, rgb(stations[i].ink()))
			}
		}
	}
	icon, hint := u.iconPause, "Pause"
	if st.state == stopped {
		icon, hint = u.iconPlay, "Play"
	}
	send(u.playButton, "setImage:", icon)
	send(u.playButton, "setToolTip:", nsString(hint))

	title, artist := headline(st)
	send(u.title, "setStringValue:", nsString(title))
	send(u.artist, "setStringValue:", nsString(artist))
	u.layoutText()
	u.drawMute()
}

// paintHeader applies the station color, with text and controls that stay
// readable on it.
func (u *ui) paintHeader(st station) {
	color, ink := rgb(st.color), rgb(st.ink())
	setBackground(u.header, color)
	setBackground(u.playButton, ink)
	send(u.playButton, "setContentTintColor:", color)
	send(u.title, "setTextColor:", ink)
	send(u.artist, "setTextColor:", ink)
	send(u.mute, "setContentTintColor:", ink)
	send(u.slider, "setTrackFillColor:", ink)
	appearance := "NSAppearanceNameDarkAqua"
	if st.ink() == inkDark {
		appearance = "NSAppearanceNameAqua"
	}
	send(u.slider, "setAppearance:", send(class("NSAppearance"), "appearanceNamed:", nsString(appearance)))
}

// layoutText puts the second line right under the title, whether that takes one
// line or two, and centers both on the button.
func (u *ui) layoutText() {
	const x, w, artistH, center = 72.0, 234.0, 18.0, 38.0
	need := objc.Send[size](send(u.title, "cell"), sel("cellSizeForBounds:"), makeRect(0, 0, w, 1000))
	h := min(need.H, 42)
	top := max(center-(h+artistH)/2, 8)
	send(u.title, "setFrame:", makeRect(x, top, w, h))
	send(u.artist, "setFrame:", makeRect(x, top+h, w, artistH))
}

func (u *ui) drawMute() {
	if u.mute == 0 {
		return
	}
	icon, hint := u.iconSound, "Mute"
	if u.volume == 0 {
		icon, hint = u.iconMuted, "Unmute"
	}
	send(u.mute, "setImage:", icon)
	send(u.mute, "setToolTip:", nsString(hint))
}

func (u *ui) updateMedia(st status) {
	if u.media == nil {
		if st.state == stopped || u.mediaFailed {
			return // nothing has been played yet
		}
		m, err := newMedia(u.target)
		if err != nil {
			log.Print("Now Playing and media keys are unavailable: ", err)
			u.mediaFailed = true
			return
		}
		u.media = m
	}
	u.media.update(nowPlayingOf(st))
}
