package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"
)

const metaURL = "https://nightride.fm/meta"

type track struct {
	artist, title string
}

// icyReader strips the track title blocks that Icecast inserts into the stream,
// so the decoder sees clean MP3. A block comes every interval bytes.
type icyReader struct {
	r        io.Reader
	interval int
	left     int // audio bytes left before the next block
	last     string
	started  bool // the first block has been read
	onTrack  func(track)
}

func newICYReader(r io.Reader, interval int, onTrack func(track)) io.Reader {
	if interval <= 0 {
		return r
	}
	return &icyReader{r: r, interval: interval, left: interval, onTrack: onTrack}
}

func (i *icyReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if i.left == 0 {
		if err := i.readMeta(); err != nil {
			return 0, err
		}
		i.left = i.interval
	}
	if len(p) > i.left {
		p = p[:i.left]
	}
	n, err := i.r.Read(p)
	i.left -= n
	return n, err
}

func (i *icyReader) readMeta() error {
	var size [1]byte
	if _, err := io.ReadFull(i.r, size[:]); err != nil {
		return err
	}
	first := !i.started
	i.started = true
	if size[0] == 0 { // track has not changed
		if first { // no title at all: drop the one left from before a pause
			i.onTrack(track{})
		}
		return nil
	}
	buf := make([]byte, int(size[0])*16)
	if _, err := io.ReadFull(i.r, buf); err != nil {
		return err
	}
	if t, ok := streamTitle(buf); first || ok && t != i.last {
		i.last = t
		i.onTrack(splitTitle(t))
	}
	return nil
}

// streamTitle extracts the value of StreamTitle='...';
func streamTitle(meta []byte) (string, bool) {
	s := strings.TrimRight(string(meta), "\x00")
	_, s, ok := strings.Cut(s, "StreamTitle='")
	if !ok {
		return "", false
	}
	// The title may contain an apostrophe, so it ends at "';", not at "'".
	if end := strings.Index(s, "';"); end >= 0 {
		s = s[:end]
	} else {
		s = strings.TrimSuffix(s, "'")
	}
	if !utf8.ValidString(s) { // older servers send Latin-1
		r := make([]rune, len(s))
		for i := range len(s) {
			r[i] = rune(s[i])
		}
		s = string(r)
	}
	return strings.TrimSpace(s), true
}

func splitTitle(s string) track {
	if artist, title, ok := strings.Cut(s, " - "); ok {
		return track{strings.TrimSpace(artist), strings.TrimSpace(title)}
	}
	return track{title: s}
}

// followMeta is the fallback for streams that carry no titles: the event feed
// of the Nightride website. It runs until ctx is cancelled.
func followMeta(ctx context.Context, client *http.Client, url, stationID string, onTrack func(track)) {
	for {
		readMetaFeed(ctx, client, url, stationID, onTrack)
		if !sleep(ctx, 15*time.Second) {
			return
		}
	}
}

func readMetaFeed(ctx context.Context, client *http.Client, url, stationID string, onTrack func(track)) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return
	}
	req.Header.Set("Accept", "text/event-stream")
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 4096), 256<<10)
	for sc.Scan() {
		data, ok := strings.CutPrefix(sc.Text(), "data:")
		if !ok {
			continue
		}
		var list []struct{ Station, Artist, Title string }
		if json.Unmarshal([]byte(data), &list) != nil {
			continue // service messages such as keepalive
		}
		for _, x := range list {
			if x.Station == stationID {
				onTrack(track{x.Artist, x.Title})
			}
		}
	}
}

// sleep waits for d and returns false if ctx is cancelled first.
func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
