package main

import (
	"structs"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// A thin wrapper over AppKit with only what the UI needs. Calls go straight
// to the system libraries, so neither cgo nor Xcode is required.

type point struct {
	_    structs.HostLayout
	X, Y float64
}

type size struct {
	_    structs.HostLayout
	W, H float64
}

type rect struct {
	_      structs.HostLayout
	Origin point
	Size   size
}

func makeRect(x, y, w, h float64) rect {
	return rect{Origin: point{X: x, Y: y}, Size: size{W: w, H: h}}
}

func (r rect) contains(p point) bool {
	return p.X >= r.Origin.X && p.X <= r.Origin.X+r.Size.W && p.Y >= r.Origin.Y && p.Y <= r.Origin.Y+r.Size.H
}

func loadAppKit() error {
	_, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
	return err
}

var selectors = map[string]objc.SEL{}

// sel caches selectors. Main thread only.
func sel(name string) objc.SEL {
	s, ok := selectors[name]
	if !ok {
		s = objc.RegisterName(name)
		selectors[name] = s
	}
	return s
}

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func send(id objc.ID, name string, args ...any) objc.ID { return id.Send(sel(name), args...) }

func nsString(s string) objc.ID { return send(class("NSString"), "stringWithUTF8String:", s) }

func rgb(c uint32) objc.ID {
	return send(class("NSColor"), "colorWithSRGBRed:green:blue:alpha:",
		float64(c>>16&0xff)/255, float64(c>>8&0xff)/255, float64(c&0xff)/255, 1.0)
}

func white(alpha float64) objc.ID {
	return send(class("NSColor"), "colorWithSRGBRed:green:blue:alpha:", 1.0, 1.0, 1.0, alpha)
}

const (
	weightRegular  = 0.0
	weightMedium   = 0.23
	weightSemibold = 0.3
)

func font(size, weight float64) objc.ID {
	return send(class("NSFont"), "systemFontOfSize:weight:", size, weight)
}

// symbol returns a system SF Symbols icon.
func symbol(name, description string, pointSize float64) objc.ID {
	img := send(class("NSImage"), "imageWithSystemSymbolName:accessibilityDescription:", nsString(name), nsString(description))
	conf := send(class("NSImageSymbolConfiguration"), "configurationWithPointSize:weight:", pointSize, weightMedium)
	return send(img, "imageWithSymbolConfiguration:", conf)
}

func setBackground(view, color objc.ID) {
	send(view, "setWantsLayer:", true)
	send(send(view, "layer"), "setBackgroundColor:", send(color, "CGColor"))
}

func setBorder(view objc.ID, width float64, color objc.ID) {
	layer := send(view, "layer")
	send(layer, "setBorderWidth:", width)
	send(layer, "setBorderColor:", send(color, "CGColor"))
}

func newLabel(parent objc.ID, frame rect, f, color objc.ID, lines int) objc.ID {
	l := send(class("NSTextField"), "wrappingLabelWithString:", nsString(""))
	send(l, "setFrame:", frame)
	send(l, "setFont:", f)
	send(l, "setTextColor:", color)
	send(l, "setSelectable:", false)
	send(l, "setMaximumNumberOfLines:", lines)
	send(send(l, "cell"), "setTruncatesLastVisibleLine:", true)
	send(parent, "addSubview:", l)
	return l
}

func newButton(parent objc.ID, frame rect, target objc.ID, action string) objc.ID {
	b := send(send(class("NSButton"), "alloc"), "initWithFrame:", frame)
	send(b, "setBordered:", false)
	send(b, "setTitle:", nsString(""))
	send(b, "setWantsLayer:", true)
	send(b, "setTarget:", target)
	send(b, "setAction:", sel(action))
	send(parent, "addSubview:", b)
	return b
}

func setButtonTitle(button objc.ID, text string, f, color objc.ID) {
	send(button, "setFont:", f)
	send(button, "setTitle:", nsString(text))
	send(button, "setContentTintColor:", color)
}
