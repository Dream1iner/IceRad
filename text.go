package main

// headline returns the two lines above the volume control.
func headline(st status) (title, subtitle string) {
	name := stations[st.station].name
	switch st.state {
	case connecting:
		if st.track.title != "" { // resuming after a pause
			return st.track.title, "Connecting…"
		}
		return "Connecting…", name
	case reconnecting:
		return "No connection, retrying…", name
	}
	switch {
	case st.track.title != "" && st.track.artist != "":
		return st.track.title, st.track.artist
	case st.track.title != "":
		return st.track.title, name
	case st.state == stopped:
		return name, "Paused"
	}
	return name, "On air"
}

// nowPlaying is what macOS shows about us outside of our own panel.
type nowPlaying struct {
	title, artist string
	station       int
	playing       bool
}

func nowPlayingOf(st status) nowPlaying {
	name := stations[st.station].name
	np := nowPlaying{st.track.title, st.track.artist, st.station, st.state != stopped}
	if np.title == "" {
		np.title = name
	}
	if np.artist == "" {
		np.artist = "Nightride FM"
	}
	return np
}
