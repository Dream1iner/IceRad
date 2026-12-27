package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func icyBlock(s string) []byte {
	n := (len(s) + 15) / 16
	b := make([]byte, 1+n*16)
	b[0] = byte(n)
	copy(b[1:], s)
	return b
}

func TestICYReader(t *testing.T) {
	var in bytes.Buffer
	in.WriteString("abcd")
	in.Write(icyBlock("StreamTitle='Don't Stop - It's Me';StreamUrl='';"))
	in.WriteString("efgh")
	in.WriteByte(0)
	in.WriteString("ij")
	var got []track
	out, err := io.ReadAll(newICYReader(&in, 4, func(t track) { got = append(got, t) }))
	if err != nil || string(out) != "abcdefghij" {
		t.Fatalf("audio corrupted: %q %v", out, err)
	}
	if len(got) != 1 || got[0] != (track{"Don't Stop", "It's Me"}) {
		t.Fatalf("track: %+v", got)
	}
}

func TestStreamTitle(t *testing.T) {
	for in, want := range map[string]string{
		"StreamTitle='A - B';\x00\x00": "A - B",
		"StreamTitle='';":              "",
		"StreamTitle='Caf\xe9';":       "Café",
		"StreamTitle='cut off'":        "cut off",
	} {
		if got, ok := streamTitle([]byte(in)); !ok || got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

func TestMetaFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "data: keepalive\n\ndata: [{\"station\":\"ebsm\",\"artist\":\"X\",\"title\":\"Y\"},{\"station\":\"darksynth\",\"artist\":\"A\",\"title\":\"B\"}]\n\n")
	}))
	defer srv.Close()
	var got []track
	readMetaFeed(t.Context(), srv.Client(), srv.URL, "darksynth", func(t track) { got = append(got, t) })
	if len(got) != 1 || got[0] != (track{"A", "B"}) {
		t.Fatalf("%+v", got)
	}
}

func TestResampler(t *testing.T) {
	const inFrames = 4800
	in := make([]byte, inFrames*frameSize)
	for i := range inFrames {
		binary.LittleEndian.PutUint16(in[i*4:], uint16(int16(i)))
		v := -i
		binary.LittleEndian.PutUint16(in[i*4+2:], uint16(int16(v)))
	}
	out, err := io.ReadAll(newResampler(bytes.NewReader(in), 48000, 44100))
	if err != nil {
		t.Fatal(err)
	}
	frames := len(out) / frameSize
	if frames < 4405 || frames > 4412 {
		t.Fatalf("got %d frames, want about 4410", frames)
	}
	l := int16(binary.LittleEndian.Uint16(out[4000*4:]))
	r := int16(binary.LittleEndian.Uint16(out[4000*4+2:]))
	if l < 4352 || l > 4355 || r > -4352 || r < -4355 {
		t.Fatalf("distorted: %d %d", l, r)
	}
}

func TestConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "config.json")
	if c := loadConfig(path); c != (config{0, 60}) {
		t.Fatalf("defaults: %+v", c)
	}
	config{99, 500}.save(path)
	if c := loadConfig(path); c != (config{0, 100}) {
		t.Fatalf("after bad values: %+v", c)
	}
}

func TestNowPlaying(t *testing.T) {
	st := status{station: 1, state: playing, track: track{"A", "B"}}
	if np := nowPlayingOf(st); np != (nowPlaying{"B", "A", 1, true}) {
		t.Errorf("%+v", np)
	}
	if np := nowPlayingOf(status{station: 1}); np != (nowPlaying{"ChillSynth", "Nightride FM", 1, false}) {
		t.Errorf("paused: %+v", np)
	}
}

func TestStationTextIsReadable(t *testing.T) {
	for _, s := range stations {
		if c := contrast(s.color, s.ink()); c < 4.5 {
			t.Errorf("%s: contrast %.1f", s.name, c)
		}
	}
}

func TestStep(t *testing.T) {
	p, _ := testPlayer(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	last := len(stations) - 1
	for _, want := range []struct{ by, station int }{{-1, last}, {1, 0}, {1, 1}} {
		p.step(want.by)
		if got := p.status().station; got != want.station {
			t.Errorf("step %d: station %d, want %d", want.by, got, want.station)
		}
	}
}

// fakeOutput reads audio like a real device, only faster.
type fakeOutput struct {
	mu        sync.Mutex
	bytes     int
	suspended bool
	open_     int
}

type fakeVoice struct {
	o    *fakeOutput
	once sync.Once
	stop chan struct{}
}

func (o *fakeOutput) open(r io.Reader, rate int) (voice, error) {
	v := &fakeVoice{o: o, stop: make(chan struct{})}
	o.mu.Lock()
	o.open_++
	o.mu.Unlock()
	go func() {
		b := make([]byte, 4096)
		for {
			select {
			case <-v.stop:
				return
			default:
			}
			n, err := r.Read(b)
			o.mu.Lock()
			o.bytes += n
			o.mu.Unlock()
			if err != nil {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	return v, nil
}
func (o *fakeOutput) resume()          { o.mu.Lock(); o.suspended = false; o.mu.Unlock() }
func (o *fakeOutput) suspend()         { o.mu.Lock(); o.suspended = true; o.mu.Unlock() }
func (o *fakeOutput) voices() int      { o.mu.Lock(); defer o.mu.Unlock(); return o.open_ }
func (v *fakeVoice) SetVolume(float64) {}
func (v *fakeVoice) Close() error {
	v.once.Do(func() { close(v.stop); v.o.mu.Lock(); v.o.open_--; v.o.mu.Unlock() })
	return nil
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(2 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out waiting for: " + what)
}

// silentMP3 returns silent MPEG-1 Layer III frames, 128 kbit/s, 44.1 kHz.
func silentMP3(frames int) []byte {
	frame := make([]byte, 417)
	copy(frame, []byte{0xff, 0xfb, 0x90, 0x00})
	return bytes.Repeat(frame, frames)
}

func testPlayer(t *testing.T, h http.HandlerFunc) (*player, *fakeOutput) {
	srv := httptest.NewServer(h)
	out := &fakeOutput{}
	p := newPlayer(out, func() {})
	p.urlFor = func(s station) string { return srv.URL + "/" + s.id }
	p.backoff = func(int) time.Duration { return 20 * time.Millisecond }
	p.stall = 200 * time.Millisecond
	t.Cleanup(func() { p.stop(); srv.CloseClientConnections(); srv.Close() })
	return p, out
}

func serve(w http.ResponseWriter, title string) {
	w.Header().Set("icy-metaint", "4096")
	data := silentMP3(100)
	for i := 0; len(data) >= 4096; i++ {
		w.Write(data[:4096])
		data = data[4096:]
		if i == 0 {
			w.Write(icyBlock("StreamTitle='" + title + "';"))
		} else {
			w.Write([]byte{0})
		}
	}
	w.(http.Flusher).Flush()
}

func TestReconnectAfterDrop(t *testing.T) {
	var mu sync.Mutex
	n := 0
	p, _ := testPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		first := n == 1
		mu.Unlock()
		if first {
			serve(w, "A - first") // then drop
			return
		}
		serve(w, "A - second")
		<-r.Context().Done()
	})
	p.stall = 5 * time.Second
	p.play(0)
	waitFor(t, "first track", func() bool { return p.status().track.title == "first" })
	waitFor(t, "reconnect", func() bool { return p.status().track.title == "second" })
}

func TestStalledStreamReconnects(t *testing.T) {
	var mu sync.Mutex
	n := 0
	p, _ := testPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		mu.Unlock()
		serve(w, "A - B")
		<-r.Context().Done() // connection is alive but sends no data
	})
	p.play(0)
	waitFor(t, "second connection", func() bool { mu.Lock(); defer mu.Unlock(); return n >= 2 })
}

func TestSwitchAndStop(t *testing.T) {
	var mu sync.Mutex
	open := 0
	p, out := testPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		open++
		mu.Unlock()
		defer func() { mu.Lock(); open--; mu.Unlock() }()
		serve(w, "A - "+r.URL.Path[1:])
		<-r.Context().Done()
	})
	p.stall = time.Minute
	for i := range 50 { // rapid switching
		p.play(i % len(stations))
	}
	p.play(4)
	waitFor(t, "last station", func() bool { return p.status().track.title == "darksynth" })
	waitFor(t, "extra connections closed", func() bool { mu.Lock(); defer mu.Unlock(); return open == 1 && out.voices() == 1 })
	p.stop()
	waitFor(t, "everything closed", func() bool { mu.Lock(); defer mu.Unlock(); return open == 0 && out.voices() == 0 })
	if st := p.status(); st.state != stopped || st.station != 4 || !out.suspended {
		t.Fatalf("after stop: %+v", st)
	}
}

func TestTrackAcrossPause(t *testing.T) {
	var mu sync.Mutex
	title := "A - old"
	hold := make(chan struct{})
	p, _ := testPlayer(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		now := title
		mu.Unlock()
		if now != "A - old" {
			<-hold
		}
		if now == "" {
			w.Header().Set("icy-metaint", "4096")
			w.Write(append(silentMP3(10)[:4096], 0)) // no title in this stream
			w.Write(silentMP3(10))
			w.(http.Flusher).Flush()
		} else {
			serve(w, now)
		}
		<-r.Context().Done()
	})
	p.stall = time.Minute
	set := func(s string) { mu.Lock(); title = s; mu.Unlock() }
	is := func(want string) func() bool { return func() bool { return p.status().track.title == want } }

	p.play(0)
	waitFor(t, "old track", is("old"))
	p.stop()
	if top, sub := headline(p.status()); top != "old" || sub != "A" {
		t.Fatalf("paused: %q %q", top, sub)
	}

	set("A - new")
	p.toggle()
	if !is("old")() {
		t.Fatal("track should stay until the stream names a new one")
	}
	close(hold)
	waitFor(t, "new track", is("new"))

	p.stop()
	set("")
	p.toggle()
	waitFor(t, "outdated track removed", is(""))

	p.play(1)
	if !is("")() {
		t.Fatal("another station must not inherit the track")
	}
}

func TestServerError(t *testing.T) {
	p, _ := testPlayer(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "unavailable", 503) })
	p.play(0)
	waitFor(t, "reconnecting state", func() bool { return p.status().state == reconnecting })
}

func TestSyncMP3(t *testing.T) {
	// Part of a frame with a false header, followed by real frames.
	junk := append([]byte{1, 2, 0xff, 0xfd, 0x90, 0, 0xff, 0xfb, 0x90, 0}, make([]byte, 50)...)
	r := bufio.NewReader(bytes.NewReader(append(junk, silentMP3(3)...)))
	if err := syncMP3(r); err != nil {
		t.Fatal(err)
	}
	if rest, _ := io.ReadAll(r); len(rest) != 3*417 {
		t.Fatalf("%d bytes left", len(rest))
	}
	if err := syncMP3(bufio.NewReader(bytes.NewReader(make([]byte, 100<<10)))); err != errNoMP3 {
		t.Fatalf("not MP3: %v", err)
	}
}
