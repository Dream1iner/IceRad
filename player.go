package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/hajimehoshi/go-mp3"
)

type state int

const (
	stopped state = iota
	connecting
	playing
	reconnecting
)

// status is a snapshot of the player for the UI.
type status struct {
	station int
	state   state
	track   track
}

// output is the audio device. It is an interface so that the player can be
// tested without speakers.
type output interface {
	open(pcm io.Reader, sampleRate int) (voice, error)
	resume()
	suspend()
}

type voice interface {
	SetVolume(float64)
	Close() error
}

// player plays one station at a time and reconnects on its own.
type player struct {
	client   *http.Client
	out      output
	onChange func() // called from any goroutine
	urlFor   func(station) string
	stall    time.Duration // how long to wait for data before the stream counts as dropped
	backoff  func(attempt int) time.Duration

	mu     sync.Mutex
	st     status
	volume int // 0..100
	voice  voice
	cur    *session
}

// session is one start of a station. A session that has been replaced can no
// longer change anything in the player.
type session struct {
	cancel context.CancelFunc
}

func newPlayer(out output, onChange func()) *player {
	return &player{
		client:   newHTTPClient(),
		out:      out,
		onChange: onChange,
		urlFor:   station.url,
		stall:    15 * time.Second,
		backoff: func(attempt int) time.Duration {
			return min(time.Second<<min(attempt, 5), 30*time.Second)
		},
	}
}

func newHTTPClient() *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		DisableCompression:    true,
		DisableKeepAlives:     true,
		// HTTP/2 only adds buffers for a single endless response.
		TLSNextProto: map[string]func(string, *tls.Conn) http.RoundTripper{},
	}}
}

func (p *player) status() status {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.st
}

func (p *player) play(i int) {
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{cancel}
	p.mu.Lock()
	if p.cur != nil {
		p.cur.cancel()
	}
	p.cur = s
	next := status{station: i, state: connecting}
	if i == p.st.station {
		next.track = p.st.track // shown until the stream names the current one
	}
	p.st = next
	p.mu.Unlock()
	p.onChange()
	go p.run(ctx, s, stations[i])
}

// stop closes the connection: live radio cannot be paused, and without a
// connection the app uses neither network nor CPU.
func (p *player) stop() {
	p.mu.Lock()
	if p.cur != nil {
		p.cur.cancel()
		p.cur = nil
	}
	p.st.state = stopped // the track stays on screen
	p.out.suspend()
	p.mu.Unlock()
	p.onChange()
}

// resume starts the last station again if nothing is playing.
func (p *player) resume() {
	if st := p.status(); st.state == stopped {
		p.play(st.station)
	}
}

// step switches to a neighbouring station, going around at the ends.
func (p *player) step(by int) {
	n := len(stations)
	p.play(((p.status().station+by)%n + n) % n)
}

func (p *player) toggle() {
	if st := p.status(); st.state == stopped {
		p.play(st.station)
	} else {
		p.stop()
	}
}

func (p *player) setVolume(v int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.volume = v
	if p.voice != nil {
		p.voice.SetVolume(gain(v))
	}
}

// gain converts the slider position to loudness. Hearing is not linear, and
// a square gives a more even control.
func gain(v int) float64 {
	x := float64(v) / 100
	return x * x
}

// update changes the state only if the session is still current.
func (p *player) update(s *session, f func()) bool {
	p.mu.Lock()
	ok := p.cur == s
	if ok {
		f()
	}
	p.mu.Unlock()
	if ok {
		p.onChange()
	}
	return ok
}

func (p *player) run(ctx context.Context, s *session, st station) {
	defer s.cancel()
	for attempt := 0; ; attempt++ {
		started, err := p.stream(ctx, s, st)
		if ctx.Err() != nil {
			return
		}
		log.Printf("%s: %v", st.name, err)
		if started {
			attempt = 0
		}
		p.update(s, func() {
			p.st.state = reconnecting
			p.out.suspend()
		})
		if !sleep(ctx, p.backoff(attempt)) {
			return
		}
	}
}

// stream plays until the stream drops or is cancelled. started tells whether sound began.
func (p *player) stream(parent context.Context, s *session, st station) (started bool, err error) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.urlFor(st), nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Icy-MetaData", "1")
	req.Header.Set("User-Agent", "IceRadio")
	resp, err := p.client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("server replied %s", resp.Status)
	}

	onTrack := func(t track) { p.update(s, func() { p.st.track = t }) }
	interval, _ := strconv.Atoi(resp.Header.Get("icy-metaint"))
	if interval <= 0 {
		go followMeta(ctx, p.client, metaURL, st.id, onTrack)
	}

	// If data stops coming, cancelling ctx interrupts the stuck read.
	watchdog := time.AfterFunc(p.stall, cancel)
	defer watchdog.Stop()
	body := &liveReader{resp.Body, watchdog, p.stall}

	audio := bufio.NewReaderSize(newICYReader(body, interval, onTrack), 8<<10)
	if err := syncMP3(audio); err != nil {
		return false, err
	}
	dec, err := mp3.NewDecoder(audio)
	if err != nil {
		return false, err
	}
	src := &pcmSource{r: dec, done: make(chan error, 1)}
	v, err := p.out.open(src, dec.SampleRate())
	if err != nil {
		return false, err
	}
	// Cancel before Close, otherwise Close could wait for a network read.
	defer func() {
		cancel()
		p.mu.Lock()
		if p.voice == v {
			p.voice = nil
		}
		p.mu.Unlock()
		v.Close()
	}()

	if !p.update(s, func() {
		p.voice = v
		v.SetVolume(gain(p.volume))
		p.st.state = playing
		p.out.resume()
	}) {
		return true, context.Canceled
	}

	select {
	case <-parent.Done():
		return true, parent.Err()
	case err := <-src.done:
		return true, err
	}
}

// liveReader extends the watchdog timer on every read.
type liveReader struct {
	r        io.Reader
	watchdog *time.Timer
	timeout  time.Duration
}

func (l *liveReader) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	if n > 0 {
		l.watchdog.Reset(l.timeout)
	}
	return n, err
}

// pcmSource feeds the audio device and reports when the stream ends.
type pcmSource struct {
	r    io.Reader
	done chan error
}

func (s *pcmSource) Read(p []byte) (n int, err error) {
	defer func() {
		// A corrupt frame must not crash the app: reconnect instead.
		if r := recover(); r != nil {
			n, err = 0, fmt.Errorf("decoder error: %v", r)
		}
		if err != nil {
			select {
			case s.done <- err:
			default:
			}
		}
	}()
	return s.r.Read(p)
}
