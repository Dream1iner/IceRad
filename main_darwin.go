// IceRadio plays Nightride FM from the macOS menu bar.
package main

import (
	"log"
	"runtime"
)

func init() {
	runtime.LockOSThread() // AppKit only works on the main thread
}

func main() {
	path, err := configPath()
	if err != nil {
		log.Fatal(err)
	}
	cfg := loadConfig(path)

	u := &ui{configPath: path, volume: cfg.Volume}
	u.player = newPlayer(&speaker{}, u.refresh)
	u.player.st.station = cfg.Station
	u.player.setVolume(cfg.Volume)
	if err := u.run(); err != nil {
		log.Fatal(err)
	}
}
