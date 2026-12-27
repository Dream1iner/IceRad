package main

import (
	"fmt"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// media tells macOS what is playing. The system then shows the track in
// Control Center and to apps that read Now Playing, and sends us the
// media keys (F7, F8, F9), headphone buttons and so on.
type media struct {
	center  objc.ID
	keys    map[string]objc.ID
	artwork map[int]objc.ID // by station, made when first played
	shown   nowPlaying
}

const (
	mediaPlaying = 1 // MPNowPlayingPlaybackStatePlaying
	mediaPaused  = 2 // MPNowPlayingPlaybackStatePaused
)

func newMedia(target objc.ID) (*media, error) {
	lib, err := purego.Dlopen("/System/Library/Frameworks/MediaPlayer.framework/MediaPlayer", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
	if err != nil {
		return nil, err
	}
	m := &media{
		center:  send(class("MPNowPlayingInfoCenter"), "defaultCenter"),
		keys:    map[string]objc.ID{},
		artwork: map[int]objc.ID{},
	}
	for _, name := range []string{
		"MPMediaItemPropertyTitle",
		"MPMediaItemPropertyArtist",
		"MPMediaItemPropertyAlbumTitle",
		"MPMediaItemPropertyArtwork",
		"MPNowPlayingInfoPropertyIsLiveStream",
		"MPNowPlayingInfoPropertyPlaybackRate",
		"MPNowPlayingInfoPropertyMediaType",
	} {
		addr, err := purego.Dlsym(lib, name)
		if err != nil || addr == 0 {
			return nil, fmt.Errorf("%s: %v", name, err)
		}
		m.keys[name] = **(**objc.ID)(unsafe.Pointer(&addr)) // the symbol is an NSString *
	}

	commands := send(class("MPRemoteCommandCenter"), "sharedCommandCenter")
	for command, action := range map[string]string{
		"togglePlayPauseCommand": "mediaToggle:",
		"playCommand":            "mediaPlay:",
		"pauseCommand":           "mediaPause:",
		"stopCommand":            "mediaPause:",
		"previousTrackCommand":   "mediaPrevious:",
		"nextTrackCommand":       "mediaNext:",
	} {
		send(send(commands, command), "addTarget:action:", target, sel(action))
	}
	return m, nil
}

func (m *media) update(np nowPlaying) {
	if np == m.shown {
		return
	}
	m.shown = np

	number := func(v int) objc.ID { return send(class("NSNumber"), "numberWithInteger:", v) }
	rate, state := 0, mediaPaused
	if np.playing {
		rate, state = 1, mediaPlaying
	}
	info := send(class("NSMutableDictionary"), "dictionary")
	set := func(key string, value objc.ID) { send(info, "setObject:forKey:", value, m.keys[key]) }
	set("MPMediaItemPropertyTitle", nsString(np.title))
	set("MPMediaItemPropertyArtist", nsString(np.artist))
	set("MPMediaItemPropertyAlbumTitle", nsString(stations[np.station].name))
	set("MPMediaItemPropertyArtwork", m.artworkFor(np.station))
	set("MPNowPlayingInfoPropertyIsLiveStream", send(class("NSNumber"), "numberWithBool:", true))
	set("MPNowPlayingInfoPropertyPlaybackRate", number(rate))
	set("MPNowPlayingInfoPropertyMediaType", number(1)) // audio
	send(m.center, "setNowPlayingInfo:", info)
	send(m.center, "setPlaybackState:", state)
}

// artworkFor returns a tile in the station color with our snowflake on it: the
// stream carries no cover images. Tiles are kept for good, because the system
// may ask for the image at any later moment and from any thread.
func (m *media) artworkFor(i int) objc.ID {
	if art, ok := m.artwork[i]; ok {
		return art
	}
	const side, iconSide = 160.0, 88.0
	st := stations[i]
	img := send(send(class("NSImage"), "alloc"), "initWithSize:", size{W: side, H: side})
	send(img, "lockFocus")
	send(rgb(st.color), "drawSwatchInRect:", makeRect(0, 0, side, side))
	if icon := symbol("snowflake", "", iconSide); icon != 0 {
		tint := send(class("NSImageSymbolConfiguration"), "configurationWithPaletteColors:",
			send(class("NSArray"), "arrayWithObject:", rgb(st.ink())))
		icon = send(icon, "imageWithSymbolConfiguration:", send(send(icon, "symbolConfiguration"), "configurationByApplyingConfiguration:", tint))
		s := objc.Send[size](icon, sel("size"))
		send(icon, "drawInRect:", makeRect((side-s.W)/2, (side-s.H)/2, s.W, s.H))
	}
	send(img, "unlockFocus")

	// The block also receives the wanted size, which we do not need: the system
	// scales the image itself.
	provide := objc.NewBlock(func(objc.Block) objc.ID { return img })
	art := send(send(class("MPMediaItemArtwork"), "alloc"), "initWithBoundsSize:requestHandler:", size{W: side, H: side}, provide)
	m.artwork[i] = art
	return art
}
