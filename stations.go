package main

import "math"

// station is one radio station. List order is the order of tiles in the panel.
type station struct {
	name  string
	id    string // stream name: stream.nightride.fm/<id>.mp3
	color uint32 // 0xRRGGBB
}

// Colors come from the station gradients on nightride.fm, as they look on screen
// with the site's filters applied.
var stations = []station{
	{"NightRide", "nightride", 0xa600ff},
	{"ChillSynth", "chillsynth", 0xff747b},
	{"DataWave", "datawave", 0xffff90},
	{"SpaceSynth", "spacesynth", 0x006c6c},
	{"DarkSynth", "darksynth", 0xc70045},
	{"HorrorSynth", "horrorsynth", 0x008700},
	{"EBSM", "ebsm", 0xcccccc},
	{"Rektify", "rektify", 0x007999},
	{"Old stuff", "rektory", 0x5f4e37},
}

func (s station) url() string { return "https://stream.nightride.fm/" + s.id + ".mp3" }

const (
	inkLight = 0xffffff
	inkDark  = 0x10161d
)

// ink is the text and icon color that reads best on the station color.
func (s station) ink() uint32 {
	if contrast(s.color, inkLight) >= 4.5 {
		return inkLight
	}
	return inkDark
}

// contrast is the WCAG contrast ratio of two colors, from 1 to 21.
func contrast(a, b uint32) float64 {
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func luminance(c uint32) float64 {
	channel := func(shift int) float64 {
		v := float64(c>>shift&0xff) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(16) + 0.7152*channel(8) + 0.0722*channel(0)
}
